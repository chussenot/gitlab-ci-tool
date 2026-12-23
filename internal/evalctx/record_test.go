package evalctx

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func pushEnv(more map[string]string) map[string]string {
	env := map[string]string{
		"GITLAB_CI": "true", "CI": "true", "CI_JOB_ID": "11", "CI_PIPELINE_SOURCE": "push", "CI_COMMIT_BRANCH": "feature", "CI_COMMIT_REF_NAME": "feature",
		"CI_COMMIT_REF_SLUG": "feature", "CI_COMMIT_SHA": strings.Repeat("a1", 20), "CI_COMMIT_SHORT_SHA": "a1a1a1a1", "CI_COMMIT_REF_PROTECTED": "false",
		"CI_PROJECT_PATH": "group/app", "CI_DEFAULT_BRANCH": "main", "CI_SERVER_FQDN": "gitlab.example.com", "CI_COMMIT_MESSAGE": "Add x",
	}
	for k, v := range more {
		env[k] = v
	}
	return env
}

func record(t *testing.T, env map[string]string, opts Recording) (string, Context, string) {
	t.Helper()
	data, notes, err := Record(env, opts)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	return string(data), c, strings.Join(notes, "\n")
}

// No name of the secret list, no name of the job and no value that was not asked
// for is in the file, also when an allowed value holds one; no note has a value.
func TestRecordKeepsSecretsOut(t *testing.T) {
	hidden := map[string]string{}
	for _, name := range slices.Concat(secret, []string{"DEPLOY", "API_KEY", "PATH", "GITLAB_TOKEN", "CI_MY_OWN"}) {
		hidden[name] = "hidden-" + strings.ToLower(name)
	}
	env := pushEnv(hidden)
	for _, r := range Table {
		if _, set := env[r.Name]; !set && !strings.HasPrefix(r.Name, "CI_ENVIRONMENT") && !strings.HasPrefix(r.Name, "CI_COMMIT_TAG") && !strings.HasPrefix(r.Name, "CI_MERGE") {
			env[r.Name] = "text"
		}
	}
	for _, name := range jobOnly {
		env[name] = "text"
	}
	// The runner expanded these.
	env["CI_COMMIT_MESSAGE"] = "use " + hidden["CI_JOB_TOKEN"]
	env["CI_PROJECT_TITLE"] = "use " + hidden["API_KEY"]
	env["CI_CONFIG_PATH"] = "https://x/?t=" + hidden["CI_REPOSITORY_URL"]
	data, c, notes := record(t, env, Recording{})
	if strings.Contains(data+notes, "hidden-") {
		t.Errorf("a value is recorded:\n%s\n%s", data, notes)
	}
	allowed := 0
	for _, r := range Table {
		if recordable(r.Name) {
			allowed++
		} else if entry := strings.Contains(data, `"key": "`+r.Name+`"`); entry == slices.Contains(slices.Concat(secret, everyJob), r.Name) && env[r.Name] != "" {
			t.Errorf("%s is recorded: %t", r.Name, entry)
		} else if entry && !strings.Contains(notes, r.Name+" is recorded without its value") {
			t.Errorf("%s: no note", r.Name)
		}
	}
	t.Logf("%d names of the table are recorded, %d are secret, %d are a job's", allowed, len(secret), len(jobOnly))
	for _, name := range slices.Concat(secret, jobOnly) {
		if strings.Contains(data, `"`+name+`"`) {
			t.Errorf("%s is recorded", name)
		}
	}
	for _, name := range []string{"DEPLOY", "API_KEY", "PATH", "GITLAB_TOKEN", "CI_MY_OWN", "CI_COMMIT_MESSAGE", "CI_PROJECT_TITLE", "CI_CONFIG_PATH", "GITLAB_USER_EMAIL"} {
		if _, state := c.Variable(name).Get(); state != Unknown && name != "GITLAB_USER_EMAIL" || !strings.Contains(notes, name) {
			t.Errorf("%s: state %d, notes:\n%s", name, state, notes)
		}
	}

	for _, name := range secret {
		for _, opts := range []Recording{{Values: []string{name}}, {Masked: []string{name}}} {
			if _, _, err := Record(env, opts); err == nil || strings.Contains(err.Error(), "hidden-") {
				t.Errorf("%s asked for: %v", name, err)
			}
		}
	}
}

