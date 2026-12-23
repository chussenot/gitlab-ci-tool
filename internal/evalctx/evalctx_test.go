package evalctx

import (
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"slices"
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
		`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "A", "origin": "project"}]}`,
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
	"changed_paths": ["a"], "diffs": {"main": ["a"], "gone": null}, "existing_files": [], "inputs": {},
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
	// Inputs keep their written bytes, and the file its own.
	a.Inputs, b.Inputs, a.File, b.File, a.InputsAt, b.InputsAt = nil, nil, nil, nil, 0, 0
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
		t.Errorf("round trip: %v %v\n%+v\n%+v", errA, errB, a, b)
	}
}

// TestInputsAt: InputsAt is where Inputs is written.
func TestInputsAt(t *testing.T) {
	for _, fields := range []string{
		`"inputs":{"a":1}}`,
		`"variables": [{"key": "inputs", "value": "{}"}], "existing_files": ["inputs"], "inputs" :   {"a": "é"} , "server_fqdn": "x"}`,
	} {
		data := []byte(head + fields)
		c, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(c.File[c.InputsAt:][:len(c.Inputs)]); got != string(c.Inputs) || got[0] != '{' {
			t.Errorf("%s: %q at %d, inputs %q", fields, got, c.InputsAt, c.Inputs)
		}
	}
}

// A null in a list of strings is a usage error naming the item, and a field
// name is matched with its case. What is no field name is free: a key of inputs
// or diffs, a value.
func TestNullItemAndNameCase(t *testing.T) {
	const push, mr = `"pipeline": {"source": "push", "branch": "m"}`, `{"iid": 1, "source_branch": "f", "target_branch": "m"`
	for fields, want := range map[string]string{
		push + `, "changed_paths": ["a", null]`:               `field "changed_paths[1]": want a string, got null`,
		`"existing_files": [null]`:                            `field "existing_files[0]": want a string, got null`,
		`"diffs": {"z": [null], "b": null, "a": ["x", null]}`: `field "diffs.a[1]": want a string, got null`,
		`"pipeline": {"source": "merge_request_event", "merge_request": ` + mr + `, "labels": [null]}}`: `field "pipeline.merge_request.labels[0]": want a string, got null`,
		`"Pipeline": {"source": "push", "branch": "m"}`:                                                 `field "Pipeline": unknown name`,
		`"pipeline": {"Source": "push"}, "pipeline": {"branch": "m"}`:                                   `field "pipeline.Source": unknown name`,
		`"pipeline": {"\u017fource": "push", "branch": "m"}`:                                            `field "pipeline.ſource": unknown name`,
		`"pipeline": {"source": "merge_request_event", "merge_request": ` + mr + `, "Title": "t"}}`:     `field "pipeline.merge_request.Title": unknown name`,
		`"project": {"SHA": "a"}`: `field "project.SHA": unknown name`,
		`"project": null, "variables": [{"key": "A", "value": "1"}, {"key": "B", "Value": "2", "value": "3"}]`:      `field "variables[1].Value": unknown name`,
		`"inputs": {"A": [null, {"B": 1e999}]}, "diffs": {"DEV": ["A"]}, "variables": [{"key": "A", "value": "B"}]`: "",
	} {
		_, err := Parse([]byte(head + fields + "}"))
		if (err != nil) != (want != "") || err != nil && !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v, want %q", fields, err, want)
		}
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

// GitLab has changes for a push to a branch and a merge request only. For every
// source: what a changes clause reads without changed_paths, and whether a list
// is accepted. Where a recording can be made, rules/changes-source-<source>
// holds GitLab's answer (TestRulesDecisions, internal/compat).
func TestChangedPathsStates(t *testing.T) {
	branch := func(source string) string { return `"pipeline": {"source": "` + source + `", "branch": "m"}` }
	want := map[string]State{
		`"inputs": {}`: Absent, // no pipeline
		`"pipeline": {"source": "push", "tag": "v"}`: Absent,
	}
	for _, s := range sources {
		switch s {
		case "push":
			want[branch(s)] = Unknown
		case "merge_request_event":
			want[`"pipeline": {"source": "merge_request_event", "merge_request": {"iid": 1, "source_branch": "f", "target_branch": "m"}}`] = Unknown
		default:
			want[branch(s)] = Absent
		}
	}
	for fields, want := range want {
		c, err := Parse([]byte(head + fields + "}"))
		if _, got := c.ChangedPaths.Get(); err != nil || got != want {
			t.Errorf("%s: %d %v, want %d", fields, got, err, want)
		}
		for _, list := range []string{`["a"]`, `[]`} {
			_, err := Parse([]byte(head + `"changed_paths": ` + list + ", " + fields + "}"))
			if refused := want == Absent && c.Pipeline != nil; (err != nil) != refused {
				t.Errorf("%s with %s: %v", fields, list, err)
			}
		}
		if _, got := c.Diff("main").Get(); got != Unknown {
			t.Errorf("%s: unlisted diff %d", fields, got)
		}
		c.RefsComplete = true
		if _, got := c.Diff("main").Get(); got != Absent {
			t.Errorf("%s: unlisted diff of a complete list %d", fields, got)
		}
	}
}

// testdata/contexts.json is one table for this reader and the recorder's
// (tools/oracle/test/context_test.rb): `refused` is what both errors name.
// `recorder: refuses` is a context the tool reads and no recording can be made
// of; `later` one the recorder refuses only once GitLab's code has answered,
// with `late` where only the recorder does.
func TestSharedContexts(t *testing.T) {
	data, err := os.ReadFile("testdata/contexts.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Name, Refused string
		Context       json.RawMessage
		Raw           string // a context the table cannot hold as an object
		Syntax        bool   // not JSON: both refuse, each in its parser's words
	}
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) < 100 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for _, r := range rows {
		if r.Raw != "" {
			r.Context = json.RawMessage(r.Raw)
		}
		_, err := Parse(r.Context)
		if (err != nil) != (r.Refused != "" || r.Syntax) || err != nil && !strings.Contains(err.Error(), r.Refused) {
			t.Errorf("%s: want an error with %q, got %v", r.Name, r.Refused, err)
		}
	}
}

