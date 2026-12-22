package vars_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

func yamlNode(t *testing.T, src string) *tree.Node {
	t.Helper()
	doc, diags := yamlx.LoadDocument([]byte("r: "+src), yamlx.Options{})
	if doc == nil {
		t.Fatalf("%s: %v", src, diags)
	}
	n, _ := doc.Get("r")
	return n
}

// TestFromYAML: both forms a composed configuration holds variables in.
func TestFromYAML(t *testing.T) {
	for src, want := range map[string]string{
		`{A: x, B: {value: $A, raw: true}, C: {value: null}, D: {}, E: ''}`: `[A="x" B="$A" raw C="" D="" E=""]`,
		`[{key: A, value: x}, {key: B, value: $A, raw: true}]`:              `[A="x" B="$A" raw]`,
		`null`: `[]`,
	} {
		got := []string{}
		for _, v := range vars.FromYAML(yamlNode(t, src), "job variables") {
			s := fmt.Sprintf("%s=%q", v.Key, v.Value)
			if v.Raw {
				s += " raw"
			}
			if v.Source != "job variables" || v.Origin.Check() != nil || v.Need != "" {
				t.Errorf("%s: %+v", src, v)
			}
			got = append(got, s)
		}
		if fmt.Sprint(got) != want {
			t.Errorf("%s: %v, want %s", src, got, want)
		}
	}
	if v := vars.FromYAML(yamlNode(t, `{A: !!binary /w==}`), ""); len(v) != 1 || v[0].Need == "" {
		t.Errorf("a non-ASCII !!binary value: %+v", v)
	}
	if vars.FromYAML(nil, "") != nil {
		t.Error("no variables: not nil")
	}
}

// TestBuildAttributes: what the variables of a job follow from.
func TestBuildAttributes(t *testing.T) {
	build := yamlNode(t, `{name: a 2/3, stage: deploy, when: manual, environment: review/$X, root_variables_inheritance: [A, B],
  options: {instance: 2, parallel: {total: 3}, environment: {name: review/$X, action: stop, deployment_tier: testing, url: "https://x"}}}`)
	want := vars.Job{Name: "a 2/3", Stage: "deploy", When: "manual", Instance: 2, Parallel: 3,
		Environment: &vars.Environment{Name: "review/$X", Action: "stop", Tier: "testing", URL: "https://x"}}
	if got := vars.JobOf(build); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %+v", got, got.Environment)
	}
	if got := vars.JobOf(yamlNode(t, `{name: a, environment: " "}`)); got.Environment != nil {
		t.Errorf("a blank environment: %+v", got.Environment)
	}
	for src, want := range map[string]vars.Inheritance{
		`{root_variables_inheritance: [A, B]}`: {Only: []string{"A", "B"}},
		`{root_variables_inheritance: false}`:  {},
		`{root_variables_inheritance: true}`:   {All: true},
		`{}`:                                   {All: true},
	} {
		if got := vars.InheritanceOf(yamlNode(t, src)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v", src, got)
		}
	}
}

func TestReferences(t *testing.T) {
	v := vars.Variable{Value: "$A ${B}/$$C %D% $A"}
	if got := v.References(); !slices.Contains(got, "A") || !slices.Contains(got, "B") {
		t.Errorf("%q", got)
	}
	v.Raw = true
	if got := v.References(); len(got) != 0 {
		t.Errorf("raw: %q", got)
	}
}
