package engine_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func run(t *testing.T, files source.MemFS, opts engine.Options) *engine.Result {
	t.Helper()
	opts.Resolver = files
	return engine.Run(context.Background(), opts)
}

func gitlabErrors(r *engine.Result) []string {
	var out []string
	for _, d := range r.Diags.GitLabView() {
		if d.IsError() {
			out = append(out, d.GitLab)
		}
	}
	return out
}

// allStages exercises every stage: an include, an extends, a !reference and
// a stages: list.
var allStages = source.MemFS{
	".gitlab-ci.yml": []byte("include: base.yml\nstages: [build]\njob:\n  extends: .base\n  stage: build\n  script: !reference [.setup, script]\n"),
	"base.yml":       []byte(".base:\n  image: alpine\n.setup:\n  script: [make]\n"),
}

func TestStagesRunInGitLabOrder(t *testing.T) {
	r := run(t, allStages, engine.Options{})
	if !r.Complete || r.Failed() || r.Diags.Len() != 0 {
		t.Fatalf("complete=%v failed=%v diags=%v", r.Complete, r.Failed(), r.Diags.All())
	}
	var order []prov.Stage
	for _, s := range r.Snapshots {
		order = append(order, s.Stage)
	}
	want := []prov.Stage{prov.StageLoaded, prov.StageIncluded, prov.StageExtended, prov.StageReferenced, prov.StageMerged, prov.StageComposed, prov.StageNormalized}
	if len(order) != len(want) {
		t.Fatalf("snapshots %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("snapshots %v, want %v", order, want)
		}
	}
	snap := func(s prov.Stage) string {
		n, ok := r.Snapshot(s)
		if !ok {
			t.Fatalf("no %s snapshot", s)
		}
		return n.String()
	}
	for _, c := range []struct {
		stage prov.Stage
		want  string
	}{
		{prov.StageLoaded, `{include: "base.yml", stages: ["build"], job: {extends: ".base", stage: "build", script: !reference [".setup", "script"]}}`},
		{prov.StageIncluded, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: ["build"], job: {extends: ".base", stage: "build", script: !reference [".setup", "script"]}}`},
		{prov.StageExtended, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: ["build"], job: {image: "alpine", extends: ".base", stage: "build", script: !reference [".setup", "script"]}}`},
		{prov.StageReferenced, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: ["build"], job: {image: "alpine", extends: ".base", stage: "build", script: ["make"]}}`},
		{prov.StageMerged, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: [".pre", "build", ".post"], job: {image: "alpine", extends: ".base", stage: "build", script: ["make"]}}`},
		{prov.StageComposed, `{stages: [".pre", "build", ".post"], variables: {}, workflow: {rules: nil, name: nil, auto_cancel: nil}, jobs: {job: {name: :job, stage: "build", extends: ".base", job_variables: {}, root_variables_inheritance: true, only: {refs: ["branches", "tags"]}, script: ["make"], image: {name: "alpine"}, ignore: false, scheduling_type: :stage}}}`},
	} {
		if got := snap(c.stage); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.stage, got, c.want)
		}
	}
	if m, _ := r.Snapshot(prov.StageMerged); r.Merged() != m {
		t.Error("Merged is not the merged snapshot")
	}
	tree.Walk(r.Merged(), func(p prov.Path, n *tree.Node) bool {
		if err := n.Derivation().Check(); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		return true
	})
	if r.Graph == nil || len(r.Graph.Edges) != 1 || r.Registry.Len() != 2 {
		t.Errorf("graph %+v, %d documents", r.Graph, r.Registry.Len())
	}
	if r.ExitCode != diag.ExitValid {
		t.Errorf("exit code %d", r.ExitCode)
	}
}

