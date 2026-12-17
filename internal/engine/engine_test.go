package engine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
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
	".gitlab-ci.yml": []byte("include: base.yml\nstages: [build]\njob:\n  extends: .base\n  script: !reference [.setup, script]\n"),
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
	want := []prov.Stage{prov.StageLoaded, prov.StageIncluded, prov.StageExtended, prov.StageReferenced, prov.StageMerged}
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
		{prov.StageLoaded, `{include: "base.yml", stages: ["build"], job: {extends: ".base", script: !reference [".setup", "script"]}}`},
		{prov.StageIncluded, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: ["build"], job: {extends: ".base", script: !reference [".setup", "script"]}}`},
		{prov.StageExtended, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: ["build"], job: {image: "alpine", extends: ".base", script: !reference [".setup", "script"]}}`},
		{prov.StageReferenced, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: ["build"], job: {image: "alpine", extends: ".base", script: ["make"]}}`},
		{prov.StageMerged, `{".base": {image: "alpine"}, ".setup": {script: ["make"]}, stages: [".pre", "build", ".post"], job: {image: "alpine", extends: ".base", script: ["make"]}}`},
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

func TestHeaderIsUnsupported(t *testing.T) {
	r := run(t, source.MemFS{".gitlab-ci.yml": []byte("spec:\n  inputs: {}\n---\njob:\n  script: x\n")}, engine.Options{})
	if r.Complete {
		t.Error("a spec: header gave a complete result")
	}
	found := false
	for _, d := range r.Diags.All() {
		found = found || d.Feature == "header.spec"
	}
	if !found {
		t.Errorf("no header.spec diagnostic: %v", r.Diags.All())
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
