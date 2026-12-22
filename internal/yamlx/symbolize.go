// Upstream: lib/gitlab/config/loader/yaml.rb

package yamlx

// Hash#deep_symbolize_keys (ActiveSupport), as Yaml#load! applies it:
// deep_transform_keys { |key| key.to_sym rescue key }.

import (
	"fmt"
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// RuleSymbolize is the prov.CoerceDetail rule of a key that
// deep_symbolize_keys turned into a Symbol.
const RuleSymbolize = "symbolize-key"

// Symbolize returns n with deep_symbolize_keys applied: every String key
// (and binary String key) of every Hash, inside Hashes and Arrays, becomes
// a Symbol; other keys are kept; keys themselves and !reference payloads
// are not entered. When two keys of one Hash become the same Symbol, the
// result keeps the first key's position and the last value, as
// Hash#[]= does, and a LINT001 diagnostic is returned for each collision.
//
// Unchanged subtrees are shared with n, and an alias keeps pointing at a
// single (symbolised) target. n must not contain itself.
func Symbolize(n *tree.Node) (*tree.Node, []diag.Diagnostic) {
	s := &symbolizer{memo: map[*tree.Node]*tree.Node{}}
	return s.value(n, nil), s.lints
}

type symbolizer struct {
	memo  map[*tree.Node]*tree.Node
	lints []diag.Diagnostic
}

func (s *symbolizer) value(n *tree.Node, path *lpath) *tree.Node {
	if n.IsAlias() {
		t := n.Target()
		nt := s.value(t, path)
		if nt == t {
			return n
		}
		return tree.NewAlias(nt, n.Span(), "").WithDerivation(n.Derivation())
	}
	if r, ok := s.memo[n]; ok {
		return r
	}
	out := n
	switch n.Kind() {
	case tree.KindSeq:
		items := n.ItemSlice()
		changed := false
		for i, it := range items {
			if ni := s.value(it, path.index(i)); ni != it {
				items[i], changed = ni, true
			}
		}
		if changed {
			out = n.WithItems(items)
		}
	case tree.KindMap:
		out = s.hash(n, path)
	}
	s.memo[n] = out
	return out
}

func (s *symbolizer) hash(n *tree.Node, path *lpath) *tree.Node {
	m := n.Map()
	b := tree.NewMapBuilder(m.Len())
	changed := false
	type seen struct {
		spans  []prov.Span
		values []*prov.Derivation
	}
	var dups map[tree.KeyID]*seen
	for i := range m.Len() {
		e := m.At(i)
		k := symbolKey(e.Key)
		v := s.value(e.Value, path.key(k))
		if k != e.Key || v != e.Value {
			changed = true
		}
		old, exists := b.Lookup(k)
		if !exists {
			b.Set(k, v)
			continue
		}
		changed = true
		if dups == nil {
			dups = map[tree.KeyID]*seen{}
		}
		id := tree.KeyOf(k)
		d := dups[id]
		if d == nil {
			first := b.At(b.IndexOf(k)).Key
			d = &seen{spans: []prov.Span{first.Span()}, values: []*prov.Derivation{old.Derivation()}}
			dups[id] = d
		}
		d.spans = append(d.spans, k.Span())
		deriv := prov.New(prov.Spec{
			Op: prov.OpDuplicateKey, Pos: spanPtr(k.Span()),
			Inputs: []*prov.Derivation{v.Derivation()}, Shadowed: slices.Clone(d.values),
			Detail: prov.DuplicateKeyDetail{Key: tree.KeyString(k), Occurrences: slices.Clone(d.spans)},
		})
		d.values = append(d.values, v.Derivation())
		b.Set(k, v.WithDerivation(deriv))
		s.lints = append(s.lints, diag.New(diag.LINTDuplicateKey, path.key(k).path(), spanPtr(k.Span())).
			WithStage(prov.StageLoaded).
			WithMessage(fmt.Sprintf("keys %s and %s are the same once GitLab symbolises keys: GitLab keeps the last value at the first key's position",
				b.At(b.IndexOf(k)).Key.String(), e.Key.String())).
			WithRelated(diag.Related{Label: "first definition", Span: d.spans[0], Path: path.key(k).path()}).
			WithDeriv(deriv))
	}
	if !changed {
		return n
	}
	return n.WithMap(b.Freeze())
}

// symbolKey is `key.to_sym rescue key`: a Symbol for a String key, the key
// itself otherwise.
func symbolKey(k *tree.Node) *tree.Node {
	switch k.Kind() {
	case tree.KindStr, tree.KindBytes:
	default:
		return k
	}
	sp := k.Span()
	written, lexeme := uncoerced(k.Derivation(), tree.KeyString(k))
	d := prov.New(prov.Spec{
		Op: prov.OpCoerce, Pos: spanPtr(sp), Inputs: []*prov.Derivation{written},
		Detail: prov.CoerceDetail{Lexeme: lexeme, Rule: RuleSymbolize, Tag: "!ruby/symbol"},
	})
	return tree.ToSym(k, tree.Meta{Span: sp, Tag: k.Tag(), Style: k.Style(), Deriv: d})
}

// uncoerced returns the derivation of the key text as it was parsed, and its lexeme:
// a coerce step stands over a parse, so the key's two conversions (!!binary,
// then to_sym) are one step from the text to the Symbol.
func uncoerced(d *prov.Derivation, text string) (*prov.Derivation, string) {
	switch x := d.Detail().(type) {
	case prov.ParseDetail:
		return d, x.Lexeme
	case prov.CoerceDetail:
		return uncoerced(d.Inputs()[0], text)
	case prov.AliasDetail:
		in, lexeme := uncoerced(d.Inputs()[0], text)
		if in == d.Inputs()[0] {
			return d, lexeme
		}
		return prov.New(prov.Spec{Op: prov.OpAlias, Pos: posOf(d), Inputs: []*prov.Derivation{in}, Detail: x}), lexeme
	}
	return d, text
}

func posOf(d *prov.Derivation) *prov.Span {
	if sp, ok := d.Pos(); ok {
		return &sp
	}
	return nil
}