func TestStop(t *testing.T) {
	for _, stop := range []prov.Stage{prov.StageLoaded, prov.StageIncluded, prov.StageExtended, prov.StageReferenced, prov.StageMerged} {
		r := run(t, allStages, engine.Options{Stop: stop})
		if r.Last != stop {
			t.Errorf("stop %s: last stage %s", stop, r.Last)
		}
		last := r.Snapshots[len(r.Snapshots)-1].Stage
		if last != stop {
			t.Errorf("stop %s: last snapshot %s", stop, last)
		}
	}
	r := run(t, allStages, engine.Options{Stop: prov.StageLoaded})
	if len(r.Snapshots) != 1 || r.Graph != nil || r.Registry.Len() != 1 {
		t.Errorf("a run stopped after load read %d documents, graph %v", r.Registry.Len(), r.Graph)
	}
	if r.Merged() != nil {
		t.Error("a stopped run has a merged result")
	}
}

// TestFirstErrorStops is the spec's "include error then extends error": the
// GitLab view holds the include error only, the extends error is in the
// extended view, and GitLab produces no configuration.
func TestFirstErrorStops(t *testing.T) {
	r := run(t, source.MemFS{
		".gitlab-ci.yml": []byte("include: missing.yml\njob:\n  extends: .nope\n  script: x\n"),
	}, engine.Options{})
	if got := gitlabErrors(r); len(got) != 1 || got[0] != "Local file `missing.yml` does not exist!" {
		t.Errorf("GitLab view %q", got)
	}
	var ext *diag.Diagnostic
	for _, d := range r.Diags.All() {
		if d.Stage == prov.StageExtended {
			d := d
			ext = &d
		}
	}
	if ext == nil || ext.Reported || !ext.IsError() {
		t.Errorf("extends diagnostic %v: want an error outside the GitLab view", ext)
	}
	if !r.Failed() || r.Merged() != nil || r.ExitCode != diag.ExitInvalid {
		t.Errorf("failed=%v merged=%v exit=%d", r.Failed(), r.Merged(), r.ExitCode)
	}
	if _, ok := r.Snapshot(prov.StageMerged); !ok {
		t.Error("recovery did not carry on to the merged snapshot")
	}
}

// TestPipelineAndLintModes: the entry file is an include in pipeline mode,
// so its load error is prefixed with its location; lint mode is unprefixed.
func TestPipelineAndLintModes(t *testing.T) {
	files := source.MemFS{".gitlab-ci.yml": []byte("a: [\n")}
	p := gitlabErrors(run(t, files, engine.Options{}))
	l := gitlabErrors(run(t, files, engine.Options{Mode: engine.ModeLint}))
	if len(p) != 1 || !strings.HasPrefix(p[0], "`.gitlab-ci.yml`: (<unknown>): ") {
		t.Errorf("pipeline %q", p)
	}
	if len(l) != 1 || !strings.HasPrefix(l[0], "(<unknown>): ") {
		t.Errorf("lint %q", l)
	}
}

func TestUnsupportedIsIncomplete(t *testing.T) {
	r := run(t, source.MemFS{
		".gitlab-ci.yml": []byte("include: https://example.com/ci.yml\njob:\n  extends: .nope\n  script: x\n"),
	}, engine.Options{})
	if r.Complete || r.ExitCode != diag.ExitIncomplete {
		t.Errorf("complete=%v exit=%d", r.Complete, r.ExitCode)
	}
	for _, d := range r.Diags.All() {
		if d.Stage == prov.StageExtended && d.Certain {
			t.Errorf("%v after an unsupported include is certain", d)
		}
	}
}

// TestHeaderIsInterpolated: a file with a spec: header is interpolated in
// stage 1; what the tool does not reproduce (an unlocked remote spec:include,
// SRC007) is not checked.
func TestHeaderIsInterpolated(t *testing.T) {
	r := run(t, source.MemFS{".gitlab-ci.yml": []byte("spec:\n  inputs:\n    v:\n      default: x\n---\njob:\n  script: echo $[[ inputs.v ]]\n")}, engine.Options{})
	n, _ := r.Snapshot(prov.StageLoaded)
	if !r.Complete || n.String() != `{job: {script: "echo x"}}` {
		t.Errorf("complete=%v loaded=%v diags=%v", r.Complete, n, r.Diags.All())
	}
	r = run(t, source.MemFS{".gitlab-ci.yml": []byte("spec:\n  include: [https://example.com/a.yml]\n---\njob:\n  script: x\n")}, engine.Options{})
	found := false
	for _, d := range r.Diags.All() {
		found = found || d.Code == diag.SRCNotLocked
	}
	if r.Complete || !found {
		t.Errorf("complete=%v diags=%v", r.Complete, r.Diags.All())
	}
}

