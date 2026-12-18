package keyword_test

import (
	"reflect"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// TestReceivedVariables checks the spec scenario "Listed variable only" and
// an override, against Helpers.inherit_yaml_variables read at the pin.
func TestReceivedVariables(t *testing.T) {
	res := entry.Run(keyword.Root, loadYAML(t, "variables: {A: a, B: b}\n"+
		"a: {script: x, variables: {C: c}, inherit: {variables: [B]}}\n"+
		"b: {script: x, variables: {A: {value: z, expand: false}}}\n"+
		"c: {script: x, inherit: {variables: false}}"), entry.Options{})
	if len(res.Errors) > 0 {
		t.Fatal(res.Messages())
	}
	jobs := res.Root.Child("jobs")
	sym := func(s string) tree.Symbol { return tree.Symbol(s) }
	v := func(k, val string) tree.ErasedMap {
		return tree.ErasedMap{{Key: sym("key"), Value: k}, {Key: sym("value"), Value: val}}
	}
	for _, c := range []struct {
		job  string
		want []any
		op   []prov.Op
	}{
		{"a", []any{v("C", "c"), v("B", "b")}, []prov.Op{prov.OpNormalize, prov.OpInheritVariables}},
		{"b", []any{append(v("A", "z"), tree.ErasedEntry{Key: sym("raw"), Value: true}), v("B", "b")},
			[]prov.Op{prov.OpInheritVariables, prov.OpInheritVariables}},
		{"c", []any{}, nil},
	} {
		got := keyword.ReceivedVariables(res.Root, jobs.Child(c.job))
		if e := tree.Erase(got); !reflect.DeepEqual(e, c.want) {
			t.Errorf("%s: %#v, want %#v", c.job, e, c.want)
			continue
		}
		checkComposed(t, got)
		for i, it := range got.Items() {
			if op := it.Derivation().Op(); op != c.op[i] {
				t.Errorf("%s[%d]: op %v, want %v", c.job, i, op, c.op[i])
			}
		}
	}
	b := keyword.ReceivedVariables(res.Root, jobs.Child("b")).Item(0).Derivation()
	if len(b.Shadowed()) != 1 {
		t.Errorf("b's A must shadow the global A: %v", b)
	}
}
