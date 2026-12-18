package keyword_test

import (
	"reflect"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// TestJobVariablesAgainstGitLab runs Entry::Variables on the `variables:` of
// every job of the variables-* cases, with the metadata Processable declares.
func TestJobVariablesAgainstGitLab(t *testing.T) {
	for _, name := range fixtureNames(t, "variables-*") {
		t.Run(name, func(t *testing.T) {
			f := loadFixture(t, name)
			for k, job := range f.merged.Map().All() {
				jobName := tree.KeyString(k)
				if rootKeywords[jobName] || job.Kind() != tree.KindMap {
					continue
				}
				if _, ok := job.Get("variables"); !ok {
					continue
				}
				v, _ := job.Get("variables")
				res := entry.Run(keyword.Variables, v, entry.Options{
					Profile: f.profile, Ancestors: []string{"jobs", jobName}, Key: "variables",
					Path:     prov.KeyPath(jobName, "variables"),
					Metadata: map[string]any{"allowed_value_data": []string{"value", "expand"}},
				})
				want := f.errorsAt("jobs:" + jobName + ":variables")
				if len(want) == 0 && len(f.exp.Errors) == 1 && f.exp.Errors[0] == "variable definition must be either a string or a hash" {
					want = f.exp.Errors
				}
				if got := res.Messages(); !equalStrings(got, want) {
					t.Errorf("%s: errors %q, GitLab %q", jobName, got, want)
				}
				if !res.Complete() {
					t.Errorf("%s: tools %v", jobName, res.Tools)
				}
				checkComposed(t, res.Value())
			}
		})
	}
}

// rootScenarios are configurations of the entry-root spec and edge cases of
// the classes, with GitLab's errors for each, recorded by running the oracle
// (tools/oracle/oracle run) at the pin on the same YAML.
var rootScenarios = []struct {
	yaml   string
	errors []string
}{
	{"stagess: [build]\na: {script: x}", []string{"jobs stagess config should implement the script:, run:, or trigger: keyword"}},
	{"default: {script: x}", nil},
	{"a: {script: x}\nworkflow: {script: x}", nil},
	{".tpl: {script: x}", []string{"jobs config should contain at least one visible job"}},
	{".tpl: {}\na: {script: x}", []string{"jobs:.tpl config can't be blank"}},
	{".tpl: anything\na: {script: x}", nil},
	{".tpl: null\na: {script: x}", []string{"jobs:.tpl config can't be blank"}},
	{".tpl: false\na: {script: x}", []string{"jobs:.tpl config can't be blank"}},
	{"variables: {V: 1.10, W: true, 1: y, Z: 0x1F}\na: {script: x}", nil},
	{"variables: {A: [1]}\na: {script: x}", []string{"variable definition must be either a string or a hash"}},
	{"variables: {A: {value: x, options: [y]}}\na: {script: x}", []string{"variables:a config value must be present in options"}},
	{"variables: {A: {value: x, foo: 1, 1: 2}}\na: {script: x}", []string{"variables:a config uses invalid data keys: foo, 1"}},
	{"variables: {A: {value: 1.10, options: [\"1.1\"]}}\na: {script: x}", []string{"variables:a config value must be present in options"}},
	{"variables: {A: {options: [x]}}\na: {script: x}", []string{"variables:a config value must be present in options"}},
	{"variables: {A: {value: x, description: [1], expand: 1, options: x}}\na: {script: x}", []string{
		"variables:a config description must be an alphanumeric string", "variables:a config expand should be a boolean value",
		"variables:a config options should be an array of strings"}},
	{"variables: {A: {value: 1, options: [1.0]}}\na: {script: x}", []string{"variables:a config options should be an array of strings"}},
	{"variables: {A: {value: [x], options: {x: 1}}}\na: {script: x}", []string{
		"variables:a config value must be a scalar", "variables:a config options should be an array of strings",
		"variables:a config value must be present in options"}},
	{"variables: [a]\na: {script: x}", []string{"variables config should be a hash"}},
	{"workflow: {name: 1}\na: {script: x}", []string{"workflow name should be a string"}},
	{"workflow: {auto_cancel: {on_new_commit: 1, on_job_failure: [all]}}\na: {script: x}", []string{
		"workflow:auto_cancel on new commit should be a string",
		"workflow:auto_cancel on new commit must be one of: conservative, interruptible, none",
		"workflow:auto_cancel on job failure should be a string"}},
	{"workflow: {name: x, foo: 1, auto_cancel: {bad: 1}}\na: {script: x}", []string{"workflow config contains unknown keys: foo"}},
	{"workflow: []\na: {script: x}", []string{"workflow config should be a hash", "workflow config should be a hash"}},
}

func loadYAML(t *testing.T, src string) *tree.Node {
	t.Helper()
	doc, diags := yamlx.LoadDocument([]byte(src), yamlx.Options{})
	if doc == nil {
		t.Fatalf("yaml %q: %v", src, diags)
	}
	return doc
}

// TestRootScenarios runs Entry::Root on rootScenarios.
func TestRootScenarios(t *testing.T) {
	for _, c := range rootScenarios {
		res := entry.Run(keyword.Root, loadYAML(t, c.yaml), entry.Options{})
		if got, want := res.Messages(), c.errors; !equalStrings(got, want) {
			t.Errorf("%q: errors %q, GitLab %q", c.yaml, got, want)
		}
		checkComposed(t, res.Value())
	}
}

// TestJobClassification checks which class each top-level key gets.
func TestRootJobClassification(t *testing.T) {
	res := entry.Run(keyword.Root, loadYAML(t, "default: {script: x}\nworkflow: {trigger: p}\nimage: {script: x}\n"+
		"a: {script: x, trigger: p}\nb: {needs: [a]}\nc: {run: null}\n.h: 1"), entry.Options{})
	jobs := res.Root.Child("jobs")
	want := map[string]string{"default": "Job", "workflow": "Bridge", "a": "Job", "b": "Bridge", "c": "Job", ".h": "Hidden"}
	got := map[string]string{}
	for _, c := range jobs.Children() {
		got[c.KeyName()] = c.Def().Name
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("jobs %v, want %v", got, want)
	}
	if res.Root.Child("default").Specified() || res.Root.Child("workflow").Specified() || !res.Root.Child("image").Specified() {
		t.Error("default and workflow must be jobs, image a global")
	}
}

// TestVariablesValue checks Variables#value: String keys, values to_s with a
// normalize derivation, a String kept as the merged node, null as "".
func TestVariablesValue(t *testing.T) {
	doc := loadYAML(t, "variables: {V: 1.10, W: true, 1: y, Z: 0x1F, N: null, C: {value: 2}, E: {expand: false}}")
	v, _ := doc.Get("variables")
	res := entry.Run(keyword.Variables, v, entry.Options{Key: "variables", Path: prov.KeyPath("variables"),
		Metadata: map[string]any{"allowed_value_data": []string{"value", "description", "expand", "options"}}})
	if len(res.Messages()) > 0 {
		t.Fatal(res.Messages())
	}
	val := res.Value()
	want := tree.ErasedMap{{Key: "V", Value: "1.1"}, {Key: "W", Value: "true"}, {Key: "1", Value: "y"}, {Key: "Z", Value: "31"},
		{Key: "N", Value: ""}, {Key: "C", Value: "2"}, {Key: "E", Value: ""}}
	if got := tree.Erase(val); !reflect.DeepEqual(got, want) {
		t.Errorf("value %#v, want %#v", got, want)
	}
	for k, x := range val.Map().All() {
		if k.Kind() != tree.KindStr {
			t.Errorf("key %v is not a String", k)
		}
		if s, _ := x.Str(); s == "y" {
			if y, _ := tree.Lookup(doc, prov.KeyPath("variables", "1")); x != y && y != nil {
				t.Error("a String value must be the merged node")
			}
		} else if x.Derivation().Op() != prov.OpNormalize {
			t.Errorf("%s: derivation %v, want normalize", tree.KeyString(k), x.Derivation())
		}
	}
	checkComposed(t, val)
}