// TestContextInputs: a --context file's inputs are the pipeline inputs of the
// entry's header (JSON types kept); CI Lint takes none.
func TestContextInputs(t *testing.T) {
	ctx, err := evalctx.Parse([]byte(`{"schema":"gitlab-ci-tool/context/v1","inputs":{"env":"prod","n":3}}`))
	if err != nil {
		t.Fatal(err)
	}
	files := source.MemFS{".gitlab-ci.yml": []byte("spec:\n  inputs:\n    env:\n    n:\n      type: number\n---\njob:\n  script: echo $[[ inputs.env ]] $[[ inputs.n ]]\n")}
	r := run(t, files, engine.Options{Context: &ctx})
	n, _ := r.Snapshot(prov.StageLoaded)
	if !r.Complete || n.String() != `{job: {script: "echo prod 3"}}` {
		t.Errorf("complete=%v loaded=%v diags=%v", r.Complete, n, r.Diags.All())
	}
	r = run(t, files, engine.Options{Context: &ctx, Mode: engine.ModeLint})
	if e := gitlabErrors(r); len(e) == 0 || !strings.Contains(e[0], "`env` input: required value has not been provided") {
		t.Errorf("lint %q", e)
	}
}

type panicky struct{}

func (panicky) Fetch(context.Context, source.Request) (*source.Fetched, error) { panic("boom") }

func TestPanicIsInternalError(t *testing.T) {
	r := engine.Run(context.Background(), engine.Options{Resolver: panicky{}})
	all := r.Diags.All()
	if len(all) != 1 || all[0].Code != diag.TOOLInternal || !strings.Contains(all[0].Message, "boom") {
		t.Fatalf("diagnostics %v", all)
	}
	if r.Complete || r.ExitCode != diag.ExitError {
		t.Errorf("complete=%v exit=%d", r.Complete, r.ExitCode)
	}
}

// TestDeepDupOrder: from the extends stage on, keys that are neither Strings
// nor Symbols follow the others, as GitLab's deep_dup leaves them
// (testdata/compat/yaml/valid-typed-keys).
func TestDeepDupOrder(t *testing.T) {
	r := run(t, source.MemFS{".gitlab-ci.yml": []byte(".t:\n  1: int\n  :sym: s\n")}, engine.Options{})
	inc, _ := r.Snapshot(prov.StageIncluded)
	if got := inc.String(); got != `{".t": {1 => "int", sym: "s"}}` {
		t.Errorf("included %s", got)
	}
	if got := r.Merged().String(); got != `{".t": {sym: "s", 1 => "int"}}` {
		t.Errorf("merged %s", got)
	}
}

func TestDeterministic(t *testing.T) {
	a := run(t, allStages, engine.Options{}).Merged()
	b := run(t, allStages, engine.Options{}).Merged()
	if !tree.Equal(a, b) || a.String() != b.String() {
		t.Error("two runs differ")
	}
}

