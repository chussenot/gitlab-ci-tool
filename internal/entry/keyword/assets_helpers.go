package keyword

import (
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Ruby predicates and value builders shared by the asset keywords (image,
// services, cache, artifacts, environment). The names carry an "asset"
// prefix so they do not collide with helpers of the other keyword files.

func assetNil(n *tree.Node) bool { return n == nil || n.Kind() == tree.KindNull }

func assetIsMap(n *tree.Node) bool { return n != nil && n.Kind() == tree.KindMap }

func assetIsSeq(n *tree.Node) bool { return n != nil && n.Kind() == tree.KindSeq }

// assetIsString is is_a?(String).
func assetIsString(n *tree.Node) bool {
	if n == nil {
		return false
	}
	k := n.Kind()
	return k == tree.KindStr || k == tree.KindBytes || k == tree.KindTmpl
}

// assetTruthy is Ruby truthiness: not nil and not false.
func assetTruthy(n *tree.Node) bool {
	if assetNil(n) {
		return false
	}
	b, ok := n.Bool()
	return !ok || b
}

// assetBlank is ActiveSupport's blank?.
func assetBlank(n *tree.Node) bool {
	if assetNil(n) {
		return true
	}
	switch n.Kind() {
	case tree.KindBool:
		b, _ := n.Bool()
		return !b
	case tree.KindStr, tree.KindTmpl, tree.KindBytes:
		s, _ := n.Text()
		return strings.TrimFunc(s, unicode.IsSpace) == ""
	case tree.KindSym:
		s, _ := n.Sym()
		return s == ""
	case tree.KindSeq, tree.KindMap:
		return n.Len() == 0
	}
	return false
}

// assetGet is config[key] for a Hash config, nil otherwise.
func assetGet(cfg *tree.Node, key string) *tree.Node {
	if !assetIsMap(cfg) {
		return nil
	}
	v, _ := cfg.Get(key)
	return v
}

// assetKV is one key of a Hash value a class builds.
type assetKV struct {
	key  string
	val  *tree.Node
	node *tree.Node // the key node, when the pair comes from the config
}

// assetHash builds `{k: v, ...}.compact` for n's value: nil values are left
// out, keys are the config's own key nodes when it has them, and the result is
// the config itself when it holds exactly these entries.
func assetHash(n *entry.Node, pairs ...assetKV) *tree.Node {
	cfg := n.Config()
	b := tree.NewMapBuilder(len(pairs))
	for _, p := range pairs {
		if assetNil(p.val) {
			continue
		}
		k := p.node
		if k == nil {
			k = assetKey(cfg, p.key)
		}
		b.Set(k, p.val)
	}
	if assetIsMap(cfg) && cfg.Len() == b.Len() {
		same := true
		for i := 0; i < b.Len() && same; i++ {
			e, a := cfg.Map().At(i), b.At(i)
			same = e.Key == a.Key && e.Value == a.Value
		}
		if same {
			return cfg
		}
	}
	return b.Node(n.Normalized(cfg))
}

// assetKey is the key node for :name: the config's, else a new Symbol.
func assetKey(cfg *tree.Node, name string) *tree.Node {
	if assetIsMap(cfg) {
		if e, ok := cfg.Map().Entry(entry.SymKey(name)); ok {
			return e.Key
		}
	}
	return entry.SymKey(name)
}

// assetCompact is `config.compact` with some values replaced (nil drops the
// key): the config itself when nothing changes.
func assetCompact(n *entry.Node, replace map[string]*tree.Node) *tree.Node {
	cfg := n.Config()
	if !assetIsMap(cfg) {
		return cfg
	}
	var pairs []assetKV
	for k, v := range cfg.Map().All() {
		name := tree.KeyString(k)
		if r, ok := replace[name]; ok && k.Kind() == tree.KindSym {
			v = r
		}
		pairs = append(pairs, assetKV{name, v, k})
	}
	return assetHash(n, pairs...)
}

// assetArray is Kernel#Array on a non-nil value: an Array itself, anything
// else wrapped in a one-item Array.
func assetArray(n *entry.Node, v *tree.Node) *tree.Node {
	if assetIsSeq(v) {
		return v
	}
	return tree.NewSeq([]*tree.Node{v}, n.Normalized(v))
}
