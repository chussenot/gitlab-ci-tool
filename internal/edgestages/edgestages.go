// Upstream: lib/gitlab/ci/config/stages.rb

// Package edgestages is stage 5 of the engine: it wraps the configuration's
// stages: list in the .pre and .post edge stages, as GitLab's
// Gitlab::Ci::Config::Stages#inject_edge_stages! does just before the merged
// observation point (docs/explanation/architecture.md §3).
//
// It is layer L2 and imports only lower layers.
//
// # What GitLab does
//
// Config#build_config calls Config::Stages.new(config).inject_edge_stages!
// after includes, extends and !reference tags are resolved. The injector:
//
//   - reads config[:stages]; anything but an Array counts as "no stages";
//   - returns the configuration untouched when there are no stages, which
//     includes an empty array;
//   - otherwise stores [.pre] + (stages - [".pre", ".post"]) + [.post].
//
// The default list (build, test, deploy) is NOT supplied here. It comes from
// Entry::Stages.default, which belongs to typed composition (a later stage),
// so a configuration without stages: leaves this stage unchanged. GitLab v19.7
// has no legacy types: handling in this path.
//
// The array difference is Ruby's: it compares with eql?, so only String
// elements equal to ".pre" or ".post" are removed; a Symbol or a nested array
// stays.
package edgestages

import (
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const (
	// Pre is the first edge stage.
	Pre = ".pre"
	// Post is the last edge stage.
	Post = ".post"
)

const upstream = "lib/gitlab/ci/config/stages.rb:20-26"

// Inject returns root with its stages: sequence wrapped in .pre and .post.
// The key is looked up as a Symbol, as every GitLab lookup after the load
// stage is. root is returned unchanged (same pointer) when it is nil or not a
// map, when it has no stages key, when stages is not a sequence, and when the
// sequence is empty, and none of its hashes has a key tree.DeepDup moves
// (Stages#initialize deep_dups the configuration first, which moves keys
// that are neither Strings nor Symbols to the end of their hash).
//
// The new .pre and .post nodes carry an inject derivation (stage merged) and
// no source span, even when the user wrote one of them; the user's own
// .pre/.post items are dropped. The other items are shared unchanged. The
// stages sequence keeps its own span and derivation: only its items changed.
// The key keeps its node and its position.
func Inject(root *tree.Node) *tree.Node {
	if root == nil || root.Kind() != tree.KindMap {
		return root
	}
	// Stages#initialize: @config = config.to_h.deep_dup.
	root = tree.DeepDup(root)
	m := root.Map()
	entry, ok := lookup(m, "stages")
	if !ok {
		return root
	}
	stages := entry.Value
	if stages.Kind() != tree.KindSeq || stages.Len() == 0 {
		return root
	}
	items := make([]*tree.Node, 0, stages.Len()+2)
	items = append(items, edge(Pre))
	for _, it := range stages.Items() {
		if isEdge(it) {
			continue
		}
		items = append(items, it)
	}
	items = append(items, edge(Post))

	b := m.Builder()
	b.Set(entry.Key, stages.WithItems(items))
	return root.WithMap(b.Freeze())
}

func lookup(m *tree.Map, name string) (tree.Entry, bool) {
	return m.Entry(tree.NewSym(name, tree.Meta{Deriv: prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "lookup key"})}))
}

func isEdge(n *tree.Node) bool {
	if n.Kind() != tree.KindStr {
		return false
	}
	s, _ := n.Str()
	return s == Pre || s == Post
}

func edge(name string) *tree.Node {
	d := prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "edge stage " + name, Upstream: upstream})
	return tree.NewStr(name, tree.Meta{Deriv: d})
}