// TestEntryAndLogicStages: stage 6 runs after merged only when stages 1–5
// report no GitLab-view error; its raise fails the run like a stage 1–5
// error; a logical error leaves merged; the in-place rewrites are in Merged
// only, with stage-6 derivations.
func TestEntryAndLogicStages(t *testing.T) {
	for _, c := range []struct {
		name, src string
		failed    bool
		exit      int
		errors    []string
	}{
		{"include error first", "include: missing.yml\na:\n  script: x\n  foo: 1\n", true, diag.ExitInvalid,
			[]string{"Local file `missing.yml` does not exist!"}},
		{"inherit conflict raises", "image: a\ndefault:\n  image: b\nj:\n  script: x\n", true, diag.ExitInvalid,
			[]string{"image is defined in top-level and `default:` entry"}},
		{"entry error", "a:\n  script: x\n  when: bogus\n", false, diag.ExitInvalid,
			[]string{"jobs:a when should be one of: on_success, on_failure, always, manual, delayed"}},
		{"logical error", "stages: [build]\na:\n  script: [echo]\n", false, diag.ExitInvalid,
			[]string{"a job: chosen stage test does not exist; available stages are .pre, build, .post"}},
		{"valid", "build:\n  script: [echo]\n", false, diag.ExitValid, nil},
		{"expression not checked", "a:\n  script: [echo]\n  rules: [{if: '/a/ == \"a\"'}]\n", false, diag.ExitIncomplete, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := run(t, source.MemFS{".gitlab-ci.yml": []byte(c.src)}, engine.Options{})
			if r.Failed() != c.failed || r.ExitCode != c.exit || strings.Join(gitlabErrors(r), "\n") != strings.Join(c.errors, "\n") {
				t.Fatalf("failed=%v exit=%d errors=%q, want %v %d %q", r.Failed(), r.ExitCode, gitlabErrors(r), c.failed, c.exit, c.errors)
			}
			if c.failed != (r.Merged() == nil) {
				t.Errorf("merged %v with failed=%v", r.Merged(), c.failed)
			}
			for _, d := range r.Diags.All() {
				if c.name == "include error first" && d.Code.Mnemonic() == "KEY" {
					t.Errorf("KEY diagnostic after an include error: %v", d)
				}
			}
		})
	}
}

// TestCrash: where GitLab crashes, in any stage, pipeline creation has its
// catch-all error alone, whatever was found before; the CI Lint has no result,
// so nothing is certain there.
func TestCrash(t *testing.T) {
	const bin = `!!binary "w6k="`
	for name, src := range map[string]string{
		"header unknown key":            "spec: {" + bin + ": 1, é: 1}\n---\nj: {script: x}\n",
		"spec:include URL":              "spec: {include: ['https://example.com/a b.yml']}\n---\nj: {script: x}\n",
		"binary include URL":            "include: [!!binary aHR0cHM6Ly94L8OpLnltbA==]\nj: {script: x}\n",
		"array input":                   "spec: {inputs: {x: {type: array, default: [" + bin + ", é], options: [a]}}}\n---\nj: {script: x}\n",
		"include:rules":                 "include: [{local: a.yml, rules: [{" + bin + ": 1, é: 1}]}]\nj: {script: x}\n",
		"extends":                       "j: {script: x, extends: [" + bin + ", é]}\n",
		"entry error before":            "a: {script: x, when: bogus}\nb: {script: x, tags: [" + bin + ", é]}\n",
		"unknown key, not UTF-8":        "j: {script: x, !!binary \"/w==\": 1}\n",
		"binary job and key":            "? " + bin + "\n: {script: x, " + bin + ": 1}\n",
		"job inputs":                    "j:\n  script: x\n  inputs: {é: {default: " + bin + ", options: [é]}}\n",
		"stage 7, matrix":               "j:\n  script: x\n  parallel: {matrix: [{A: " + bin + ", B: é}]}\n",
		"input error, location":         "include: [{local: é.yml, inputs: {x: " + bin + "}}]\nj: {script: x}\n",
		"input errors":                  "include: [{local: b.yml, inputs: {x: " + bin + ", y: é}}]\nj: {script: x}\n",
		"number options":                "include: [{local: n.yml, inputs: {" + bin + ": é}}]\nj: {script: x}\n",
		"header errors":                 "spec: {inputs: {" + bin + ": {foo: 1}, é: {foo: 1}}}\n---\nj: {script: x}\n",
		"duplicate inputs":              "spec: {include: [d.yml, d.yml]}\n---\nj: {script: x}\n",
		"spec:include error":            "include: h.yml\nj: {script: x}\n",
		"subkey, not UTF-8":             "include: [{foo: !!binary \"/w==\"}]\nj: {script: x}\n",
		"array key":                     "j: {script: x, secrets: {? [" + bin + ", é] : {vault: 1}}}\n",
		"release, a string":             "j: {script: x, release: v1}\n",
		"release, a symbol ref":         "j:\n  script: x\n  release:\n    tag_name: v\n    description: d\n    ref: :main\n",
		"release, a symbol released_at": "j:\n  script: x\n  release:\n    tag_name: v\n    description: d\n    released_at: :2020-01-01\n",
		"release, entry error before":   "a: {script: x, when: bogus}\nb: {script: x, release: v1}\n",
		"stage 7, two errors": "? " + bin + "\n: {script: x, parallel: {matrix: [{A: a}]}, needs: [\"$[[ matrix.B ]]\"]}\n" +
			"é2: {script: x, parallel: {matrix: [{A: a}]}, needs: [\"$[[ matrix.B ]]\"]}\n",
		"stage 8, after warning": "a: {script: x, rules: [{when: always}], needs: []}\né: {script: x, needs: [" + bin + "]}\n",
	} {
		t.Run(name, func(t *testing.T) {
			fs := source.MemFS{".gitlab-ci.yml": []byte(src), "a.yml": []byte("k: {script: x}\n"),
				"é.yml":  []byte("spec: {inputs: {x: {options: [a]}}}\n---\nk: {script: x}\n"),
				"b.yml":  []byte("spec: {inputs: {x: {options: [a]}, y: {options: [a]}}}\n---\nk: {script: x}\n"),
				"n.yml":  []byte("spec: {inputs: {" + bin + ": {type: number, options: [1]}}}\n---\nk: {script: x}\n"),
				"d.yml":  []byte("inputs: {" + bin + ": , é: }\n"),
				"h.yml":  []byte("spec: {include: [é2.yml]}\n---\nk: {script: x}\n"),
				"é2.yml": []byte("inputs: {" + bin + ": {foo: 1}, é: {foo: 1}}\n"),
			}
			r := run(t, fs, engine.Options{})
			if view := r.Diags.GitLabView(); len(view) != 1 || view[0].GitLab != "Undefined error (00000000000000000000000000)" || !strings.Contains(view[0].Message, "GitLab itself crashes here") {
				t.Errorf("GitLab view %v of %v", view, r.Diags.All())
			}
			if !r.Failed() || r.Merged() != nil || !r.Complete || r.ExitCode != diag.ExitInvalid {
				t.Errorf("failed=%v merged=%v complete=%v exit=%d", r.Failed(), r.Merged(), r.Complete, r.ExitCode)
			}
			r = run(t, fs, engine.Options{Mode: include.ModeLint})
			if r.Complete || r.ExitCode != diag.ExitIncomplete || strings.Contains(strings.Join(gitlabErrors(r), ""), "Undefined error") {
				t.Errorf("lint: complete=%v exit=%d %v", r.Complete, r.ExitCode, r.Diags.All())
			}
		})
	}
}