// The table is UTF-8 text, so it cannot hold these bytes: one U+FFFD each, as the
// recorder's reader is tested to read them (test_bytes_that_are_not_utf8 in
// tools/oracle/test/context_test.rb).
func TestBytesThatAreNotUTF8(t *testing.T) {
	c, err := Parse([]byte(head + "\"variables\": [{\"key\": \"A\", \"value\": \"x\xE2\x82y\", \"origin\": \"project\"}]}"))
	if v, _ := c.Variable("A").Get(); err != nil || v != "x\uFFFD\uFFFDy" {
		t.Errorf("A is %q, %v", v, err)
	}
}

// What the trigger API adds is not known, unless an entry of origin pipeline
// gives it or says it is not set. An entry of a lower origin does not: the
// pipeline's variable would win.
func TestTriggerVariables(t *testing.T) {
	const payload, body = "TRIGGER_PAYLOAD", "TRIGGER_REQUEST_BODY"
	entry := func(name, value, more string) string {
		return `, "variables": [{"key": "` + name + `", "value": ` + value + more + `}]`
	}
	for _, tc := range []struct {
		source, entry string
		payload, body State
	}{
		{"trigger", "", Unknown, Unknown},
		{"pipeline", "", Unknown, Unknown},
		{"push", "", Absent, Absent},
		{"web", "", Absent, Absent},
		{"api", "", Absent, Absent},
		{"schedule", "", Absent, Absent},
		{"trigger", entry(payload, `"{}"`, ``), Given, Unknown},
		{"trigger", entry(payload, `"{}"`, `, "origin": "pipeline"`), Given, Unknown},
		{"trigger", entry(payload, `"{}"`, `, "origin": "project"`), Unknown, Unknown},
		{"trigger", entry(body, `null`, ``), Unknown, Absent},
		{"pipeline", entry(payload, `null`, ``), Absent, Unknown},
		{"push", entry(payload, `"x"`, ``), Given, Absent},
	} {
		c, err := Parse([]byte(head + `"pipeline": {"source": "` + tc.source + `", "branch": "m"}` + tc.entry + `}`))
		if err != nil {
			t.Fatalf("%s%s: %v", tc.source, tc.entry, err)
		}
		for name, want := range map[string]State{payload: tc.payload, body: tc.body} {
			if _, got := c.Variable(name).Get(); got != want {
				t.Errorf("%s%s: %s: state %d, want %d", tc.source, tc.entry, name, got, want)
			}
			held := slices.ContainsFunc(c.IncludeVariables(), func(v Variable) bool { return v.Name == name })
			if held != (want == Given) {
				t.Errorf("%s%s: IncludeVariables holds %s: %v", tc.source, tc.entry, name, held)
			}
		}
	}
}

