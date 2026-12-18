// Port of ActiveSupport 8.0.5.2 lib/active_support/core_ext/object/deep_dup.rb (Hash#deep_dup), not GitLab code.

package tree

// DeepDup returns n as ActiveSupport's deep_dup leaves it. The copy itself is
// invisible in an immutable tree, but Hash#deep_dup changes key order: it
// keeps every String and Symbol key in place and deletes and re-inserts every
// other key (Integer, Float, true, false, nil, an Array, a Hash, a !reference
// object), so those move to the end of their Hash, in their original order,
// each key itself deep_dup'ed. GitLab's Extendable, Tags::Resolver and Stages
// each start with deep_dup, so after the extends stage a Hash lists its String
// and Symbol keys first.
//
// A binary String (KindBytes) is a Ruby String and stays in place. The payload
// of a Ref is not entered (Object#deep_dup is a shallow dup). Unchanged
// subtrees are returned as they are; a rebuilt node keeps its span, tag,
// style and derivation, and an alias whose target changed becomes the changed
// target with the alias's derivation. The function is idempotent.
func DeepDup(n *Node) *Node {
	if n == nil {
		return nil
	}
	return deepDup(n, map[*Node]*Node{})
}

func deepDup(n *Node, memo map[*Node]*Node) *Node {
	if out, ok := memo[n]; ok {
		return out
	}
	out := n
	switch {
	case n.target != nil:
		if t := deepDup(n.target, memo); t != n.target {
			out = t.WithDerivation(n.deriv)
		}
	case n.kind == KindSeq:
		var items []*Node
		for i, it := range n.items {
			d := deepDup(it, memo)
			if d != it && items == nil {
				items = append(make([]*Node, 0, len(n.items)), n.items[:i]...)
			}
			if items != nil {
				items = append(items, d)
			}
		}
		if items != nil {
			out = n.WithItems(items)
		}
	case n.kind == KindMap:
		out = deepDupMap(n, memo)
	}
	memo[n] = out
	return out
}

// stringKey reports whether Ruby's `::String === key || ::Symbol === key`
// holds for k.
func stringKey(k *Node) bool {
	switch k.val().kind {
	case KindStr, KindSym, KindBytes, KindTmpl:
		return true
	}
	return false
}

func deepDupMap(n *Node, memo map[*Node]*Node) *Node {
	entries := n.val().m.Entries()
	changed := false
	kept := make([]Entry, 0, len(entries))
	var moved []Entry
	for _, e := range entries {
		v := deepDup(e.Value, memo)
		if stringKey(e.Key) {
			changed = changed || v != e.Value
			kept = append(kept, Entry{Key: e.Key, Value: v})
			continue
		}
		moved = append(moved, Entry{Key: deepDup(e.Key, memo), Value: v})
	}
	if len(moved) > 0 {
		// Moving keys changes nothing when they already are the last ones.
		tail := entries[len(entries)-len(moved):]
		for i, e := range moved {
			changed = changed || !stringKeyless(tail[i]) || e.Key != tail[i].Key || e.Value != tail[i].Value
		}
	}
	if !changed {
		return n
	}
	b := NewMapBuilder(len(entries))
	for _, e := range append(kept, moved...) {
		b.Set(e.Key, e.Value)
	}
	return n.WithMap(b.Freeze())
}

// stringKeyless reports whether e's key is one deep_dup moves.
func stringKeyless(e Entry) bool { return !stringKey(e.Key) }