// TestNearCrash: the points beside the crashes of binary strings and of
// `release` that GitLab does not crash on, or where the tool cannot tell.
func TestNearCrash(t *testing.T) {
	facts := evalctx.New()
	facts.Variables = []evalctx.Variable{{Name: "V", Value: "é"}, {Name: "W", Value: "$V"}}
	const release = "j:\n  script: x\n  release: "
	exists := func(clause string) string {
		return "include: [{local: a.yml, rules: [{exists: " + clause + "}]}]\nj: {script: x}\n"
	}
	for name, c := range map[string]struct {
		src  string
		exit int
	}{
		"exists, a value of its own":   {exists("[!!binary w6kkVg==]"), diag.ExitInvalid},    // é$V
		"exists, through a variable":   {exists("[!!binary w6kkVw==]"), diag.ExitIncomplete}, // é$W
		"exists, no variable":          {exists("[!!binary w6k=]"), diag.ExitIncomplete},
		"exists, project first":        {exists("{project: p, paths: [!!binary w6kkVg==]}"), diag.ExitIncomplete},
		"array input, one binary item": {"spec: {inputs: {x: {type: array, default: [!!binary w6k=], options: [a]}}}\n---\nj: {script: x}\n", diag.ExitInvalid},
		"release, a symbol SHA":        {release + "\n    tag_name: v\n    description: d\n    ref: :abcdef1\n", diag.ExitValid},
	} {
		t.Run(name, func(t *testing.T) {
			r := run(t, source.MemFS{".gitlab-ci.yml": []byte(c.src), "a.yml": []byte("k: {script: x}\n")}, engine.Options{Context: &facts})
			if r.ExitCode != c.exit {
				t.Errorf("exit %d, want %d: %v", r.ExitCode, c.exit, r.Diags.All())
			}
		})
	}
}

