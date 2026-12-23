package include_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/interp"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// runInterp runs the include stage with the real loader, which passes
// include:inputs and resolves spec:include.
func runInterp(t *testing.T, files map[string]string, opts ...runOpt) *include.Result {
	t.Helper()
	fs := source.MemFS{}
	for k, v := range files {
		fs[k] = []byte(v)
	}
	o := include.Options{Resolver: fs}
	for _, f := range opts {
		f(&o)
	}
	prof := o.Profile
	o.Loader = include.ArgsLoaderFunc(func(d *source.Document, args interp.Args) (*tree.Node, []diag.Diagnostic) {
		return interp.Load(d, args, prof)
	})
	return include.Process(context.Background(), o)
}

func pipelineInputs(t *testing.T, text string) runOpt {
	n, ds := yamlx.LoadDocument([]byte(text), yamlx.Options{Doc: 99})
	if n == nil {
		t.Fatal(ds)
	}
	return func(o *include.Options) { o.Inputs = n }
}

// TestUndecidedInIncludedFile: expand_vars of an included file and the
// location of its spec:include read a variable a branch pipeline sets and
// the context does not give: nothing of the file is merged or reported as
// GitLab's error.
func TestUndecidedInIncludedFile(t *testing.T) {
	ctx, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "pipeline": {"source": "push", "branch": "main"}}`))
	if err != nil {
		t.Fatal(err)
	}
	facts := func(o *include.Options) { o.Facts = &ctx }
	for name, files := range map[string]map[string]string{
		"expand_vars": {
			"a.yml": "spec:\n  inputs:\n    m:\n      default: $CI_COMMIT_MESSAGE\n---\na:\n  script: echo $[[ inputs.m | expand_vars ]]\n",
		},
		"spec:include": {
			"a.yml": "spec:\n  include:\n    - local: $CI_COMMIT_MESSAGE.yml\n---\na:\n  script: echo\n",
		},
	} {
		files[".gitlab-ci.yml"] = "include: a.yml\njob:\n  script: echo\n"
		res := runInterp(t, files, facts)
		text := dumpDiags(res.Diags)
		if res.Complete || res.Failed || !strings.Contains(text, "CI_COMMIT_MESSAGE") {
			t.Errorf("%s: complete %v, failed %v\n%s", name, res.Complete, res.Failed, text)
		}
		if _, merged := res.Root.Get("a"); merged {
			t.Errorf("%s: the undecided file was merged", name)
		}
	}
}

// TestPipelineInputsOnWrapper: context inputs reach the entry's header in
// pipeline mode only, as the inputs of the synthetic wrapper include.
func TestPipelineInputsOnWrapper(t *testing.T) {
	files := map[string]string{".gitlab-ci.yml": "spec:\n  inputs:\n    env:\n---\njob:\n  script: echo $[[ inputs.env ]]\n"}
	res := runInterp(t, files, pipelineInputs(t, "env: prod\n"))
	if got := erased(res.Root); got != `{job: {script: "echo prod"}}` || res.Failed {
		t.Errorf("pipeline: root %s\n%s", got, dumpDiags(res.Diags))
	}
	res = runInterp(t, files, pipelineInputs(t, "env: prod\n"), lint)
	if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{"`env` input: required value has not been provided"}) {
		t.Errorf("lint: %q", got)
	}
}

// TestIncludeInputsOnEdge: the edge keeps the include's inputs node, with
// the position and derivation it was written with.
func TestIncludeInputsOnEdge(t *testing.T) {
	res := runInterp(t, map[string]string{
		".gitlab-ci.yml": "include:\n  - local: a.yml\n    inputs:\n      name: x\n",
		"a.yml":          "spec:\n  inputs:\n    name:\n---\n$[[ inputs.name ]]:\n  script: echo\n",
	})
	if got := erased(res.Root); got != `{x: {script: "echo"}}` {
		t.Fatalf("root %s\n%s", got, dumpDiags(res.Diags))
	}
	in := res.Graph.Edges[0].Inputs
	v, ok := in.Get("name")
	if !ok || v.Span().Start.Line != 4 || v.Span().Start.Col != 13 {
		t.Fatalf("edge inputs %v at %v", in, v.Span())
	}
	if err := v.Derivation().Check(); err != nil {
		t.Error(err)
	}
}

// TestHeaderIncludeEdges: spec:include files are edges of the declaring
// file, counted towards ci_max_includes before its own include: list.
func TestHeaderIncludeEdges(t *testing.T) {
	files := map[string]string{
		".gitlab-ci.yml": "include: [b.yml]\n",
		"b.yml":          "spec:\n  include: [{local: in.yml}]\n---\ninclude: [c.yml]\nb: {script: '$[[ inputs.x ]]'}\n",
		"in.yml":         "inputs:\n  x: {default: fromheader}\n",
		"c.yml":          "c: {script: x}\n",
	}
	res := runInterp(t, files)
	if got := erased(res.Root); got != `{c: {script: "x"}, b: {script: "fromheader"}}` {
		t.Fatalf("root %s\n%s", got, dumpDiags(res.Diags))
	}
	var got []string
	for _, e := range res.Graph.Edges {
		got = append(got, e.Location+"@"+e.Path.Dotted())
	}
	if want := []string{"b.yml@include[0]", "in.yml@spec.include[0]", "c.yml@include[0]"}; !slices.Equal(got, want) {
		t.Errorf("edges %v, want %v", got, want)
	}
	res = runInterp(t, files, setting("ci_max_includes", "2"))
	if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{"Maximum of 2 nested includes are allowed!"}) {
		t.Errorf("limit: %q\n%s", got, dumpDiags(res.Diags))
	}
}

// TestHeaderIncludeErrors: the processor's errors are the declaring file's.
func TestHeaderIncludeErrors(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"duplicate across files", map[string]string{
			"a.yml": "inputs: {x: {default: a}}\n", "b.yml": "inputs: {x: {default: b}}\n",
		}, "`.gitlab-ci.yml`: Duplicate input keys found: x. Input keys must be unique across all included files and inline specifications."},
		{"no valid subkey", map[string]string{".gitlab-ci.yml": "spec:\n  include: [{file: a.yml}]\n---\nj: {script: x}\n"},
			"`.gitlab-ci.yml`: `{\"file\":\"a.yml\"}` does not have a valid subkey for header include. Valid subkeys are: `local`, `remote`, `project`"},
		{"not yaml", map[string]string{".gitlab-ci.yml": "spec:\n  include: [a.txt]\n---\nj: {script: x}\n", "a.txt": "inputs: {}\n"},
			"`.gitlab-ci.yml`: Included file `a.txt` does not have YAML extension!"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{".gitlab-ci.yml": "spec:\n  include: [a.yml, b.yml]\n---\nj: {script: '$[[ inputs.x ]]'}\n"}
			for k, v := range tt.files {
				files[k] = v
			}
			res := runInterp(t, files)
			if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{tt.want}) || !res.Complete {
				t.Errorf("got %q complete=%v\n%s", got, res.Complete, dumpDiags(res.Diags))
			}
		})
	}
}

