// Upstream: lib/gitlab/ci/config/entry/variables.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Variables is Entry::Variables: one Variable per key, given the
// allowed_value_data of the declaration that holds it. Its value has the
// keys as Strings (key.to_s).
var Variables = &entry.Def{
	Name:     "Variables",
	Upstream: "lib/gitlab/ci/config/entry/variables.rb",
	Kind:     entry.ComposableHash,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
	},
	Default: func() *tree.Node {
		return entry.Inject(tree.ErasedMap{}, "default variables {}", "lib/gitlab/ci/config/entry/variables.rb:13-15")
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Variable },
	ComposableMetadata: func(n *entry.Node) map[string]any {
		return map[string]any{"allowed_value_data": n.Opt("allowed_value_data")}
	},
	Value: func(n *entry.Node) *tree.Node {
		b := tree.NewMapBuilder(len(n.Children()))
		for _, c := range n.Children() {
			k := c.Key()
			if k.Kind() != tree.KindStr {
				k = tree.NewStr(tree.KeyString(k), n.Normalized(k))
			}
			b.Set(k, c.Value())
		}
		return b.Node(n.Normalized(n.Config()))
	},
}