// TestMaskedBinaryLocation: GitLab masks the variables in the location of each
// message about an included file, which raises for a masked non-ASCII value and
// a non-ASCII !!binary location. The answers are recorded
// (yaml/binary-include-masked-*, binary-include-raw-*, include-masked-value-*);
// this adds the lint mode, which no case with a masked variable has.
func TestMaskedBinaryLocation(t *testing.T) {
	const crash = "Undefined error (00000000000000000000000000)"
	for name, c := range map[string]struct{ include, value, masked, plain string }{
		"local":            {"local: !!binary w6kueW1s", "secreté1", crash, "Local file `é.yml` does not exist!"},
		"extension":        {"local: !!binary w6kudHh0", "secreté1", crash, "Included file `é.txt` does not have YAML extension!"},
		"template":         {"template: !!binary w6kuZ2l0bGFiLWNpLnltbA==", "secreté1", crash, "Included file `é.gitlab-ci.yml` is empty or does not exist!"},
		"template, suffix": {"template: !!binary w6kueW1s", "secreté1", crash, "Template file `é.yml` is not a valid location!"},
		"remote, address":  {"remote: !!binary w6kueW1s", "secreté1", crash, "Remote file `é.yml` does not have a valid address!"},
		"artifact":         {"artifact: !!binary w6kueW1s, job: j", "secreté1", "Including configs from artifacts is only allowed when triggering child pipelines", "Including configs from artifacts is only allowed when triggering child pipelines"},
		"ASCII value":      {"local: !!binary w6kueW1s", "secret01", "Local file `é.yml` does not exist!", "Local file `é.yml` does not exist!"},
		"UTF-8 location":   {"local: é2.yml", "secreté1", "Local file `é2.yml` does not exist!", "Local file `é2.yml` does not exist!"},
	} {
		t.Run(name, func(t *testing.T) {
			fs := source.MemFS{".gitlab-ci.yml": []byte("include: [{" + c.include + "}]\nj: {script: x}\n")}
			for _, masked := range []bool{true, false} {
				facts := evalctx.New()
				facts.Variables = []evalctx.Variable{{Name: "V", Value: c.value, Masked: masked}}
				want := c.plain
				if masked {
					want = c.masked
				}
				r := run(t, fs, engine.Options{Context: &facts})
				if got := gitlabErrors(r); !slices.Equal(got, []string{want}) || r.ExitCode != diag.ExitInvalid {
					t.Errorf("masked=%v: exit=%d %q, want %q", masked, r.ExitCode, got, want)
				}
				r = run(t, fs, engine.Options{Context: &facts, Mode: include.ModeLint})
				if (r.ExitCode == diag.ExitIncomplete) != (want == crash) {
					t.Errorf("masked=%v: lint exit=%d %v", masked, r.ExitCode, r.Diags.All())
				}
				if s := fmt.Sprint(r.Diags.All()); strings.Contains(s, c.value) {
					t.Errorf("the value is in %s", s)
				}
			}
		})
	}
}