func TestRecordValues(t *testing.T) {
	env := pushEnv(map[string]string{"DEPLOY": "production", "KEY": "12345678", "PRICE": "5$", "PEM": "/builds/group/app.tmp/PEM", "SHORT": "abc",
		"CI_JOB_TOKEN": "glcbt-123456", "AUTH": "x:glcbt-123456", "CI_JOB_NAME": "j", "CI_PROJECT_DESCRIPTION": "", "GITLAB_FEATURES": "",
		"CI_PROJECT_NAME": "overridden"})
	data, c, notes := record(t, env, Recording{Values: []string{"DEPLOY", "PRICE"}, Masked: []string{"KEY"}, ChangedPaths: None[[]string](), Commit: "author A <a@example.com>\n\nAdd x"})
	want := map[string]Variable{
		"DEPLOY": {Name: "DEPLOY", Value: "production", Origin: "project"},
		"PRICE":  {Name: "PRICE", Value: "5$", Origin: "project", Raw: true},
		"KEY":    {Name: "KEY", Value: "12345678", Origin: "project", Raw: true, Masked: true},
	}
	for _, v := range c.Variables {
		if w, ok := want[v.Name]; ok && w != v {
			t.Errorf("%+v, want %+v", v, w)
		}
	}
	for name, state := range map[string]State{
		"DEPLOY": Given, "PRICE": Given, "KEY": Given, "AUTH": Unknown, "PEM": Unknown, // by name
		"CI_OPEN_MERGE_REQUESTS": Absent, "CI_COMMIT_TAG": Absent, "CI_PIPELINE_NAME": Absent,
		"CI_PROJECT_DESCRIPTION": Unknown, "GITLAB_FEATURES": Unknown, "CI_PROJECT_NAME": Unknown, "CI_COMMIT_MESSAGE": Given,
	} {
		if _, got := c.Variable(name).Get(); got != state {
			t.Errorf("%s: state %d, want %d", name, got, state)
		}
	}
	if _, state := c.ChangedPaths.Get(); state != Absent || !strings.Contains(data, `"changed_paths": null`) || !strings.Contains(notes, "CI_PROJECT_NAME is recorded without") {
		t.Errorf("%d\n%s", state, notes)
	}

	for why, tc := range map[string]struct {
		env  map[string]string
		opts Recording
	}{
		"not the environment":   {map[string]string{"CI_JOB_ID": ""}, Recording{}},
		"has an environment":    {map[string]string{"CI_ENVIRONMENT_NAME": "prod"}, Recording{}},
		"not simulated":         {map[string]string{"CI_PIPELINE_SOURCE": "parent_pipeline"}, Recording{}},
		"holds the value of":    {map[string]string{"CI_COMMIT_BRANCH": "b-glcbt-123456"}, Recording{}},
		"a credential":          {nil, Recording{Values: []string{"CI_JOB_TOKEN"}}},
		"a variable of the job": {nil, Recording{Values: []string{"CI_JOB_NAME"}}},
		"not set":               {nil, Recording{Values: []string{"NOPE"}}},
		"asked for twice":       {nil, Recording{Values: []string{"DEPLOY"}, Masked: []string{"DEPLOY"}}},
		"holds the one of":      {nil, Recording{Masked: []string{"AUTH"}}},
		"not asked for":         {map[string]string{"URL": "x://u:glsecret-1@h", "PASS": "glsecret-1"}, Recording{Values: []string{"URL"}}},
		"a file variable":       {nil, Recording{Values: []string{"PEM"}}},
		"SHORT cannot be mask":  {nil, Recording{Masked: []string{"SHORT"}}},
	} {
		all := pushEnv(env)
		for k, v := range tc.env {
			all[k] = v
		}
		data, _, err := Record(all, tc.opts)
		if err == nil || !strings.Contains(err.Error(), why) || data != nil || strings.Contains(err.Error(), "glcbt") || strings.Contains(err.Error(), "glsecret") || strings.Contains(err.Error(), "abc") {
			t.Errorf("want an error with %q, got %v", why, err)
		}
	}
}

