package explain

import (
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/edgestages"
	"github.com/chussenot/gitlab-ci-tool/internal/extends"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/reference"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// doc builds the nodes a YAML parser would produce for a document, by hand:
// each node is given the span of a token located by line, column and text in
// the document's real bytes, so positions are sound (the bytes at each span
// are its lexeme).
type doc struct {
	t   testing.TB
	id  prov.DocID
	src []byte
}

func newDoc(t testing.TB, reg *source.Registry, kind source.Kind, name, text string) *doc {
	d := reg.Register(source.Document{Kind: kind, Location: name, Display: name, Bytes: []byte(text)})
	return &doc{t: t, id: d.ID, src: d.Bytes}
}

// span returns the span of text, which must start at line:col (code points).
func (d *doc) span(line, col int, text string) prov.Span {
	d.t.Helper()
	lines := strings.SplitAfter(string(d.src), "\n")
	if line < 1 || line > len(lines) {
		d.t.Fatalf("doc%d has no line %d", d.id, line)
	}
	off := 0
	for _, l := range lines[:line-1] {
		off += len(l)
	}
	r := []rune(lines[line-1])
	if col < 1 || col > len(r) {
		d.t.Fatalf("doc%d line %d has no column %d", d.id, line, col)
	}
	off += len(string(r[:col-1]))
	if !strings.HasPrefix(string(d.src[off:]), text) {
		d.t.Fatalf("doc%d:%d:%d does not hold %q", d.id, line, col, text)
	}
	return prov.SpanOf(prov.PosOf(d.id, d.src, off), prov.PosOf(d.id, d.src, off+len(text)))
}

func (d *doc) meta(line, col int, text, lexeme, tag string, style prov.Style) tree.Meta {
	sp := d.span(line, col, text)
	return tree.Meta{Span: sp, Style: style, Deriv: prov.Parse(sp, prov.ParseDetail{Lexeme: lexeme, Style: style, Tag: tag})}
}

// str is a plain scalar string.
func (d *doc) str(line, col int, text string) *tree.Node {
	return tree.NewStr(text, d.meta(line, col, text, text, "!!str", prov.StylePlain))
}

// key is a symbolised key.
func (d *doc) key(line, col int, text string) *tree.Node {
	return tree.NewSym(text, d.meta(line, col, text, text, "!!str", prov.StylePlain))
}

// mapping is a block mapping starting at its first key, from key/value pairs.
func (d *doc) mapping(line, col int, first string, kv ...*tree.Node) *tree.Node {
	d.t.Helper()
	b := tree.NewMapBuilder(len(kv) / 2)
	for i := 0; i+1 < len(kv); i += 2 {
		b.Set(kv[i], kv[i+1])
	}
	return b.Node(d.meta(line, col, first, "", "!!map", prov.StyleBlock))
}

// flow is a flow sequence written as text at line:col.
func (d *doc) flow(line, col int, text string, items ...*tree.Node) *tree.Node {
	return tree.NewSeq(items, d.meta(line, col, text, "", "!!seq", prov.StyleFlow))
}

// ref is `!reference [a, b]` with the tag at line:col.
func (d *doc) ref(line, col int, text string, items ...*tree.Node) *tree.Node {
	sp := d.span(line, col, "!reference")
	payloadAt := col + len("!reference ")
	payload := d.flow(line, payloadAt, text, items...)
	return tree.NewRef(payload, tree.Meta{Span: sp, Tag: "!reference", Style: prov.StyleFlow,
		Deriv: prov.Parse(sp, prov.ParseDetail{Style: prov.StyleFlow, Tag: "!reference", Explicit: true})})
}

// includeMerge deep-merges over into base as the include stage does, with
// the merged map's derivation an include-merge of both.
func includeMerge(base, over *tree.Node, edge int, docs []prov.DocID, edges []int) *tree.Node {
	return tree.DeepMerge(base, over, tree.MergeOptions{
		Stage: prov.StageIncluded, Cause: prov.OpIncludeMerge, Edge: edge,
		MapDerivation: func(b, o *tree.Node) *prov.Derivation {
			return prov.New(prov.Spec{
				Op: prov.OpIncludeMerge, Stage: prov.StageIncluded,
				Inputs: []*prov.Derivation{b.Derivation(), o.Derivation()},
				Detail: prov.IncludeMergeDetail{Docs: docs, Edges: edges},
			})
		},
	})
}

// stages runs stages 3 to 5 on an included tree.
func stages(t testing.TB, included *tree.Node) *tree.Node {
	t.Helper()
	ext, diags := extends.Resolve(included, gitlabversion.DefaultProfile())
	if len(diags) > 0 {
		t.Fatalf("extends: %v", diags)
	}
	ref, diags := reference.Resolve(ext, gitlabversion.Profile{})
	if len(diags) > 0 {
		t.Fatalf("reference: %v", diags)
	}
	out := edgestages.Inject(ref)
	checkTree(t, out)
	return out
}

func checkTree(t testing.TB, root *tree.Node) {
	t.Helper()
	tree.Walk(root, func(p prov.Path, n *tree.Node) bool {
		if err := n.Derivation().Check(); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		return true
	})
}

const (
	rootYML = `include: templates/language.yml
build:
  extends: .go-template
  image: golang:1.25
`
	languageYML = `include: templates/base.yml
.go-template:
  extends: .base-template
`
	baseYML = `.base-template:
  image: alpine
  tags: [docker]
  script: [make]
`
)

// threeFiles is the example of testing.md §2.1
// (testdata/compat/extends/include-chain-overrides-image.txtar), parsed by
// hand and run through the include merge, extends, reference and edge
// stages.
func threeFiles(t testing.TB) (*tree.Node, *Graph) {
	t.Helper()
	var reg source.Registry
	root := newDoc(t, &reg, source.KindRoot, ".gitlab-ci.yml", rootYML)
	lang := newDoc(t, &reg, source.KindLocal, "templates/language.yml", languageYML)
	base := newDoc(t, &reg, source.KindLocal, "templates/base.yml", baseYML)
	g := &Graph{Docs: reg.Docs(), Edges: []Edge{
		{Parent: root.id, Child: lang.id, Entry: root.span(1, 10, "templates/language.yml"), Index: 0},
		{Parent: lang.id, Child: base.id, Entry: lang.span(1, 10, "templates/base.yml"), Index: 0},
	}}

	// The documents after loading, include: removed.
	baseTree := base.mapping(1, 1, ".base-template",
		base.key(1, 1, ".base-template"), base.mapping(2, 3, "image",
			base.key(2, 3, "image"), base.str(2, 10, "alpine"),
			base.key(3, 3, "tags"), base.flow(3, 9, "[docker]", base.str(3, 10, "docker")),
			base.key(4, 3, "script"), base.flow(4, 11, "[make]", base.str(4, 12, "make"))))
	langTree := lang.mapping(1, 1, "include",
		lang.key(2, 1, ".go-template"), lang.mapping(3, 3, "extends",
			lang.key(3, 3, "extends"), lang.str(3, 12, ".base-template")))
	rootTree := root.mapping(1, 1, "include",
		root.key(2, 1, "build"), root.mapping(3, 3, "extends",
			root.key(3, 3, "extends"), root.str(3, 12, ".go-template"),
			root.key(4, 3, "image"), root.str(4, 10, "golang:1.25")))

	// External::Processor: each file's includes are merged first, then the
	// file itself on top.
	langHash := includeMerge(baseTree, langTree, 0, []prov.DocID{base.id, lang.id}, []int{1, 0})
	included := includeMerge(langHash, rootTree, -1, []prov.DocID{base.id, lang.id, root.id}, []int{1, 0, -1})
	return stages(t, included), g
}

const refYML = `.setup:
  script: [echo hi]
test:
  script: !reference [.setup, script]
  image: ruby
stages: [build]
`

// referenceFile is a one-document configuration with a !reference and a
// stages: list that the edge stage wraps.
func referenceFile(t testing.TB) (*tree.Node, *Graph) {
	t.Helper()
	var reg source.Registry
	d := newDoc(t, &reg, source.KindRoot, ".gitlab-ci.yml", refYML)
	g := &Graph{Docs: reg.Docs()}
	root := d.mapping(1, 1, ".setup",
		d.key(1, 1, ".setup"), d.mapping(2, 3, "script",
			d.key(2, 3, "script"), d.flow(2, 11, "[echo hi]", d.str(2, 12, "echo hi"))),
		d.key(3, 1, "test"), d.mapping(4, 3, "script",
			d.key(4, 3, "script"), d.ref(4, 11, "[.setup, script]", d.str(4, 23, ".setup"), d.str(4, 31, "script")),
			d.key(5, 3, "image"), d.str(5, 10, "ruby")),
		d.key(6, 1, "stages"), d.flow(6, 9, "[build]", d.str(6, 10, "build")))
	return stages(t, root), g
}

func newRegistry() *source.Registry { return &source.Registry{} }
