package edgestages

import (
	"slices"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func parsed(line int32) tree.Meta {
	p := prov.Pos{Doc: 1, Line: line, Col: 1, Offset: line * 10}
	sp := prov.SpanOf(p, prov.Pos{Doc: 1, Line: line, Col: 2, Offset: line*10 + 1})
	return tree.Meta{Span: sp, Deriv: prov.Parse(sp, prov.ParseDetail{})}
}

func strs(line int32, ss ...string) *tree.Node {
	items := make([]*tree.Node, len(ss))
	for i, s := range ss {
		items[i] = tree.NewStr(s, parsed(line))
	}
	return tree.NewSeq(items, parsed(line))
}

func rootWith(stages *tree.Node) *tree.Node {
	b := tree.NewMapBuilder(2)
	b.Set(tree.NewSym("job", parsed(1)), tree.NewStr("x", parsed(1)))
	if stages != nil {
		b.Set(tree.NewSym("stages", parsed(2)), stages)
	}
	b.Set(tree.NewSym("last", parsed(3)), tree.NewStr("y", parsed(3)))
	return b.Node(parsed(1))
}

func stagesOf(t *testing.T, root *tree.Node) []string {
	t.Helper()
	n, ok := root.Map().Get("stages")
	if !ok || n.Kind() != tree.KindSeq {
		t.Fatalf("no stages sequence in %v", root)
	}
	var out []string
	for _, it := range n.Items() {
		s, _ := it.Str()
		out = append(out, s)
	}
	return out
}

func TestInject(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []string
		want []string
	}{
		{"plain", []string{"build", "test"}, []string{".pre", "build", "test", ".post"}},
		{"user edges dropped", []string{".post", "build", ".pre"}, []string{".pre", "build", ".post"}},
		{"duplicates of edges", []string{".pre", ".pre", "a", ".post", ".post"}, []string{".pre", "a", ".post"}},
		{"only edges", []string{".pre"}, []string{".pre", ".post"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := Inject(rootWith(strs(2, tc.in...)))
			if got := stagesOf(t, out); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUnchanged(t *testing.T) {
	sym := tree.NewSeq([]*tree.Node{tree.NewSym(".pre", parsed(2))}, parsed(2))
	for name, root := range map[string]*tree.Node{
		"absent":    rootWith(nil),
		"scalar":    rootWith(tree.NewStr("build", parsed(2))),
		"empty":     rootWith(tree.NewSeq(nil, parsed(2))),
		"null":      rootWith(tree.NewNull(parsed(2))),
		"not a map": tree.NewSeq(nil, parsed(1)),
	} {
		if got := Inject(root); got != root {
			t.Errorf("%s: root was replaced", name)
		}
	}
	if Inject(nil) != nil {
		t.Error("nil root")
	}
	// A Symbol is not eql? to a String: it is neither removed nor equal to the edge.
	out := Inject(rootWith(sym))
	if n, _ := out.Map().Get("stages"); n.Len() != 3 {
		t.Errorf("symbol item must stay, got %v", n)
	}
	// A String key is not looked up: GitLab looks up :stages.
	b := tree.NewMapBuilder(1)
	b.Set(tree.NewStr("stages", parsed(1)), strs(1, "a"))
	r := b.Node(parsed(1))
	if Inject(r) != r {
		t.Error("string key must not be matched")
	}
}

func TestProvenance(t *testing.T) {
	in := rootWith(strs(2, ".pre", "build"))
	out := Inject(in)
	n, _ := out.Map().Get("stages")
	if err := n.Derivation().Check(); err != nil {
		t.Fatal(err)
	}
	if got := n.Span(); got != strsSpan(in) {
		t.Errorf("seq span changed: %v", got)
	}
	for i, it := range n.Items() {
		if err := it.Derivation().Check(); err != nil {
			t.Fatal(err)
		}
		edge := i == 0 || i == n.Len()-1
		d := it.Derivation()
		if edge {
			if d.Op() != prov.OpInject || d.Stage() != prov.StageMerged {
				t.Errorf("item %d: %v", i, d)
			}
			if _, has := d.Pos(); has || it.Span() != (prov.Span{}) {
				t.Errorf("item %d has a source position", i)
			}
		} else if d.Op() != prov.OpParse {
			t.Errorf("user item %d lost its derivation: %v", i, d.Op())
		}
	}
	// Key order and the other entries are untouched; the input is unchanged.
	var keys []string
	for k := range out.Map().Keys() {
		s, _ := k.Sym()
		keys = append(keys, s)
	}
	if !slices.Equal(keys, []string{"job", "stages", "last"}) {
		t.Errorf("keys %v", keys)
	}
	if got := stagesOf(t, in); !slices.Equal(got, []string{".pre", "build"}) {
		t.Errorf("input mutated: %v", got)
	}
}

func strsSpan(root *tree.Node) prov.Span {
	n, _ := root.Map().Get("stages")
	return n.Span()
}