// GitLab's messages, as recorded in simulate/variables-*.
func TestVariablesError(t *testing.T) {
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{nil, ""},
		{[]string{"A", "a", " B\n", "1"}, ""},
		{[]string{"B", "A", "A", "B", "MY-VAR"}, "Duplicate variable names: B, A"},
		{[]string{"A", "A"}, "Duplicate variable name: A"},
		{[]string{"A", "A "}, ""}, // compared as written
		{[]string{"A", "MY-VAR", ""}, "Failed to build pipeline variables: Validation failed: Key can contain only letters, digits and '_'."},
		{[]string{" "}, "Failed to build pipeline variables: Validation failed: Key can't be blank, Key can contain only letters, digits and '_'."},
		{[]string{strings.Repeat("A", 256)}, "Failed to build pipeline variables: Validation failed: Key is too long (maximum is 255 characters)"},
	} {
		if got := variablesError(tc.keys); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.keys, got, tc.want)
		}
	}
	c, err := Parse([]byte(head + `"variables": [{"key": "A-B", "value": "1", "origin": "pipeline"}, {"key": " C ", "value": "1", "origin": "pipeline"}]}`))
	if err != nil || c.VariablesError == "" || c.WithoutPipeline().VariablesError != "" {
		t.Errorf("%q, lint %q, %v", c.VariablesError, c.WithoutPipeline().VariablesError, err)
	}
	if v, _ := c.Variable("C").Get(); v != "1" { // GitLab strips the key
		t.Errorf("C is %q", v)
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

// The pipeline has no name and no date while its rules are evaluated, whatever
// a predefined entry gives; an entry of another origin is read as any variable
// (testdata/compat/variables/pipeline-name-*).
func TestPipelineNameIsNull(t *testing.T) {
	for _, name := range []string{"CI_PIPELINE_NAME", "CI_PIPELINE_CREATED_AT"} {
		for entry, want := range map[string]Fact[string]{
			"": None[string](),
			`, "variables": [{"key": "` + name + `", "value": "x"}]`:                      None[string](),
			`, "variables": [{"key": "` + name + `", "value": null}]`:                     None[string](),
			`, "variables": [{"key": "` + name + `", "value": "x", "origin": "project"}]`: Value("x"),
		} {
			c, err := Parse([]byte(head + `"pipeline": {"source": "push", "branch": "main"}` + entry + `}`))
			if err != nil {
				t.Errorf("%s%s: %v", name, entry, err)
				continue
			}
			held := slices.ContainsFunc(c.IncludeVariables(), func(v Variable) bool { return v.Name == name })
			if got := c.Variable(name); got != want || held != (want != None[string]()) {
				t.Errorf("%s%s: %+v, want %+v; IncludeVariables holds it: %v", name, entry, got, want, held)
			}
		}
	}
}
