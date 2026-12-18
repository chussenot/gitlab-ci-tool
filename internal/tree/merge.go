package tree

import "github.com/chussenot/gitlab-ci-tool/internal/prov"

// MergeOptions describes the merge-like operation a DeepMerge or Merge call
// implements, for the prov.OpOverride derivations it records.
type MergeOptions struct {
	// Stage is the stage performing the merge (prov.StageIncluded for
	// include merging, prov.StageExtended for extends, prov.StageLoaded for
	// YAML merge keys, …). It must be a stage that may emit prov.OpOverride;
	// StageNone means prov.OpOverride's home stage, StageIncluded.
	Stage prov.Stage
	// Cause is the operation that caused the overrides
	// (prov.OverrideDetail.Cause): prov.OpIncludeMerge, prov.OpExtends,
	// prov.OpYAMLMerge, …
	Cause prov.Op
	// Edge is prov.OverrideDetail.Edge: for an include merge, the index in
	// the include graph's edge list of the include that supplied the winning
	// side; -1 otherwise. Note that the zero value, 0, names the first edge.
	Edge int
	// DocOf returns the document a value came from, for
	// prov.OverrideDetail's Winner and Losers. When nil, the document of the
	// value's span is used; for a value without a span, the document of the
	// first origin of its derivation that has a position; failing that,
	// document 0.
	DocOf func(*Node) prov.DocID
	// MapDerivation returns the derivation of a map produced by merging the
	// maps base and over (both resolved through aliases). When nil, the
	// merged map takes over's derivation. Either way the merged map takes
	// over's span, tag and style.
	MapDerivation func(base, over *Node) *prov.Derivation
}

// DeepMerge returns base deep-merged with over, reproducing ActiveSupport's
// base.deep_merge(over), the merge GitLab uses for includes
// (External::Processor) and extends (Extendable::Entry):
//
//   - when base and over are both maps, the result is a map holding base's
//     entries in base's order, then over's new keys in over's order; a key
//     present in both keeps its first position, takes over's key node (so
//     its position is where the winning side wrote it) and takes the value DeepMerge(baseValue, overValue) — maps merge
//     recursively, anything else is replaced;
//   - otherwise over replaces base: arrays are never concatenated, and an
//     explicit nil in over wins.
//
// Every replacement yields a copy of the winning node with a new
// prov.OpOverride derivation: Inputs = [winner's derivation], Shadowed =
// [loser's derivation], Pos = the winner's span when it has one, Detail
// filled from opts. A loser that itself overrode something keeps its own
// override derivation, so shadowing chains nest. A replacement by the very
// same node records nothing. A replacement by a value written at the same
// places (the same value arriving by a second route) shadows nothing: the
// winner gets a join, a derivation of op opts.Cause with no position and no
// detail whose inputs are the winner's derivation then the loser's, so both
// routes stay visible; when the loser is a leaf (it took no route) the
// winner is kept as it is. Entries present on one side only are shared by
// pointer, unchanged. When base is nil, over is returned unchanged; when over
// is nil, base is.
func DeepMerge(base, over *Node, opts MergeOptions) *Node { return merge(base, over, &opts, true) }

// Merge returns base merged shallowly with over, reproducing Ruby's
// base.merge(over) (Hash#merge!, in place, is the same rule): like DeepMerge,
// but a key present in both takes over's value even when both values are
// maps. The YAML load stage uses it for "<<" merge keys (Psych's revive_hash
// applies them with Hash#merge!, so a merged map also overrides explicit keys
// written before the "<<"; the caller applies the maps of `<<: [*a, *b]` in
// reverse so that the first one wins). Overrides are recorded as in
// DeepMerge.
func Merge(base, over *Node, opts MergeOptions) *Node { return merge(base, over, &opts, false) }

func merge(base, over *Node, o *MergeOptions, deep bool) *Node {
	switch {
	case over == nil:
		return base
	case base == nil:
		return over
	}
	if base.Kind() != KindMap || over.Kind() != KindMap {
		return override(base, over, o)
	}
	bv, ov := base.val(), over.val()
	b := bv.m.Builder()
	for _, e := range ov.m.entries {
		i := find(b.entries, b.index, e.id)
		if i < 0 {
			b.appendEntry(e)
			continue
		}
		// The key node follows the winning side, so a merged key reports the
		// position of the key the value was written under, not the base's.
		if b.entries[i].key != e.key {
			b.mutable()
			b.entries[i].key = e.key
		}
		old := b.entries[i].value
		var v *Node
		if deep {
			v = merge(old, e.value, o, true)
		} else {
			v = override(old, e.value, o)
		}
		b.setValueAt(i, v)
	}
	d := ov.deriv
	if o.MapDerivation != nil {
		d = o.MapDerivation(bv, ov)
	}
	return NewMap(b.Freeze(), Meta{Span: ov.span, Tag: ov.tag, Style: ov.style, Deriv: d})
}

// override returns winner with an override derivation recording loser.
func override(loser, winner *Node, o *MergeOptions) *Node {
	if loser == winner {
		return winner
	}
	if ld, wd := loser.Derivation(), winner.Derivation(); sameOrigins(ld, wd) {
		if ld.IsLeaf() {
			return winner // the loser took no route: nothing to add
		}
		// One value arriving twice (ADR-0010 rule 2): keep both routes under
		// a join (the merging op, no site, no detail), shadow nothing.
		return winner.WithDerivation(prov.New(prov.Spec{Op: o.Cause, Stage: o.Stage, Inputs: []*prov.Derivation{wd, ld}}))
	}
	var pos *prov.Span
	if sp := winner.Span(); sp.IsValid() {
		pos = &sp
	}
	docOf := o.DocOf
	if docOf == nil {
		docOf = defaultDocOf
	}
	d := prov.Override(o.Stage, pos, winner.Derivation(), []*prov.Derivation{loser.Derivation()},
		prov.OverrideDetail{Cause: o.Cause, Winner: docOf(winner), Losers: []prov.DocID{docOf(loser)}, Edge: o.Edge})
	return winner.WithDerivation(d)
}

// sameOrigins reports whether a and b were written at the same places: one
// value that reached a key by two routes (a "<<" merge and extends of the
// same template) overrides nothing.
func sameOrigins(a, b *prov.Derivation) bool {
	oa, ob := a.Origins(), b.Origins()
	if len(oa) == 0 || len(oa) != len(ob) {
		return false
	}
	seen := map[prov.Span]bool{}
	for _, o := range oa {
		sp, ok := o.Pos()
		if !ok {
			return false
		}
		seen[sp] = true
	}
	for _, o := range ob {
		if sp, ok := o.Pos(); !ok || !seen[sp] {
			return false
		}
	}
	return true
}

func defaultDocOf(n *Node) prov.DocID {
	if sp := n.Span(); sp.IsValid() {
		return sp.Doc()
	}
	for _, d := range n.Derivation().Origins() {
		if sp, ok := d.Pos(); ok && sp.IsValid() {
			return sp.Doc()
		}
	}
	return 0
}