// TestMessageNotUTF8: GitLab does not crash on these messages, but the CI Lint
// cannot write them as JSON. No case can record them: tier 1 writes JSON too.
// Observed on GitLab 19.7.0-ee: HTTP 500, except for a warning after the 25th.
func TestMessageNotUTF8(t *testing.T) {
	const bin = `!!binary "//5B"`
	warn := func(n int) string {
		var sb strings.Builder
		for i := range n {
			fmt.Fprintf(&sb, "j%d: {script: x, rules: [{when: always}]}\n", i)
		}
		return sb.String() + "? " + bin + "\n: {script: x, rules: [{when: always}]}\n"
	}
	for name, tc := range map[string]struct {
		src      string
		pipeline []string // nil for a valid configuration
		lintExit int
	}{
		"not a job": {bin + ": 5\njob: {script: echo}\n",
			[]string{"jobs \xff\xfea config should implement the script:, run:, or trigger: keyword"}, diag.ExitIncomplete},
		"input rule's default": {"spec: {inputs: {a: , x: {rules: [{if: '$[[ inputs.a ]] == \"a\"', options: [b], default: " + bin + "}]}}}\n---\njob: {script: echo}\n",
			[]string{"`.gitlab-ci.yml`: `x` input: default '\xff\xfea' must be one of the options"}, diag.ExitIncomplete},
		"extends": {"j: {script: x, extends: " + bin + "}\n", []string{"j: unknown keys in `extends` (\xff\xfeA)"}, diag.ExitIncomplete},
		"stage 8, after a warning": {"j: {script: x, rules: [{when: always}], needs: [" + bin + "]}\n",
			[]string{"j job: undefined need: \xff\xfeA"}, diag.ExitIncomplete},
		"25th warning": {warn(24), nil, diag.ExitIncomplete},
		"26th warning": {warn(25), nil, diag.ExitValid},
	} {
		t.Run(name, func(t *testing.T) {
			fs := source.MemFS{".gitlab-ci.yml": []byte(tc.src)}
			r := run(t, fs, engine.Options{})
			if got := gitlabErrors(r); !slices.Equal(got, tc.pipeline) || !r.Complete || (r.ExitCode == diag.ExitInvalid) != (tc.pipeline != nil) {
				t.Errorf("pipeline: exit=%d complete=%v %q", r.ExitCode, r.Complete, got)
			}
			failed := r.Failed()
			r = run(t, fs, engine.Options{Mode: include.ModeLint})
			if r.ExitCode != tc.lintExit || r.Failed() != failed {
				t.Errorf("lint: exit=%d failed=%v %v", r.ExitCode, r.Failed(), r.Diags.All())
			}
			if tc.lintExit != diag.ExitIncomplete {
				return
			}
			all := r.Diags.All()
			if last := all[len(all)-1]; r.Complete || len(r.Diags.GitLabView()) != 0 || last.Code != diag.TOOLUnsupported || !strings.Contains(last.Message, "HTTP 500") {
				t.Errorf("lint: complete=%v view=%v last=%v", r.Complete, r.Diags.GitLabView(), last)
			}
		})
	}
}

func TestMergedRewrites(t *testing.T) {
	src := "a:\n  script: x\n  retry: {max: 1, when: always}\n"
	r := run(t, source.MemFS{".gitlab-ci.yml": []byte(src)}, engine.Options{})
	if got, want := r.Merged().String(), `{a: {script: "x", retry: {max: 1, when: ["always"]}}}`; got != want {
		t.Errorf("merged %s, want %s", got, want)
	}
	if m, _ := r.Snapshot(prov.StageMerged); !strings.Contains(m.String(), `when: "always"`) {
		t.Errorf("the merged snapshot holds a rewrite: %s", m)
	}
	r = run(t, source.MemFS{".gitlab-ci.yml": []byte(src + "  stage: 1\n")}, engine.Options{})
	if got := r.Merged().String(); !strings.Contains(got, `when: "always"`) {
		t.Errorf("merged rewritten although stage 6 has an error: %s", got)
	}
}

// TestUnsupportedMatrixAliasIsNotNormalised: a matrix value the entry stage
// reported as TOOL (ci_parallel_matrix_value_alias on) is not expanded; the
// run is incomplete, not an internal error (gct-t3a.10).
func TestUnsupportedMatrixAliasIsNotNormalised(t *testing.T) {
	r := run(t, source.MemFS{
		".gitlab-ci.yml": []byte("a:\n  script: x\n  parallel:\n    matrix:\n      - P: [{aws: x}]\n"),
	}, engine.Options{Profile: gitlabversion.DefaultProfile().WithFeatureFlag("ci_parallel_matrix_value_alias", true)})
	for _, d := range r.Diags.All() {
		if d.Code != diag.TOOLUnsupported {
			t.Errorf("diagnostic %v", d)
		}
	}
	if r.Complete || r.ExitCode != diag.ExitIncomplete || r.Normalized != nil || r.Builds != nil {
		t.Errorf("complete=%v exit=%d normalized=%v builds=%v", r.Complete, r.ExitCode, r.Normalized, r.Builds)
	}
}

