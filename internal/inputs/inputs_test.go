package inputs

import (
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// TestNewWithoutParams is the job path: Builder.new(specs) then
// validate_input_params!({}) checks every default and nothing else.
func TestNewWithoutParams(t *testing.T) {
	m := tree.Meta{Deriv: prov.Inject(prov.StageLoaded, prov.InjectDetail{Reason: "test"})}
	hash := func(kv ...*tree.Node) *tree.Node {
		b := tree.NewMapBuilder(len(kv) / 2)
		for i := 0; i < len(kv); i += 2 {
			b.Set(kv[i], kv[i+1])
		}
		return b.Node(m)
	}
	sym := func(s string) *tree.Node { return tree.NewSym(s, m) }
	number := func(dflt *tree.Node) *tree.Node {
		return hash(sym("type"), tree.NewStr("number", m), sym("default"), dflt)
	}
	in, err := New(hash(sym("ok"), number(tree.NewInt(1, m)), sym("bad"), number(tree.NewStr("x", m))), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	errs := in.Errors()
	if len(errs) != 1 || errs[0].Text.String() != "`bad` input: default value is not a number" {
		t.Fatalf("errors = %+v", errs)
	}
	// A decimal Oj may load as a BigDecimal is not decided.
	if _, err := New(hash(sym("n"), number(tree.NewFloat(0.12345678901234567, m))), nil, false); err == nil {
		t.Fatal("want *Unsure for a 17-digit decimal")
	}
	// Rules of a spec:include file, which no header checked: where GitLab
	// raises a NoMethodError or TypeError, nothing is decided.
	for name, rules := range map[string]*tree.Node{
		"not an array":         tree.NewStr("x", m),
		"not a hash":           tree.NewSeq([]*tree.Node{tree.NewStr("x", m)}, m),
		"if not a string":      tree.NewSeq([]*tree.Node{hash(sym("if"), tree.NewInt(1, m))}, m),
		"options not an array": tree.NewSeq([]*tree.Node{hash(sym("options"), tree.NewStr("abc", m), sym("default"), tree.NewStr("x", m))}, m),
		"options a hash":       tree.NewSeq([]*tree.Node{hash(sym("options"), hash(sym("a"), tree.NewInt(1, m)), sym("default"), tree.NewStr("x", m))}, m),
	} {
		if in, err := New(hash(sym("n"), hash(sym("rules"), rules)), nil, false); err == nil {
			t.Errorf("%s: want *Unsure, got errors %+v", name, in.Errors())
		}
	}
}