// The variables the pipeline of every context of the shared table gives a job
// are recorded in a file this reader accepts, and that says the same of each.
func TestRecordSharedContexts(t *testing.T) {
	data, err := os.ReadFile("testdata/contexts.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Name    string
		Context json.RawMessage
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	recorded := 0
	for _, r := range rows {
		c, err := Parse(r.Context)
		if err != nil || c.Pipeline == nil || c.Pipeline.Source == "" || !c.Pipeline.RefKnown() {
			continue
		}
		recorded++
		env := map[string]string{"CI_JOB_ID": "1"}
		for _, v := range c.Variables {
			env[v.Name] = v.Value
		}
		for _, p := range Table {
			f, _ := c.Derived(p.Name)
			if v, state := f.Get(); state == Given {
				env[p.Name] = v
			}
		}
		switch c.Pipeline.Source { // what else shows the source
		case "schedule":
			env["CI_PIPELINE_SCHEDULE_DESCRIPTION"] = "nightly"
		case "trigger":
			env["CI_PIPELINE_TRIGGERED"] = "true"
		}
		_, got, notes := record(t, env, Recording{ChangedPaths: c.ChangedPaths})
		if strings.Contains(notes, "do not agree") {
			t.Errorf("%s: %s", r.Name, notes)
		}
		for _, p := range Table {
			v, set := env[p.Name]
			g, state := got.Variable(p.Name).Get()
			if p.Job || state == Unknown || p.Name == "CI_PIPELINE_IID" {
				continue
			}
			if set != (state == Given) || g != v {
				t.Errorf("%s: %s is %q (%d), the job has %q (%t)", r.Name, p.Name, g, state, v, set)
			}
		}
	}
	if recorded < 60 {
		t.Errorf("only %d contexts", recorded)
	}
}

// What reads a variable given by its key alone is not known, whatever else the
// file says of it.
func TestKeyAlone(t *testing.T) {
	c, err := Parse([]byte(head + `"pipeline": {"source": "push", "branch": "main"}, "variables": [
		{"key": "A"}, {"key": "B", "value": "1"}, {"key": "B"}, {"key": "CI_COMMIT_BRANCH"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A", "B", "CI_COMMIT_BRANCH"} {
		if _, state := c.Variable(name).Get(); state != Unknown {
			t.Errorf("%s: state %d", name, state)
		}
		if slices.ContainsFunc(c.IncludeVariables(), func(v Variable) bool { return v.Name == name }) {
			t.Errorf("%s has a value in includes", name)
		}
	}
}

// The names GitLab sets once the pipeline exists are recorded by key when the job
// has them, and the file says which facts no job sees.
func TestRecordNotKnown(t *testing.T) {
	env := pushEnv(map[string]string{"CI_PIPELINE_NAME": "a-name", "CI_JOB_TOKEN": "glcbt-123456", "CI_PROJECT_NAME": "x-glcbt-123456"})
	data, c, notes := record(t, env, Recording{})
	if _, state := c.Variable("CI_PIPELINE_NAME").Get(); state != Unknown || strings.Contains(data+notes, "a-name") || !strings.Contains(notes, "CI_PIPELINE_NAME is recorded without") {
		t.Errorf("CI_PIPELINE_NAME: state %d\n%s\n%s", state, data, notes)
	}
	if _, state := c.Variable("CI_PIPELINE_CREATED_AT").Get(); state != Absent {
		t.Errorf("CI_PIPELINE_CREATED_AT, which the job does not have: state %d", state)
	}
	// Not the name that project.full_path gives: the job says that it is another.
	if _, state := c.Variable("CI_PROJECT_NAME").Get(); state != Unknown || strings.Contains(data+notes, "glcbt") {
		t.Errorf("CI_PROJECT_NAME: state %d\n%s", state, notes)
	}
	if !c.InputsNotKnown || !c.ScopedNotKnown || !strings.Contains(notes, NotKnownScoped) || !strings.Contains(notes, `"inputs"`) {
		t.Errorf("not_known:\n%s\n%s", data, notes)
	}
	if !c.HiddenNotKnown || !strings.Contains(notes, NotKnownHidden) {
		t.Errorf("not_known:\n%s\n%s", data, notes)
	}
	if _, _, err := Record(env, Recording{Values: []string{"CI_PIPELINE_NAME"}}); err == nil || !strings.Contains(err.Error(), "by hand") || strings.Contains(err.Error(), "a-name") {
		t.Errorf("asked for: %v", err)
	}
}

// A variable some jobs have is recorded by key when this one has it, and one that
// every job has is not in the file: `not_known` speaks for it.
func TestRecordNamesOfAJob(t *testing.T) {
	for _, tc := range []struct {
		name, value, source string
		entry               bool
	}{
		{"CI_JOB_MANUAL", "true", "push", true}, {"CI_NODE_INDEX", "1", "push", true}, {"CI_ENVIRONMENT_TIER", "x", "push", true},
		{"KUBE_NAMESPACE", "x", "push", true}, {"CI_PIPELINE_TRIGGERED", "true", "push", true}, {"CI_PIPELINE_TRIGGERED", "x", "trigger", true},
		{"CI_PIPELINE_TRIGGERED", "true", "trigger", false}, // whoever sets it, each rule reads true
		{"CI_JOB_NAME", "x", "push", false}, {"CI_NODE_TOTAL", "1", "push", false}, {"CI_REGISTRY_USER", "x", "push", false}, {"KUBE_TOKEN", "x", "push", false},
	} {
		data, c, notes := record(t, pushEnv(map[string]string{tc.name: tc.value, "CI_PIPELINE_SOURCE": tc.source}), Recording{})
		if got := slices.Contains(c.NotGiven(), tc.name); got != tc.entry || got != strings.Contains(notes, tc.name+" is recorded without") {
			t.Errorf("%s=%s, %s: by key %t\n%s\n%s", tc.name, tc.value, tc.source, got, data, notes)
		}
		if !tc.entry && tc.name != "CI_PIPELINE_TRIGGERED" && !slices.Contains(c.Hidden(), tc.name) {
			t.Errorf("%s: nothing says that it is not known", tc.name)
		}
	}
}

// A text people write is recorded with its value only when it is certain that
// the job has it as it was written: what the runner replaced leaves no trace.
func TestRecordTexts(t *testing.T) {
	env := pushEnv(map[string]string{"CI_COMMIT_MESSAGE": "Fix ", "CI_COMMIT_AUTHOR": "A <a@x>", "CI_PROJECT_TITLE": "App", "CI_PROJECT_TOPICS": "", "GITLAB_USER_NAME": "Ann"})
	values := func(t *testing.T, opts Recording) (out []string) {
		_, c, notes := record(t, env, opts)
		for _, name := range []string{"CI_COMMIT_MESSAGE", "CI_COMMIT_AUTHOR", "CI_PROJECT_TITLE", "CI_PROJECT_TOPICS", "GITLAB_USER_NAME"} {
			given := slices.ContainsFunc(c.Variables, func(v Variable) bool { return v.Name == name })
			if given == slices.Contains(c.NotGiven(), name) || given == strings.Contains(notes, name) {
				t.Errorf("%s: value %t\n%s", name, given, notes)
			}
			if given {
				out = append(out, name)
			}
		}
		return out
	}
	for why, tc := range map[string]struct {
		opts Recording
		want []string
	}{
		"no clone":        {Recording{}, []string{"CI_PROJECT_TITLE"}},
		"no reference":    {Recording{Commit: "author A <a@x>\n\nFix "}, []string{"CI_COMMIT_MESSAGE", "CI_COMMIT_AUTHOR", "CI_PROJECT_TITLE"}},
		"a reference":     {Recording{Commit: "author A <a@x>\n\nFix $NOPE"}, []string{"CI_PROJECT_TITLE"}},
		"a reference, %":  {Recording{Commit: "author A <a@x>\n\nFix %NOPE%"}, []string{"CI_PROJECT_TITLE"}},
		"not UTF-8":       {Recording{Commit: "author A <a@x>\n\nFix \xff"}, []string{"CI_PROJECT_TITLE"}},
		"only the tag's":  {Recording{Tag: "tag v1"}, []string{"CI_PROJECT_TITLE"}},
		"another message": {Recording{Commit: "author A <a@x>\n\nFix it"}, []string{"CI_COMMIT_AUTHOR", "CI_PROJECT_TITLE"}},
		"asked for":       {Recording{Values: []string{"GITLAB_USER_NAME"}}, []string{"CI_PROJECT_TITLE", "GITLAB_USER_NAME"}},
	} {
		if got := values(t, tc.opts); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", why, got, tc.want)
		}
	}
}

// What includes read for a name of a job, with HiddenNotKnown: only a variable
// that wins over the project's, or the project's own, gives it.
func TestHidden(t *testing.T) {
	const flag = `"not_known": ["variables_named_like_job_variables"], `
	for name, tc := range map[string]struct {
		json string
		want State
	}{
		"not known":            {flag + `"variables": []`, Unknown},
		"without the name":     {`"variables": []`, Absent},
		"the project's":        {flag + `"variables": [{"key": "CI_RUNNER_ID", "value": "1", "origin": "project"}]`, Given},
		"scoped":               {flag + `"variables": [{"key": "CI_RUNNER_ID", "value": "1", "origin": "project", "environment_scope": "prod"}]`, Unknown},
		"the group's":          {flag + `"variables": [{"key": "CI_RUNNER_ID", "value": "1", "origin": "group"}]`, Unknown},
		"the pipeline's":       {flag + `"variables": [{"key": "CI_RUNNER_ID", "value": "1", "origin": "pipeline"}]`, Given},
		"another name of ours": {flag + `"variables": [{"key": "CI_JOB_ID", "value": "1", "origin": "project"}]`, Unknown},
	} {
		c, err := Parse([]byte(head + `"pipeline": {"source": "push", "branch": "main"}, ` + tc.json + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, got := c.Variable("CI_RUNNER_ID").Get(); got != tc.want {
			t.Errorf("%s: state %d, want %d", name, got, tc.want)
		}
		if _, got := c.Variable("CI_COMMIT_BRANCH").Get(); got != Given {
			t.Errorf("%s: CI_COMMIT_BRANCH: state %d", name, got)
		}
	}
}

// A variable the project may have replaced is not certain: an entry without its
// origin, and a name the configuration sets that a field gives.
func TestHiddenPredefined(t *testing.T) {
	c, err := Parse([]byte(head + `"pipeline": {"source": "push", "branch": "main"}, "not_known": ["variables_named_like_job_variables"], "variables": [
		{"key": "CI_PROJECT_ID", "value": "1"}, {"key": "CI_REGISTRY", "value": "r", "origin": "predefined"}, {"key": "CI_OPEN_MERGE_REQUESTS", "value": null},
		{"key": "CI_COMMIT_REF_NAME", "value": "main"}, {"key": "CI_PIPELINE_IID", "value": "7"}, {"key": "CI_SERVER_URL", "value": "x", "origin": "project"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]State{"CI_PROJECT_ID": Unknown, "CI_REGISTRY": Given, "CI_OPEN_MERGE_REQUESTS": Absent,
		"CI_COMMIT_REF_NAME": Given, "CI_PIPELINE_IID": Unknown, "CI_SERVER_URL": Given, "CI_COMMIT_BRANCH": Given} {
		if _, got := c.Variable(name).Get(); got != want {
			t.Errorf("%s: state %d, want %d", name, got, want)
		}
	}
	configured := c.Hidden("CI_COMMIT_BRANCH", "CI_PROJECT_TOPICS", "CI_COMMIT_TAG", "CI_OPEN_MERGE_REQUESTS", "CI_REGISTRY", "KUBE_NAMESPACE", "OWN")
	if want := append(c.Hidden(), "CI_COMMIT_BRANCH", "CI_PROJECT_TOPICS"); !slices.Equal(configured, want) { // the job has no CI_COMMIT_TAG
		t.Errorf("%v, want %v", configured, want)
	}
}

// Two variables of a job of which GitLab makes one from the other have no value in
// the file when they do not agree.
func TestRecordContradicted(t *testing.T) {
	env := pushEnv(map[string]string{
		"CI_SERVER_URL": "https://gitlab.example.com", "CI_SERVER_PROTOCOL": "https", "CI_API_V4_URL": "https://gitlab.example.com/api/v4",
		"CI_API_GRAPHQL_URL": "https://gitlab.example.com/api/graphql", "CI_PROJECT_PATH": "Group/app", "CI_PROJECT_URL": "https://gitlab.example.com/Group/app",
		"CI_REGISTRY": "r.example.com", "CI_REGISTRY_IMAGE": "r.example.com/group/app",
		"CI_SERVER_VERSION": "19.7.0-ee", "CI_SERVER_VERSION_MAJOR": "19", "CI_SERVER_VERSION_MINOR": "7", "CI_SERVER_VERSION_PATCH": "0",
	})
	if _, c, notes := record(t, env, Recording{}); strings.Contains(notes, "do not agree") || slices.Contains(c.NotGiven(), "CI_SERVER_URL") {
		t.Errorf("GitLab's own: %s", notes)
	}
	for name, other := range map[string]string{
		"CI_API_V4_URL": "CI_SERVER_URL", "CI_API_GRAPHQL_URL": "CI_SERVER_URL", "CI_SERVER_PROTOCOL": "CI_SERVER_URL",
		"CI_PROJECT_URL": "CI_SERVER_URL", "CI_REGISTRY": "CI_REGISTRY_IMAGE", "CI_REGISTRY_IMAGE": "CI_REGISTRY",
		"CI_SERVER_VERSION": "CI_SERVER_VERSION_MINOR", "CI_SERVER_VERSION_MAJOR": "CI_SERVER_VERSION", "CI_SERVER_URL": "CI_API_V4_URL",
	} {
		own := pushEnv(env)
		own[name] = "https://my-own/Group/app"
		data, c, notes := record(t, own, Recording{})
		for _, name := range []string{name, other} {
			if !slices.Contains(c.NotGiven(), name) || !strings.Contains(notes, name+" is recorded without its value") || strings.Contains(data+notes, "my-own") {
				t.Errorf("%s: %s\n%s", name, data, notes)
			}
		}
	}
}