// found is a lock source that answers every request with one content.
type found string

func (f found) Get(_ context.Context, req lock.Request) (*lock.Entry, []byte, error) {
	return &lock.Entry{Type: req.Type, Request: req, Outcome: lock.Found,
		Resolved: map[string]string{"project": "g/p", "sha": strings.Repeat("0", 40)}}, []byte(f), nil
}

// served is a lock source whose every remote file has one content and charset.
type served struct {
	found
	charset *string
}

func (s served) Get(ctx context.Context, req lock.Request) (*lock.Entry, []byte, error) {
	e, b, err := s.found.Get(ctx, req)
	e.Charset = s.charset
	return e, b, err
}

// TestRemoteCharset: a remote file that is not all ASCII is not checked when the
// lockfile, written before it held the charset, does not say how GitLab reads it;
// neither is one GitLab crashes on in lint mode, which has no result.
func TestRemoteCharset(t *testing.T) {
	files := source.MemFS{".gitlab-ci.yml": []byte("include: https://example.com/a.yml\nk: {script: x}\n")}
	utf8 := "utf-8"
	for _, c := range []struct {
		src  served
		mode engine.Mode
		want string
	}{
		{served{found("j: {script: café}\n"), nil}, engine.ModePipeline, "run gitlab-ci-tool lock --allow-network"},
		{served{found("j: {script: café}\n"), nil}, engine.ModeLint, "run gitlab-ci-tool lock --allow-network"},
		{served{found("j: {script: caf\xe9}\n"), &utf8}, engine.ModeLint, "is not valid UTF-8"},
	} {
		r := run(t, files, engine.Options{Mode: c.mode, External: c.src})
		n := 0
		for _, d := range r.Diags.All() {
			if d.Code == diag.TOOLUnsupported && d.Feature == "include.remote" && strings.Contains(d.Message, c.want) {
				n++
			}
		}
		if n != 1 || r.Complete || r.ExitCode != diag.ExitIncomplete || len(r.Diags.GitLabView()) != 0 {
			t.Errorf("%q, mode %v: complete=%v exit=%d diags=%v", c.src.found, c.mode, r.Complete, r.ExitCode, r.Diags.All())
		}
	}
}

// TestFileNotUTF8: GitLab converts such a repository file from an encoding ICU
// guesses, which is not reproduced, so the file is not checked on any path. A
// remote file is read by its charset (TestRemoteCharset).
// The bundled templates are valid (TestTemplateBundleFiles in internal/source).
func TestFileNotUTF8(t *testing.T) {
	const bad, job = "j: {script: caf\xe9}\n", "\nk: {script: x}\n"
	for name, files := range map[string]source.MemFS{
		"entry":     {".gitlab-ci.yml": []byte(bad)},
		"local":     {".gitlab-ci.yml": []byte("include: a.yml" + job), "a.yml": []byte(bad)},
		"project":   {".gitlab-ci.yml": []byte("include: {project: g/p, file: a.yml}" + job)},
		"component": {".gitlab-ci.yml": []byte("include: {component: localhost/g/p/c@main}" + job)},
	} {
		for _, mode := range []engine.Mode{engine.ModePipeline, engine.ModeLint} {
			r := run(t, files, engine.Options{Mode: mode, External: found(bad)})
			n := 0
			for _, d := range r.Diags.All() {
				if d.Code == diag.YAMLInvalidUTF8 {
					if d.Span == nil || !strings.Contains(d.Message, "byte offset 15") {
						t.Errorf("%s: no position: %v", name, d)
					}
					n++
				}
			}
			if n != 1 || r.Complete || r.ExitCode != diag.ExitIncomplete || len(r.Diags.GitLabView()) != 0 {
				t.Errorf("%s, mode %v: complete=%v exit=%d diags=%v", name, mode, r.Complete, r.ExitCode, r.Diags.All())
			}
		}
	}
}
