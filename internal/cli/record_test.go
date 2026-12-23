package cli

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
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
		"another base": {dir, env("CI_PIPELINE_SOURCE=merge_request_event", "CI_MERGE_REQUEST_IID=3", "CI_MERGE_REQUEST_DIFF_BASE_SHA="+before, "CI_MERGE_REQUEST_PIPELINE_BASE_SHA="+after,
			"CI_MERGE_REQUEST_SOURCE_BRANCH_NAME=f", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME=main"), `"iid": 3`, "changed_paths is left out: CI_MERGE_REQUEST_DIFF_BASE_SHA and"},
		"schedule": {dir, env("CI_PIPELINE_SOURCE=schedule", "CI_COMMIT_BEFORE_SHA="+zeros, "CI_PIPELINE_SCHEDULE_DESCRIPTION=d"), `"source": "schedule"`, "inputs"},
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
	git(dir, "checkout", "-q", "--detach", after)
	wrong := filepath.Join(t.TempDir(), "clone")
	git(dir, "clone", "-q", "file://"+dir, wrong)
	git(wrong, "checkout", "-q", "--detach", dollar)
	for name, tc := range map[string]struct {
		dir   string
		env   []string
		entry string // without spaces
	}{
		"plain":          {dir, env("CI_COMMIT_MESSAGE=README.md"), `"CI_COMMIT_MESSAGE","value":"README.md"`},
		"another commit": {wrong, env("CI_COMMIT_MESSAGE=README.md"), `"CI_COMMIT_MESSAGE"}`},
		"a reference":    {wrong, env("CI_COMMIT_MESSAGE=Fix ", "CI_COMMIT_SHA="+dollar), `"CI_COMMIT_MESSAGE"}`},
		"not a clone":    {t.TempDir(), env("CI_COMMIT_MESSAGE=README.md"), `"CI_COMMIT_MESSAGE"}`},
		"tag":            {dir, env("CI_COMMIT_BRANCH=", "CI_COMMIT_TAG=v1", "CI_COMMIT_TAG_MESSAGE=Release"), `"CI_COMMIT_TAG_MESSAGE","value":"Release"`},
		"light tag":      {dir, env("CI_COMMIT_BRANCH=", "CI_COMMIT_TAG=light", "CI_COMMIT_TAG_MESSAGE=README.md"), `"CI_COMMIT_TAG_MESSAGE","value":"README.md"`},
		"tag reference":  {dir, env("CI_COMMIT_BRANCH=", "CI_COMMIT_TAG=v2", "CI_COMMIT_TAG_MESSAGE=Release "), `"CI_COMMIT_TAG_MESSAGE"}`},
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

// A variable of the project that has the name of one a field is recorded from
// replaces it in the job (GitLab's collection takes the last of a name): what
// GitLab reads from the field is then undecided, never decided on its value.
func TestRecordContextOverridden(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "one")
	other := git("rev-parse", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "two")
	sha := git("rev-parse", "HEAD")
	t.Chdir(dir)

	run := func(env map[string]string, args ...string) result {
		var environ []string
		for k, v := range env {
			environ = append(environ, k+"="+v)
		}
		var out, errb bytes.Buffer
		code := Main(args, nil, &out, &errb, Env{Version: "test", Environ: environ})
		return result{code, out.String(), errb.String()}
	}
	common := map[string]string{
		"GITLAB_CI": "true", "CI_JOB_ID": "1", "CI_COMMIT_SHA": sha, "CI_COMMIT_SHORT_SHA": sha[:8], "CI_COMMIT_BEFORE_SHA": strings.Repeat("0", 40),
		"CI_SERVER_FQDN": "gitlab.example.com", "CI_SERVER_URL": "https://gitlab.example.com", "CI_DEFAULT_BRANCH": "main", "CI_DEFAULT_BRANCH_SLUG": "main",
		"CI_PROJECT_PATH": "group/app", "CI_PROJECT_PATH_SLUG": "group-app", "CI_PROJECT_URL": "https://gitlab.example.com/group/app",
	}
	push := map[string]string{"CI_PIPELINE_SOURCE": "push", "CI_COMMIT_BRANCH": "main", "CI_COMMIT_REF_NAME": "main", "CI_COMMIT_REF_SLUG": "main"}
	tag := map[string]string{"CI_PIPELINE_SOURCE": "push", "CI_COMMIT_TAG": "v1", "CI_COMMIT_REF_NAME": "v1", "CI_COMMIT_REF_SLUG": "v1"}
	schedule := map[string]string{"CI_PIPELINE_SOURCE": "schedule", "CI_PIPELINE_SCHEDULE_DESCRIPTION": "d", "CI_COMMIT_BRANCH": "main", "CI_COMMIT_REF_NAME": "main", "CI_COMMIT_REF_SLUG": "main"}
	mr := map[string]string{
		"CI_PIPELINE_SOURCE": "merge_request_event", "CI_COMMIT_REF_NAME": "f", "CI_COMMIT_REF_SLUG": "f", "CI_MERGE_REQUEST_IID": "3",
		"CI_MERGE_REQUEST_REF_PATH": "refs/merge-requests/3/head", "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME": "f", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME": "main",
	}
	const (
		ref    = "pipeline_ref"
		source = "pipeline_source"
	)
	for _, tc := range []struct {
		pipeline    map[string]string
		name, value string
		field       string // that is not known
		job         string // what reads it
	}{
		{push, "CI_COMMIT_BRANCH", "other", ref, "only: [main]"},
		{push, "CI_COMMIT_BRANCH", "other", ref, "only: [other]"},
		{push, "CI_COMMIT_REF_SLUG", "ma-in", ref, "only: [main]"}, // of ma$in
		{push, "CI_COMMIT_TAG", "v1", ref, "only: [tags]"},
		{push, "CI_COMMIT_TAG", "v1", ref, "only: [branches]"},
		{tag, "CI_COMMIT_TAG", "v2", ref, "only: [v2]"},
		{tag, "CI_COMMIT_BRANCH", "main", ref, "only: [main]"},
		{tag, "CI_COMMIT_REF_NAME", "main", ref, "only: [main]"},
		{schedule, "CI_PIPELINE_SOURCE", "push", source, "only: [pushes]"},
		{schedule, "CI_PIPELINE_SOURCE", "push", source, "only: [schedules]"},
		{push, "CI_PIPELINE_SOURCE", "schedule", source, "only: [schedules]"},
		{push, "CI_PIPELINE_SOURCE", "trigger", source, "only: [triggers]"},
		{push, "CI_PIPELINE_SOURCE", "merge_request_event", source, "only: [merge_requests]"},
		{mr, "CI_PIPELINE_SOURCE", "push", source, "only: [merge_requests]"},
		{mr, "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME", "g", ref, "rules: [{if: '$CI_COMMIT_REF_NAME == \"g\"'}]"},
		{push, "CI_PROJECT_PATH", "group/other", "project.full_path", "only: [main@group/other]"},
		{push, "CI_DEFAULT_BRANCH", "other", "project.default_branch", "rules: [{changes: {paths: [a], compare_to: null}}]"},
		{push, "CI_COMMIT_SHA", other, "project.sha", "rules: [{if: '$CI_COMMIT_SHA == \"" + other + "\"'}]"},
		{push, "CI_SERVER_FQDN", "other.example.com", "server_fqdn", "rules: [{if: '$CI_SERVER_FQDN == \"other.example.com\"'}]"},
		{push, "CI_KUBERNETES_ACTIVE", "false", "project.kubernetes_active", "only: {kubernetes: active}"},
	} {
		env := maps.Clone(common)
		maps.Copy(env, tc.pipeline)
		if got := run(env, "record-context"); got.code != 0 || strings.Contains(got.stderr, "do not agree") {
			t.Errorf("%s, not overridden: %s", tc.name, transcript(got))
		}
		env[tc.name] = tc.value
		got := run(env, "record-context")
		if got.code != 0 || !strings.Contains(got.stderr, tc.field+" is not known") || !strings.Contains(got.stderr, tc.name) {
			t.Errorf("%s=%s: %s", tc.name, tc.value, transcript(got))
			continue
		}
		for name, content := range map[string]string{"context.json": got.stdout, ".gitlab-ci.yml": "always: {script: x}\nj: {script: x, " + tc.job + "}\n"} {
			if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := run(nil, "simulate", "--context", "context.json"); got.code != diag.ExitIncomplete || !strings.Contains(got.stdout+got.stderr, tc.field) && !strings.Contains(got.stdout+got.stderr, tc.name) {
			t.Errorf("%s=%s, %s: %s", tc.name, tc.value, tc.job, transcript(got))
		}
	}

	// Nothing contradicts the target branch, and nothing but its own variable is read from it.
	env := maps.Clone(common)
	maps.Copy(env, mr)
	env["CI_MERGE_REQUEST_TARGET_BRANCH_NAME"] = "other"
	context := run(env, "record-context").stdout
	for name, content := range map[string]string{"context.json": context, ".gitlab-ci.yml": "j: {script: x, rules: [{if: '$CI_MERGE_REQUEST_TARGET_BRANCH_NAME == \"other\"'}]}\n"} {
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := run(nil, "simulate", "--context", "context.json"); got.code != 0 || !strings.Contains(got.stdout, "created") {
		t.Errorf("target branch: %s", transcript(got))
	}

	// A name without a field. The variable of the project wins over the
	// configuration's, and rules read it before its references are replaced:
	// GitLab does not create j in any of these pipelines. A name with one is the
	// same when the configuration sets it.
	for why, tc := range map[string]struct{ name, inJob, project, yaml, condition string }{
		"precedence": {"CI_REGISTRY", "project.example.com", "project.example.com", "variables: {CI_REGISTRY: yaml.example.com}",
			`$CI_REGISTRY == "yaml.example.com"`},
		"a reference": {"CI_REGISTRY", "project.example.com", "$NAME.example.com", "", `$CI_REGISTRY == "project.example.com"`},
		"precedence, in the workflow": {"CI_REGISTRY", "project.example.com", "project.example.com",
			"variables: {CI_REGISTRY: yaml.example.com}\nworkflow: {rules: [{if: '$CI_REGISTRY == \"yaml.example.com\"'}]}", "$CI_REGISTRY"},
		"precedence, a field": {"CI_DEFAULT_BRANCH", "main", "main", "variables: {CI_DEFAULT_BRANCH: other}", `$CI_DEFAULT_BRANCH == "other"`},
	} {
		env := maps.Clone(common)
		maps.Copy(env, push)
		env[tc.name] = tc.inJob
		simulate := func(context string) result {
			for name, content := range map[string]string{"context.json": context, ".gitlab-ci.yml": tc.yaml + "\nalways: {script: x}\nj: {script: x, rules: [{if: '" + tc.condition + "'}]}\n"} {
				if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			return run(nil, "simulate", "--context", "context.json")
		}
		context := run(env, "record-context").stdout
		if got := simulate(context); got.code != diag.ExitIncomplete || !strings.Contains(got.stdout+got.stderr, tc.name) {
			t.Errorf("%s: %s", why, transcript(got))
		}
		// Completed as the how-to says.
		context = strings.Replace(context, `"variables": [`, `"variables": [{"key": "`+tc.name+`", "value": "`+tc.project+`", "origin": "project"},`, 1)
		if got := simulate(context); got.code == diag.ExitIncomplete || strings.Contains(got.stdout, "j: when") {
			t.Errorf("%s, completed: %s", why, transcript(got))
		}
	}

	// --value says that the variable is GitLab's.
	env = maps.Clone(common)
	maps.Copy(env, push)
	env["CI_REGISTRY"] = "registry.example.com"
	for name, content := range map[string]string{"context.json": run(env, "record-context", "--value", "CI_REGISTRY").stdout,
		".gitlab-ci.yml": "j: {script: x, rules: [{if: '$CI_REGISTRY == \"registry.example.com\"'}]}\n"} {
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := run(nil, "simulate", "--context", "context.json"); got.code != 0 || !strings.Contains(got.stdout, "created") {
		t.Errorf("--value: %s", transcript(got))
	}
}