// TestHeaderIncludeNotChecked: what the tool does not resolve stops the file:
// an unlocked remote as SRC007, the same code as outside a header.
func TestHeaderIncludeNotChecked(t *testing.T) {
	res := runInterp(t, map[string]string{
		".gitlab-ci.yml": "spec:\n  include: [https://example.com/in.yml]\n---\nj: {script: x}\n",
	})
	found := false
	for _, d := range res.Diags.All() {
		found = found || d.Code == diag.SRCNotLocked
		if d.Feature == "spec.include" {
			t.Errorf("TOOL001 spec.include reported\n%s", dumpDiags(res.Diags))
		}
	}
	if res.Complete || !found || len(gitlabErrors(res.Diags)) > 0 {
		t.Errorf("complete=%v\n%s", res.Complete, dumpDiags(res.Diags))
	}
}

// TestHeaderIncludeFlagOff: with ci_spec_include_own_context off the entry's
// spec:include resolves in the includer's context, pipeline mode's internal
// top level, so its file is not listed among the includes.
func TestHeaderIncludeFlagOff(t *testing.T) {
	files := map[string]string{
		".gitlab-ci.yml": "spec:\n  include: [in.yml]\n---\nj: {script: '$[[ inputs.x ]]'}\n",
		"in.yml":         "inputs: {x: {default: y}}\n",
	}
	for _, on := range []bool{true, false} {
		prof := gitlabversion.DefaultProfile().WithFeatureFlag("ci_spec_include_own_context", on)
		res := runInterp(t, files, func(o *include.Options) { o.Profile = prof })
		if !res.Complete || len(gitlabErrors(res.Diags)) > 0 {
			t.Fatalf("flag %v: complete=%v\n%s", on, res.Complete, dumpDiags(res.Diags))
		}
		if n := len(res.Graph.Includes()); (n == 1) != on {
			t.Errorf("flag %v: %d includes listed", on, n)
		}
	}
}

// TestDefaultInterpolationFlag: with ci_inputs_default_interpolation on,
// GitLab orders the inputs by the inputs their defaults read, which changes
// nothing for acyclic defaults (a default's block stays text); a cycle, an
// error in GitLab, is not checked (TOOL001 inputs.defaults).
func TestDefaultInterpolationFlag(t *testing.T) {
	prof := gitlabversion.DefaultProfile().WithFeatureFlag("ci_inputs_default_interpolation", true)
	withFlag := func(o *include.Options) { o.Profile = prof }
	for y, complete := range map[string]bool{"b": true, "'$[[ inputs.x ]]'": false} {
		files := map[string]string{".gitlab-ci.yml": "spec:\n  inputs: {y: {default: " + y + "}, x: {default: '$[[ inputs.y ]]'}}\n---\nj: {script: '$[[ inputs.x ]]'}\n"}
		res := runInterp(t, files, withFlag)
		if res.Complete != complete || len(gitlabErrors(res.Diags)) > 0 {
			t.Errorf("y=%s: complete=%v\n%s", y, res.Complete, dumpDiags(res.Diags))
		}
		if complete && erased(res.Root) != `{j: {script: "$[[ inputs.y ]]"}}` {
			t.Errorf("y=%s: root %s", y, erased(res.Root))
		}
	}
}
