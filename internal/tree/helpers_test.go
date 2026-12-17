package tree

import (
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// at returns a Meta for a value parsed in doc at line:col.
func at(doc prov.DocID, line, col int32) Meta {
	off := line*100 + col
	sp := prov.SpanOf(prov.Pos{Doc: doc, Line: line, Col: col, Offset: off},
		prov.Pos{Doc: doc, Line: line, Col: col + 1, Offset: off + 1})
	return Meta{Span: sp, Style: prov.StylePlain, Deriv: prov.Parse(sp, prov.ParseDetail{Style: prov.StylePlain})}
}

// syn returns a Meta for a synthesised value.
func syn() Meta {
	return Meta{Deriv: prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "test"})}
}

func sym(s string) *Node       { return NewSym(s, syn()) }
func str(s string) *Node       { return NewStr(s, syn()) }
func num(i int64) *Node        { return NewInt(i, syn()) }
func seq(items ...*Node) *Node { return NewSeq(items, syn()) }

// mapOf builds a map from alternating keys and values.
func mapOf(kv ...*Node) *Node {
	b := NewMapBuilder(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		b.Set(kv[i], kv[i+1])
	}
	return b.Node(syn())
}

// checkAll asserts that every node reachable from n (values, keys, alias
// targets, reference payloads) has a valid derivation.
func checkAll(t *testing.T, n *Node) {
	t.Helper()
	var visit func(*Node)
	visit = func(x *Node) {
		if x.Derivation() == nil {
			t.Fatalf("node %v has a nil derivation", x)
		}
		if err := x.Derivation().Check(); err != nil {
			t.Fatalf("node %v: %v", x, err)
		}
		if x.target != nil {
			visit(x.target)
		}
		v := x.val()
		switch v.kind {
		case KindSeq:
			for _, it := range v.items {
				visit(it)
			}
		case KindMap:
			for _, e := range v.m.entries {
				visit(e.key)
				visit(e.value)
			}
		case KindRef:
			visit(v.ref)
		}
	}
	visit(n)
}
