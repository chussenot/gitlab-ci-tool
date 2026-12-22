package evalctx

import (
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
)

func TestNewUsesDefaultProfile(t *testing.T) {
	c := New()
	if got, want := c.Profile.MaxIncludes, gitlabversion.DefaultProfile().MaxIncludes; got != want {
		t.Errorf("MaxIncludes = %d, want %d", got, want)
	}
	if len(c.Variables) != 0 || c.Project != "" || c.Ref != "" || c.SHA != "" {
		t.Errorf("New() = %+v, want empty project data", c)
	}
}

func TestParse(t *testing.T) {
	c, err := Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1",
		"variables": [{"key": "A", "value": "Ab+/Cd9_@:.~-=", "masked": true}, {"key": "F", "value": "x", "file": true}],
		"project": {"full_path": "g/p", "sha": "abc"}, "changed_paths": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Variables) != 2 || !c.Variables[0].Masked || !c.Variables[1].File || c.Project != "g/p" || c.SHA != "abc" {
		t.Errorf("Parse = %+v", c)
	}
	if paths, state := c.ChangedPaths.Get(); state != Given || len(paths) != 0 || c.ServerFQDN != DefaultServerFQDN {
		t.Errorf("changed paths %#v, server %q: want empty, known; default server", c.ChangedPaths, c.ServerFQDN)
	}
	c, err = Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "changed_paths": null}`))
	if _, state := c.ChangedPaths.Get(); err != nil || state != Absent {
		t.Errorf("null changed paths: %#v, %v", c.ChangedPaths, err)
	}
	for _, bad := range []string{`{"schema": "gitlab-ci-tool/context/v1", "variabels": []}`, `{"schema": "v2"}`, `{}`, `[`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A"}]}`,
		// Ci::Maskable::REGEX: 8 characters at least, of its alphabet.
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "1234567", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "12345678 ", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "pässwörd1", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "12345678%", "masked": true}]}`,
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "value": "12345678\n", "masked": true}]}`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse(%s) succeeded", bad)
		}
	}
}

const head = `{"schema": "gitlab-ci-tool/context/v1", `

func TestRoundTrip(t *testing.T) {
	in := []byte(head + `"server_fqdn": "g.example", "project": {"full_path": "g/p", "sha": "a", "default_branch": "main", "kubernetes_active": false},
	"pipeline": {"source": "merge_request_event", "ref_protected": false, "merge_request": {"iid": 7, "source_branch": "f", "target_branch": "main", "event_type": "detached", "title": "t", "draft": false, "labels": []}},
	"changed_paths": null, "diffs": {"main": ["a"], "gone": null}, "existing_files": [], "inputs": {},
	"variables": [{"key": "D", "value": "1", "origin": "project", "protected": true, "environment_scope": "prod/*", "raw": true}, {"key": "CI_OPEN_MERGE_REQUESTS", "value": null}]}`)
	var f file
	if err := json.Unmarshal(in, &f); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	a, errA := Parse(in)
	b, errB := Parse(out)
	// Inputs keep their written bytes.
	a.Inputs, b.Inputs = nil, nil
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
		t.Errorf("round trip: %v %v\n%+v\n%+v", errA, errB, a, b)
	}
}

func TestSources(t *testing.T) {
	for _, source := range []string{"chat", "parent_pipeline"} {
		_, err := Parse([]byte(head + `"pipeline": {"source": "` + source + `", "branch": "m"}}`))
		if err == nil || !strings.Contains(err.Error(), "are not simulated") {
			t.Errorf("%s: %v", source, err)
		}
	}
	// Without server_fqdn the default server name is not a fact to contradict.
	if _, err := Parse([]byte(head + `"pipeline": {"source": "push", "branch": "m"},
		"variables": [{"key": "CI_SERVER_FQDN", "value": "a"}, {"key": "CI_SERVER_FQDN", "value": "b"}]}`)); err != nil {
		t.Error(err)
	}
}

