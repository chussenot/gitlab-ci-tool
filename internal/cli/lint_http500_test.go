package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// TestLintHTTP500Answer runs the lint command's own path on a job whose script
// is a !!binary string that is not valid UTF-8: the CI Lint cannot answer that
// as JSON, so lintAnswer calls AnswerNotJSON after the engine returned. The
// engine's invariants do not see that call, so this test checks its effects on
// the session's diagnostics: LintHTTP500 is set, the GitLab view is empty
// (including the warning KEY016 that was in it before), and the exit code is 2.
func TestLintHTTP500Answer(t *testing.T) {
	dir := t.TempDir()
	// The warning KEY016 (rules:when without workflow:rules) is reported before
	// the job whose script cannot be written as JSON.
	ci := "j:\n  script: echo\n  rules:\n    - when: always\n" +
		"b:\n  script: !!binary \"/w==\"\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte(ci), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	inv := &invocation{ctx: context.Background(), stdout: io.Discard, stderr: io.Discard, env: Env{Version: "test"}, secrets: &secrets{}}
	fs := newFlagSet("check")
	c := &config{cmd: "check"}
	c.register(fs)
	pos, _, err := parse(fs, []string{"--format", "gitlab"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.run(inv, pos, prov.StageNone)
	if err != nil {
		t.Fatal(err)
	}
	// Before lintAnswer the warning is in the GitLab view: the test can bite.
	if view := s.res.Diags.GitLabView(); len(view) != 1 || view[0].Code != diag.KEYWarning {
		t.Fatalf("before lintAnswer, want the KEY016 warning alone in the GitLab view, got %d diagnostics", len(view))
	}
	if s.res.Diags.LintHTTP500() {
		t.Fatal("LintHTTP500 is set before lintAnswer")
	}

	data, code, err := lintAnswer(s, exitFor(s))
	if err != nil {
		t.Fatal(err)
	}
	if code != diag.ExitIncomplete {
		t.Errorf("exit %d, want %d", code, diag.ExitIncomplete)
	}
	if !s.res.Diags.LintHTTP500() {
		t.Error("LintHTTP500 is false after lintAnswer on a job JSON cannot hold")
	}
	if view := s.res.Diags.GitLabView(); len(view) != 0 {
		t.Errorf("GitLab view not empty after lintAnswer: %v", view)
	}
	var r struct {
		Errors, Warnings []string
		NotChecked       []string `json:"not_checked"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, data)
	}
	if len(r.Errors) != 0 || len(r.Warnings) != 0 || len(r.NotChecked) == 0 {
		t.Errorf("answer has messages or no not_checked entry: %s", data)
	}
}
