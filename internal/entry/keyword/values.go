package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Small Ruby helpers the job-level classes share for building values.

// kv is one key of a Hash a class builds: a Symbol key and its value.
type kv struct {
	key string
	v   *tree.Node
}

// symMap builds {key: v, ...} with Symbol keys; compact drops nil values
// (Hash#compact; a null node counts as nil).
func symMap(m tree.Meta, compact bool, pairs ...kv) *tree.Node {
	b := tree.NewMapBuilder(len(pairs))
	for _, p := range pairs {
		if p.v == nil || (compact && p.v.Kind() == tree.KindNull) {
			if compact {
				continue
			}
			p.v = tree.NewNull(m)
		}
		b.Set(entry.SymKey(p.key), p.v)
	}
	return b.Node(m)
}

// drop, as a value given to merged, deletes the key (Hash#delete).
var drop = &tree.Node{}

// merged is config.merge(pairs) (keys present replaced in place, new ones
// appended; a nil value is Ruby nil, drop deletes the key), then Hash#compact
// when compact is set. The result is config itself when nothing changed.
func merged(n *entry.Node, config *tree.Node, compact bool, pairs ...kv) *tree.Node {
	b := config.Map().Builder()
	changed := false
	for _, p := range pairs {
		k := entry.SymKey(p.key)
		old, had := b.Lookup(k)
		switch {
		case p.v == drop:
			if had {
				b.Delete(k)
				changed = true
			}
		case p.v == nil:
			if !had || !isNil(old) {
				b.Set(k, tree.NewNull(n.Normalized(config)))
				changed = true
			}
		case !had || old != p.v:
			b.Set(k, p.v)
			changed = true
		}
	}
	if compact {
		for i := 0; i < b.Len(); i++ {
			if e := b.At(i); isNil(e.Value) {
				b.Delete(e.Key)
				changed = true
				i--
			}
		}
	}
	if !changed {
		return config
	}
	return b.Node(n.Normalized(config))
}

// childValue is the helper key_value for a child the tool computes: nil when
// the child is absent, invalid, or a keyword the tool does not implement
// (whose value it does not guess).
func childValue(n *entry.Node, key string) *tree.Node {
	c := n.Child(key)
	if c == nil || !c.Relevant() || !c.Valid() {
		return nil
	}
	return n.Inherited(key, c.Value())
}

// wrap is Array.wrap(v) (Array(v) for the non-Hash values it is called on):
// v itself when it is an Array.
func wrap(n *entry.Node, v *tree.Node) *tree.Node {
	if isNil(v) {
		return tree.NewSeq(nil, n.Normalized(v))
	}
	if v.Kind() == tree.KindSeq {
		return v
	}
	return tree.NewSeq([]*tree.Node{v}, n.Normalized(v))
}

func isNil(v *tree.Node) bool { return v == nil || v.Kind() == tree.KindNull }

func isKind(v *tree.Node, k tree.Kind) bool { return v != nil && v.Kind() == k }

// isStr is is_a?(String).
func isStr(v *tree.Node) bool {
	return isKind(v, tree.KindStr) || isKind(v, tree.KindBytes) || isKind(v, tree.KindTmpl)
}

// strEq is `v == s` for a Ruby String s.
func strEq(v *tree.Node, s string) bool {
	if !isStr(v) {
		return false
	}
	t, _ := v.Text()
	return t == s
}

// truthy is Ruby truthiness: not nil, not false.
func truthy(v *tree.Node) bool {
	if isNil(v) {
		return false
	}
	b, ok := v.Bool()
	return !ok || b
}

// toS is Ruby's to_s.
func toS(v *tree.Node) string {
	if isNil(v) {
		return ""
	}
	return tree.KeyString(v)
}

// strs reads metadata holding a list of names.
func strs(v any) []string {
	s, _ := v.([]string)
	return s
}

// get is v[:key] on a Hash, nil otherwise.
func get(v *tree.Node, key string) *tree.Node {
	if !isKind(v, tree.KindMap) {
		return nil
	}
	x, _ := v.Get(key)
	return x
}