func TestOriginRank(t *testing.T) {
	// The file lists the origins highest first.
	c, err := Parse([]byte(head + `"variables": [{"key": "CI_COMMIT_TITLE", "value": "s", "origin": "schedule"},
		{"key": "CI_COMMIT_TITLE", "value": "pl", "origin": "pipeline"}, {"key": "CI_COMMIT_TITLE", "value": "pr", "origin": "project"},
		{"key": "CI_COMMIT_TITLE", "value": "g", "origin": "group"}, {"key": "CI_COMMIT_TITLE", "value": "i", "origin": "instance"},
		{"key": "CI_COMMIT_TITLE", "value": "pd"}, {"key": "B", "value": "pl", "origin": "pipeline"},
		{"key": "B", "value": "pr1"}, {"key": "B", "value": "pr2"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, v := range c.IncludeVariables() {
		order = append(order, v.Value)
	}
	if got, want := strings.Join(order, " "), "pd i g pr pr1 pr2 pl pl s"; got != want {
		t.Errorf("order %q, want %q", got, want)
	}
	for name, want := range map[string]string{"CI_COMMIT_TITLE": "s", "B": "pl"} {
		if got, _ := c.Variable(name).Get(); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestChangedPathsStates(t *testing.T) {
	for pipeline, want := range map[string]State{
		``: Absent,
		`"pipeline": {"source": "push", "branch": "m"}`:     Unknown,
		`"pipeline": {"source": "webide", "branch": "m"}`:   Unknown,
		`"pipeline": {"source": "push", "tag": "v"}`:        Absent,
		`"pipeline": {"source": "schedule", "branch": "m"}`: Absent,
		`"pipeline": {"source": "web", "branch": "m"}`:      Absent,
	} {
		comma := ""
		if pipeline != "" {
			comma = ", "
		}
		c, err := Parse([]byte(strings.TrimSuffix(head, ", ") + comma + pipeline + "}"))
		if _, got := c.ChangedPaths.Get(); err != nil || got != want {
			t.Errorf("%s: %d %v, want %d", pipeline, got, err, want)
		}
		if _, got := c.Diff("main").Get(); got != Unknown {
			t.Errorf("%s: unlisted diff %d", pipeline, got)
		}
		c.RefsComplete = true
		if _, got := c.Diff("main").Get(); got != Absent {
			t.Errorf("%s: unlisted diff of a complete list %d", pipeline, got)
		}
	}
}

func TestVariableStates(t *testing.T) {
	c, err := Parse([]byte(head + `"pipeline": {"source": "merge_request_event", "merge_request": {"iid": 1, "source_branch": "f", "target_branch": "m", "labels": []}},
	"variables": [{"key": "CI_OPEN_MERGE_REQUESTS", "value": null}, {"key": "P", "value": "1", "protected": true},
	{"key": "S", "value": "1", "environment_scope": "prod"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]State{
		"CI_PIPELINE_SOURCE": Given, "CI_COMMIT_REF_NAME": Given, "CI_COMMIT_BRANCH": Absent, "CI_COMMIT_TAG": Absent,
		"CI_MERGE_REQUEST_LABELS": Absent, "CI_MERGE_REQUEST_TITLE": Unknown, "CI_DEFAULT_BRANCH": Unknown,
		"CI_COMMIT_MESSAGE": Unknown, "CI_SERVER_FQDN": Unknown, "CI_OPEN_MERGE_REQUESTS": Absent,
		"CI_JOB_NAME": Absent, "DEPLOY": Absent, "P": Unknown, "S": Absent,
	} {
		if _, got := c.Variable(name).Get(); got != want {
			t.Errorf("%s: state %d, want %d", name, got, want)
		}
	}
	for _, v := range c.IncludeVariables() {
		if v.Name == "P" || v.Name == "S" {
			t.Errorf("IncludeVariables holds %s", v.Name)
		}
	}
	// Without a pipeline nothing is unknown but what protection hides.
	if _, got := c.WithoutPipeline().Variable("CI_COMMIT_MESSAGE").Get(); got != Absent {
		t.Errorf("without a pipeline: %d", got)
	}
}

// GitLab joins the labels in the order of its database's collation: with two
// or more the tool is certain only of a value the file gives.
func TestMergeRequestLabels(t *testing.T) {
	for _, tc := range []struct {
		labels, entry, want string
		state               State
	}{
		{labels: `["b"]`, want: "b", state: Given},
		{labels: `["b", "a"]`, state: Unknown},
		{labels: `["b", "a"]`, entry: `, "variables": [{"key": "CI_MERGE_REQUEST_LABELS", "value": "a,b", "origin": "predefined"}]`, want: "a,b", state: Given},
	} {
		c, err := Parse([]byte(head + `"pipeline": {"source": "merge_request_event", "merge_request": {"iid": 1, "source_branch": "f", "target_branch": "m", "labels": ` + tc.labels + `}}` + tc.entry + `}`))
		if err != nil {
			t.Fatalf("%s%s: %v", tc.labels, tc.entry, err)
		}
		if got, state := c.Variable("CI_MERGE_REQUEST_LABELS").Get(); got != tc.want || state != tc.state {
			t.Errorf("%s%s: %q, state %d; want %q, state %d", tc.labels, tc.entry, got, state, tc.want, tc.state)
		}
	}
}

// Every row of the table names its Ruby line; with a checkout of the pin
// (GITLAB_DIR), the line holds the name.
func TestPredefinedTable(t *testing.T) {
	dir, seen, files := os.Getenv("GITLAB_DIR"), map[string]bool{}, map[string][]string{}
	for _, r := range Table {
		if seen[r.Name] {
			t.Errorf("%s: two rows", r.Name)
		}
		seen[r.Name] = true
		if r.File == "" || r.Line <= 0 || r.When == "" {
			t.Errorf("%s: no Ruby file and line, or no condition: %+v", r.Name, r)
			continue
		}
		if dir == "" {
			continue
		}
		if files[r.File] == nil {
			out, err := exec.Command("git", "-C", dir, "show", "HEAD:"+r.File).Output()
			if err != nil {
				t.Fatal(err)
			}
			files[r.File] = strings.Split(string(out), "\n")
		}
		if lines := files[r.File]; r.Line > len(lines) || !strings.Contains(lines[r.Line-1], "'"+r.Name+"'") {
			t.Errorf("%s: %s:%d does not set it", r.Name, r.File, r.Line)
		}
	}
}

// An entry that contradicts a derived value is refused, not only for the
// branch and source names.
func TestContradiction(t *testing.T) {
	_, err := Parse([]byte(`{"schema":"` + Schema + `","pipeline":{"source":"merge_request_event",
		"merge_request":{"iid":7,"source_branch":"a","target_branch":"b"}},
		"variables":[{"key":"CI_MERGE_REQUEST_IID","value":"8"}]}`))
	if err == nil || !strings.Contains(err.Error(), "pipeline.merge_request.iid") {
		t.Errorf("error %v", err)
	}
}
