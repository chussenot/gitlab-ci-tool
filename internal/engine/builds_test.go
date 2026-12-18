package engine_test

import (
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

func buildsJSON(t *testing.T, yaml string) (*engine.Result, string) {
	t.Helper()
	r := run(t, source.MemFS{".gitlab-ci.yml": []byte(yaml)}, engine.Options{})
	if r.Builds == nil {
		return r, ""
	}
	b, err := render.MergedJSON(r.Builds, gitlabversion.DefaultProfile())
	if err != nil {
		t.Fatal(err)
	}
	return r, strings.Join(strings.Fields(string(b)), "")
}

// TestBuilds are the builds-parity scenarios.
func TestBuilds(t *testing.T) {
	_, got := buildsJSON(t, "build1:\n  stage: build\n  script: test\n")
	want := `[{"stage_idx":1,"stage":"build","name":"build1","allow_failure":false,"when":"on_success","job_variables":[],` +
		`"root_variables_inheritance":true,"only":{"refs":["branches","tags"]},"scheduling_type":{"$sym":"stage"},"options":{"script":["test"]}}]`
	if got != want {
		t.Errorf("plain job:\n got %s\nwant %s", got, want)
	}

	_, got = buildsJSON(t, "t:\n  script: [x]\n  parallel: 2\n")
	if !strings.Contains(got, `"name":"t2/2"`) || !strings.Contains(got, `"options":{"script":["x"],"parallel":{"number":2,"total":2},"instance":2}}]`) {
		t.Errorf("expanded job: %s", got)
	}

	_, got = buildsJSON(t, "b:\n  script: [x]\n  variables: {A: '1', P: none}\n  parallel: {matrix: [{P: aws, Q: x}]}\n")
	if !strings.Contains(got, `"job_variables":[{"key":"A","value":"1"},{"key":"P","value":"aws"},{"key":"Q","value":"x"}]`) {
		t.Errorf("matrix variables: %s", got)
	}

	r, got := buildsJSON(t, "a:\n  stage: nope\n  script: [x]\n")
	if got != "" || r.ExitCode != diag.ExitInvalid {
		t.Errorf("logical error: builds %s, exit %d", got, r.ExitCode)
	}
}

// TestBuildsDerivations: every build value has a valid derivation; the
// implicit when is injected from result.rb.
func TestBuildsDerivations(t *testing.T) {
	r, _ := buildsJSON(t, "a:\n  script: [x]\n  parallel: 2\n  variables: {V: '1'}\n")
	b := r.Builds
	if b == nil {
		t.Fatal("no builds")
	}
	for _, job := range b.ItemSlice() {
		w, _ := job.Get("when")
		d := w.Derivation()
		if d.Op() != prov.OpInject || !strings.Contains(d.Detail().(prov.InjectDetail).Upstream, "result.rb") {
			t.Errorf("when: %s", d)
		}
		for _, v := range job.Map().All() {
			if err := v.Derivation().Check(); err != nil {
				t.Error(err)
			}
		}
	}
}

// TestNormaliserError: the joined error is GitLab's only one, stage 8 does
// not run, and there are no builds.
func TestNormaliserError(t *testing.T) {
	r, got := buildsJSON(t, `build:
  script: [x]
  parallel: {matrix: [{P: [a, b]}]}
deploy:
  stage: deploy
  script: [x]
  parallel: {matrix: [{P: [a, b]}]}
  needs: [{job: build, parallel: {matrix: [{P: '$[[ matrix.REGION ]]'}]}}, ghost]
`)
	if errs := gitlabErrors(r); len(errs) != 1 || errs[0] != "deploy job: 'REGION' does not exist in matrix configuration" || got != "" {
		t.Errorf("errors %q, builds %s", errs, got)
	}
	for _, d := range r.Diags.All() {
		if d.Code.Mnemonic() == "LOG" {
			t.Errorf("stage 8 ran: %s", d)
		}
	}
	if _, ok := r.Snapshot(prov.StageNormalized); ok || r.ExitCode != diag.ExitInvalid {
		t.Errorf("normalized snapshot kept, exit %d", r.ExitCode)
	}
}
