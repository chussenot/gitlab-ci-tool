package yamlx

// The Hash being revived: Hash#[]= (duplicate keys keep the first position
// and take the last value) and Hash#merge! for "<<" keys, with provenance.

import (
	"fmt"
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// lpath is a lazily built path: a parent link and the step from it. nil is
// the root. Paths are only materialised for diagnostics.
type lpath struct {
	parent *lpath
	k      *tree.Node // map key, or nil for an index
	i      int
}

func (p *lpath) key(k *tree.Node) *lpath { return &lpath{parent: p, k: k} }
func (p *lpath) index(i int) *lpath      { return &lpath{parent: p, i: i} }

// path materialises p.
func (p *lpath) path() prov.Path {
	var segs []prov.Segment
	for q := p; q != nil; q = q.parent {
		if q.k != nil {
			segs = append(segs, prov.KeySegment(tree.KeyString(q.k)))
		} else {
			segs = append(segs, prov.IndexSegment(q.i))
		}
	}
	slices.Reverse(segs)
	return prov.NewPath(segs...)
}

// mapState is a Hash under construction.
type mapState struct {
	c    *constructor
	b    *tree.MapBuilder
	path *lpath
	// keys records, for each key assigned with []= (not by a merge), where
	// it was written and the values it was given.
	keys map[tree.KeyID]*keyInfo
}

type keyInfo struct {
	spans   []prov.Span        // each explicit occurrence of the key
	values  []*prov.Derivation // the value of each occurrence, as written
	current *prov.Derivation   // the derivation of the value stored by the last []=
}

func newMapState(c *constructor, path *lpath) *mapState {
	return &mapState{c: c, b: tree.NewMapBuilder(0), path: path, keys: map[tree.KeyID]*keyInfo{}}
}

// freeze returns the map so far; the state stays usable.
func (ms *mapState) freeze() *tree.Map {
	m := ms.b.Freeze()
	ms.b = m.Builder()
	return m
}

func (ms *mapState) doc() prov.DocID { return ms.c.l.doc }

// assign is hash[key] = val.
func (ms *mapState) assign(key, val *tree.Node, keySpan prov.Span) {
	id := tree.KeyOf(key)
	old, exists := ms.b.Lookup(key)
	info := ms.keys[id]
	if !exists || info == nil {
		stored := val
		if exists {
			// The key came from a merge key; an explicit key written after
			// the "<<" overrides it.
			stored = val.WithDerivation(prov.Override(prov.StageLoaded, spanPtr(val.Span()), val.Derivation(),
				[]*prov.Derivation{old.Derivation()},
				prov.OverrideDetail{Cause: prov.OpYAMLMerge, Winner: ms.doc(), Losers: []prov.DocID{ms.doc()}, Edge: -1}))
		}
		ms.b.Set(key, stored)
		ms.keys[id] = &keyInfo{spans: []prov.Span{keySpan}, values: []*prov.Derivation{val.Derivation()}, current: stored.Derivation()}
		return
	}
	// A duplicate key: Psych keeps the first key and position, the last value.
	shadowed := slices.Clone(info.values)
	if old.Derivation() != info.current {
		shadowed = append(shadowed, old.Derivation()) // a merge replaced it meanwhile
	}
	info.spans = append(info.spans, keySpan)
	ks := tree.KeyString(key)
	d := prov.New(prov.Spec{
		Op: prov.OpDuplicateKey, Pos: spanPtr(keySpan),
		Inputs: []*prov.Derivation{val.Derivation()}, Shadowed: shadowed,
		Detail: prov.DuplicateKeyDetail{Key: ks, Occurrences: slices.Clone(info.spans)},
	})
	stored := val.WithDerivation(d)
	ms.b.Set(key, stored)
	info.values = append(info.values, val.Derivation())
	info.current = d
	first := info.spans[0]
	ms.c.lints = append(ms.c.lints, diag.New(diag.LINTDuplicateKey, ms.path.key(key).path(), spanPtr(keySpan)).
		WithStage(prov.StageLoaded).
		WithMessage(fmt.Sprintf("duplicate key %s: GitLab keeps the last value at the first key's position", key.String())).
		WithRelated(diag.Related{Label: "first definition", Span: first, Path: ms.path.key(key).path()}).
		WithDeriv(d))
}

// merge applies `<<` with the maps srcs (one for an alias or a mapping, the
// items of a sequence otherwise), Psych's way: the sources are merged into
// an empty hash from the last to the first, so that the first wins, and the
// result is merged into the hash, overriding keys written above the "<<".
// Every merged value gets a prov.OpYAMLMerge derivation naming its source;
// overrides are recorded by tree.Merge.
func (ms *mapState) merge(keySpan prov.Span, srcs []*tree.Node, order []prov.Span) {
	opts := tree.MergeOptions{Stage: prov.StageLoaded, Cause: prov.OpYAMLMerge, Edge: -1,
		DocOf: func(*tree.Node) prov.DocID { return ms.doc() }}
	var h *tree.Node
	for i := len(srcs) - 1; i >= 0; i-- {
		w := wrapMerge(srcs[i], keySpan, order, i)
		if h == nil {
			h = w
		} else {
			h = tree.Merge(h, w, opts)
		}
	}
	if h == nil {
		return
	}
	cur := tree.NewMap(ms.b.Freeze(), tree.Meta{Span: h.Span(), Deriv: h.Derivation()})
	ms.b = tree.Merge(cur, h, opts).Map().Builder()
}

// wrapMerge returns the map src with each value given a prov.OpYAMLMerge
// derivation.
func wrapMerge(src *tree.Node, keySpan prov.Span, order []prov.Span, idx int) *tree.Node {
	m := src.Map()
	b := tree.NewMapBuilder(m.Len())
	detail := prov.YAMLMergeDetail{Key: keySpan, Order: order, Index: idx}
	for k, v := range m.All() {
		d := prov.New(prov.Spec{Op: prov.OpYAMLMerge, Pos: spanPtr(keySpan), Inputs: []*prov.Derivation{v.Derivation()}, Detail: detail})
		b.Set(k, v.WithDerivation(d))
	}
	return tree.NewMap(b.Freeze(), tree.Meta{Span: src.Span(), Tag: src.Tag(), Style: src.Style(), Deriv: src.Derivation()})
}

func spanPtr(s prov.Span) *prov.Span {
	if !s.IsValid() {
		return nil
	}
	return &s
}
