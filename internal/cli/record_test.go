package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// record-context in a clone: the diff of the push is read from it, a shallow
// clone leaves it out, and simulate reads the file as printed.
func TestRecordContext(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	git := func(dir string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(name, content string) string {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		git(dir, "add", ".")
		git(dir, "commit", "-q", "-m", name)
		return git(dir, "rev-parse", "HEAD")
	}
	git(dir, "init", "-q")
	before := commit(".gitlab-ci.yml", "docs: {script: x, rules: [{changes: [README.md]}]}\ncode: {script: x, rules: [{changes: [main.go]}]}\n")
	after := commit("README.md", "x")
	shallow := filepath.Join(t.TempDir(), "clone")
	git(dir, "clone", "-q", "--depth", "1", "file://"+dir, shallow)

	env := func(more ...string) []string {
		return append([]string{
			"GITLAB_CI=true", "CI_JOB_ID=1", "CI_PIPELINE_SOURCE=push", "CI_COMMIT_BRANCH=main", "CI_COMMIT_SHA=" + after,
			"CI_COMMIT_BEFORE_SHA=" + before, "CI_JOB_TOKEN=glcbt-123456", "DEPLOY=production",
		}, more...)
	}
	run := func(dir string, env []string, args ...string) result {
		t.Chdir(dir)
		var out, errb bytes.Buffer
		code := Main(args, nil, &out, &errb, Env{Version: "test", Environ: env})
		return result{code, out.String(), errb.String()}
	}
	zeros := strings.Repeat("0", 40)
	for name, tc := range map[string]struct {
		dir      string
		env      []string
		out, err string // what they hold
	}{
		"full clone":    {dir, env(), "\"changed_paths\": [\n    \"README.md\"\n  ]", "DEPLOY"},
		"shallow clone": {shallow, env(), `"key": "DEPLOY"`, "changed_paths is left out: git cannot compare CI_COMMIT_BEFORE_SHA"},
		"new branch":    {dir, env("CI_COMMIT_BEFORE_SHA=" + zeros), `"changed_paths": null`, ""},
		"merge request": {dir, env("CI_PIPELINE_SOURCE=merge_request_event", "CI_COMMIT_BEFORE_SHA="+zeros, "CI_MERGE_REQUEST_DIFF_BASE_SHA="+before, "CI_MERGE_REQUEST_IID=3",
			"CI_MERGE_REQUEST_SOURCE_BRANCH_NAME=f", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME=main", "CI_MERGE_REQUEST_SOURCE_BRANCH_SHA="), `"README.md"`, ""},
		"no base": {dir, env("CI_PIPELINE_SOURCE=merge_request_event", "CI_MERGE_REQUEST_IID=3",
			"CI_MERGE_REQUEST_SOURCE_BRANCH_NAME=f", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME=main"), `"iid": 3`, "the job has no CI_MERGE_REQUEST_DIFF_BASE_SHA"},
		"schedule": {dir, env("CI_PIPELINE_SOURCE=schedule"), `"source": "schedule"`, "inputs"},
	} {
		got := run(tc.dir, tc.env, "record-context")
		if got.code != 0 || !strings.Contains(got.stdout, tc.out) || !strings.Contains(got.stderr, tc.err) {
			t.Errorf("%s: %s", name, transcript(got))
		}
		if strings.Contains(got.stdout, "changed_paths") != strings.Contains(tc.out+name, "changed_paths") && name != "merge request" {
			t.Errorf("%s: changed_paths: %s", name, got.stdout)
		}
		if all := got.stdout + got.stderr; strings.Contains(all, "production") || strings.Contains(all, "glcbt") {
			t.Errorf("%s: a value is printed: %s", name, all)
		}
	}

	file := filepath.Join(t.TempDir(), "context.json")
	got := run(dir, env(), "record-context", "--value", "DEPLOY")
	if err := os.WriteFile(file, []byte(got.stdout), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run(dir, nil, "simulate", "--context", file); got.code != 0 || !strings.Contains(got.stdout, "docs") || !strings.Contains(got.stdout, "code: no rule of its rules matched") {
		t.Errorf("simulate: %s", transcript(got))
	}

	// The texts of the commit and the tag have a value when git shows that they
	// hold no reference; the job's own are what the runner made of them.
	git(dir, "tag", "-m", "Release", "v1")
	git(dir, "tag", "light")
	git(dir, "tag", "-m", "Release $NOPE", "v2")
	git(dir, "commit", "-q", "--allow-empty", "-m", "Fix $NOPE")
	dollar := git(dir, "rev-parse", "HEAD")
	for name, tc := range map[string]struct {
		dir   string
		env   []string
		entry string // without spaces
	}{
		"plain":         {dir, env("CI_COMMIT_MESSAGE=README.md"), `"CI_COMMIT_MESSAGE","value":"README.md"`},
		"a reference":   {dir, env("CI_COMMIT_MESSAGE=Fix ", "CI_COMMIT_SHA="+dollar), `"CI_COMMIT_MESSAGE"}`},
		"not a clone":   {t.TempDir(), env("CI_COMMIT_MESSAGE=README.md"), `"CI_COMMIT_MESSAGE"}`},
		"tag":           {dir, env("CI_COMMIT_BRANCH=", "CI_COMMIT_TAG=v1", "CI_COMMIT_TAG_MESSAGE=Release"), `"CI_COMMIT_TAG_MESSAGE","value":"Release"`},
		"light tag":     {dir, env("CI_COMMIT_BRANCH=", "CI_COMMIT_TAG=light", "CI_COMMIT_TAG_MESSAGE=README.md"), `"CI_COMMIT_TAG_MESSAGE","value":"README.md"`},
		"tag reference": {dir, env("CI_COMMIT_BRANCH=", "CI_COMMIT_TAG=v2", "CI_COMMIT_TAG_MESSAGE=Release "), `"CI_COMMIT_TAG_MESSAGE"}`},
	} {
		if got := run(tc.dir, tc.env, "record-context"); got.code != 0 || !strings.Contains(strings.Join(strings.Fields(got.stdout), ""), tc.entry) {
			t.Errorf("%s: %s", name, transcript(got))
		}
	}

	for _, tc := range []struct {
		env  []string
		args []string
		err  string
	}{
		{[]string{"HOME=/x"}, nil, "not the environment of a GitLab CI job"},
		{env(), []string{"--value", "CI_JOB_TOKEN"}, "CI_JOB_TOKEN is a credential"},
		{env(), []string{"extra"}, "takes no argument"},
		{env(), []string{"--context", "x"}, "context"},
	} {
		if got := run(dir, tc.env, append([]string{"record-context"}, tc.args...)...); got.code != ExitUsage || got.stdout != "" || !strings.Contains(got.stderr, tc.err) || strings.Contains(got.stderr, "glcbt") {
			t.Errorf("%v: %s", tc.args, transcript(got))
		}
	}
}
