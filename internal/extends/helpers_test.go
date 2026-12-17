package extends

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// builder makes parsed-looking nodes, each on its own line of document 0, so
// that every node has a distinct, valid span and a parse derivation.
type builder struct{ line int32 }

func (b *builder) meta() tree.Meta {
	b.line++
	off := b.line * 100
	sp := prov.SpanOf(prov.Pos{Line: b.line, Col: 1, Offset: off},
		prov.Pos{Line: b.line, Col: 2, Offset: off + 1})
	return tree.Meta{Span: sp, Style: prov.StylePlain, Deriv: prov.Parse(sp, prov.ParseDetail{Style: prov.StylePlain})}
}

// fromJSON builds a tree from JSON text, keeping object order: object keys
// become Symbols (GitLab symbolises keys after loading), integers Int,
// strings Str. An object {"!reference": [...]} becomes a Ref.
func (b *builder) fromJSON(t testing.TB, text string) *tree.Node {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	n, err := b.decode(dec)
	if err != nil {
		t.Fatalf("fromJSON: %v\n%s", err, text)
	}
	if _, err := dec.Token(); err != io.EOF {
		t.Fatalf("fromJSON: trailing data in %s", text)
	}
	return n
}

func (b *builder) decode(dec *json.Decoder) (*tree.Node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok := tok.(type) {
	case nil:
		return tree.NewNull(b.meta()), nil
	case bool:
		return tree.NewBool(tok, b.meta()), nil
	case string:
		return tree.NewStr(tok, b.meta()), nil
	case json.Number:
		if i, err := tok.Int64(); err == nil {
			return tree.NewInt(i, b.meta()), nil
		}
		f, err := tok.Float64()
		return tree.NewFloat(f, b.meta()), err
	case json.Delim:
		switch tok {
		case '[':
			var items []*tree.Node
			for dec.More() {
				it, err := b.decode(dec)
				if err != nil {
					return nil, err
				}
				items = append(items, it)
			}
			_, err := dec.Token()
			return tree.NewSeq(items, b.meta()), err
		case '{':
			mb := tree.NewMapBuilder(0)
			var ref *tree.Node
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k := kt.(string)
				v, err := b.decode(dec)
				if err != nil {
					return nil, err
				}
				if k == "!reference" {
					ref = v
					continue
				}
				mb.Set(tree.NewSym(k, b.meta()), v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			if ref != nil {
				m := b.meta()
				m.Tag = "!reference"
				return tree.NewRef(ref, m), nil
			}
			return mb.Node(b.meta()), nil
		}
	}
	return nil, fmt.Errorf("unexpected token %v", tok)
}

func run(t *testing.T, root *tree.Node) (*tree.Node, *diag.List) {
	t.Helper()
	out, ds := Resolve(root, gitlabversion.DefaultProfile())
	var l diag.List
	l.AddAll(ds...)
	checkAll(t, out)
	return out, &l
}

// checkAll asserts that every value and key under n has a valid derivation.
func checkAll(t *testing.T, n *tree.Node) {
	t.Helper()
	var visit func(*tree.Node)
	visit = func(x *tree.Node) {
		if err := x.Derivation().Check(); err != nil {
			t.Fatalf("%v: %v", x, err)
		}
		switch x.Kind() {
		case tree.KindSeq:
			for _, it := range x.Items() {
				visit(it)
			}
		case tree.KindMap:
			for k, v := range x.Map().All() {
				visit(k)
				visit(v)
			}
		case tree.KindRef:
			p, _ := x.RefPayload()
			visit(p)
		}
	}
	visit(n)
}

func gitlabErrors(l *diag.List) []string {
	out := []string{}
	for _, d := range l.GitLabView() {
		out = append(out, d.GitLab)
	}
	return out
}

func equalValue(t *testing.T, got, want *tree.Node) {
	t.Helper()
	if g, w := tree.Erase(got), tree.Erase(want); !reflect.DeepEqual(g, w) {
		t.Fatalf("value:\n got %v\nwant %v", got, want)
	}
}

// get returns the node at path, keys and indexes separated by "/"
// ("job/script/0"), so that hidden names need no quoting.
func get(t *testing.T, root *tree.Node, path string) *tree.Node {
	t.Helper()
	var p prov.Path
	for _, seg := range strings.Split(path, "/") {
		if i, err := strconv.Atoi(seg); err == nil {
			p = p.Index(i)
		} else {
			p = p.Key(seg)
		}
	}
	n, ok := tree.Lookup(root, p)
	if !ok {
		t.Fatalf("%s: not found in %v", path, root)
	}
	return n
}

func chainOf(t *testing.T, n *tree.Node) []prov.ExtendsLink {
	t.Helper()
	d := n.Derivation()
	if d.Op() != prov.OpExtends {
		t.Fatalf("%v: derivation %v, want extends", n, d)
	}
	return d.Detail().(prov.ExtendsDetail).Chain
}

func names(chain []prov.ExtendsLink) []string {
	out := make([]string, len(chain))
	for i, l := range chain {
		out[i] = l.Name
	}
	return out
}
