package include_test

import (
	"context"
	"slices"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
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
// an unlocked remote as SRC007 (the same code as outside a header), the
// caller's-context behaviour of the flag turned off as TOOL001 spec.include.
func TestHeaderIncludeNotChecked(t *testing.T) {
	off := gitlabversion.DefaultProfile().WithFeatureFlag("ci_spec_include_own_context", false)
	for name, opts := range map[string][]runOpt{
		"remote":   nil,
		"flag off": {func(o *include.Options) { o.Profile = off }},
	} {
		code := diag.TOOLUnsupported
		if name == "remote" {
			code = diag.SRCNotLocked
		}
		t.Run(name, func(t *testing.T) {
			inc := "https://example.com/in.yml"
			if name == "flag off" {
				inc = "in.yml"
			}
			res := runInterp(t, map[string]string{
				".gitlab-ci.yml": "spec:\n  include: [" + inc + "]\n---\nj: {script: x}\n",
				"in.yml":         "inputs: {}\n",
			}, opts...)
			found, tools := false, 0
			for _, d := range res.Diags.All() {
				found = found || d.Code == code
				if d.Feature == "spec.include" {
					tools++
				}
			}
			if (name == "remote") == (tools > 0) {
				t.Errorf("TOOL001 spec.include reported %d times\n%s", tools, dumpDiags(res.Diags))
			}
			if res.Complete || !found || len(gitlabErrors(res.Diags)) > 0 {
				t.Errorf("complete=%v\n%s", res.Complete, dumpDiags(res.Diags))
			}
		})
	}
}
