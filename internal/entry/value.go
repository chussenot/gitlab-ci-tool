package entry

import (
	"fmt"
	"sync"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Building composed values. A value is either a node of the merged tree or a
// new node whose derivation says how GitLab made it (design D4): Normalized
// for a value GitLab reshapes, Flatten for a flattened array, Inject for a
// value GitLab adds with no source.

var keys sync.Map // "s:name" / "t:name" → *tree.Node

// SymKey returns the Symbol node :name, for a key GitLab adds (an entry
// declared but absent from the config, :jobs). Nodes are shared.
func SymKey(name string) *tree.Node { return cachedKey("s:", name, tree.NewSym) }

// strKey returns the String node "name" (ComposableArray's item keys).
func strKey(name string) *tree.Node { return cachedKey("t:", name, tree.NewStr) }

func cachedKey(prefix, name string, mk func(string, tree.Meta) *tree.Node) *tree.Node {
	if v, ok := keys.Load(prefix + name); ok {
		return v.(*tree.Node)
	}
	n := mk(name, tree.Meta{Deriv: prov.Inject(prov.StageComposed, prov.InjectDetail{Reason: "entry key " + name})})
	v, _ := keys.LoadOrStore(prefix+name, n)
	return v.(*tree.Node)
}

// Inject builds a value GitLab adds with no source (a class default, an
// implicit value): every node of it has an inject derivation giving reason
// and upstream ("path/to/file.rb:line"). v is nil, a bool, an int, an int64,
// a string, a tree.Symbol, a []string, a []any or a tree.ErasedMap of those.
func Inject(v any, reason, upstream string) *tree.Node {
	return literal(v, tree.Meta{Deriv: prov.Inject(prov.StageComposed, prov.InjectDetail{Reason: reason, Upstream: upstream})})
}

func literal(v any, m tree.Meta) *tree.Node {
	switch x := v.(type) {
	case nil:
		return tree.NewNull(m)
	case bool:
		return tree.NewBool(x, m)
	case int:
		return tree.NewInt(int64(x), m)
	case int64:
		return tree.NewInt(x, m)
	case string:
		return tree.NewStr(x, m)
	case tree.Symbol:
		return tree.NewSym(string(x), m)
	case []string:
		items := make([]*tree.Node, len(x))
		for i, s := range x {
			items[i] = tree.NewStr(s, m)
		}
		return tree.NewSeq(items, m)
	case []any:
		items := make([]*tree.Node, len(x))
		for i, it := range x {
			items[i] = literal(it, m)
		}
		return tree.NewSeq(items, m)
	case tree.ErasedMap:
		b := tree.NewMapBuilder(len(x))
		for _, e := range x {
			b.Set(literal(e.Key, m), literal(e.Value, m))
		}
		return b.Node(m)
	}
	panic(fmt.Sprintf("entry: Inject of %T", v))
}

// Normalized returns the Meta of a value n's class builds from the values
// from (a normalize derivation naming "Entry::<Name>", positioned at the
// first source). With no source value it is an inject.
func (n *Node) Normalized(from ...*tree.Node) tree.Meta {
	var ins []*prov.Derivation
	var span prov.Span
	for _, f := range from {
		if f == nil {
			continue
		}
		if len(ins) == 0 {
			span = f.Span()
		}
		ins = append(ins, f.Derivation())
	}
	if len(ins) == 0 {
		return tree.Meta{Deriv: n.injected("value")}
	}
	sp := prov.Spec{Op: prov.OpNormalize, Stage: prov.StageComposed, Inputs: ins, Detail: prov.NormalizeDetail{Entry: "Entry::" + n.def.Name}}
	if span.IsValid() {
		sp.Pos = &span
	}
	return tree.Meta{Span: span, Deriv: prov.New(sp)}
}

// Flatten is Ruby's Array#flatten: v itself when it has no nested array,
// otherwise a new sequence of its non-array items, in order, with a flatten
// derivation. Items are the tree's nodes.
func Flatten(v *tree.Node) *tree.Node {
	if !isKind(v, tree.KindSeq) {
		return v
	}
	var items []*tree.Node
	depth := 0
	var rec func(s *tree.Node, d int)
	rec = func(s *tree.Node, d int) {
		depth = max(depth, d)
		for _, it := range s.Items() {
			if isKind(it, tree.KindSeq) {
				rec(it, d+1)
				continue
			}
			items = append(items, it)
		}
	}
	rec(v, 0)
	if depth == 0 {
		return v
	}
	sp := prov.Spec{Op: prov.OpFlatten, Stage: prov.StageComposed, Inputs: []*prov.Derivation{v.Derivation()}, Detail: prov.FlattenDetail{Depth: depth}}
	if s := v.Span(); s.IsValid() {
		sp.Pos = &s
	}
	return tree.NewSeq(items, tree.Meta{Span: v.Span(), Deriv: prov.New(sp)})
}
