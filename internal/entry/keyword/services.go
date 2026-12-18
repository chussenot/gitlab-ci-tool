// Upstream: lib/gitlab/ci/config/entry/services.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Services is Entry::Services, `services:` at the top level, in `default:`
// and in a job: an Array of Service.
var Services = &entry.Def{
	Name:     "Services",
	Upstream: "lib/gitlab/ci/config/entry/services.rb",
	Kind:     entry.ComposableArray,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassArray)),
		entry.Validates("config", entry.ServicesWithPortsAliasUnique()).If(withImagePorts),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Service },
	Value: func(n *entry.Node) *tree.Node { // super.compact
		cfg := n.Config()
		items := make([]*tree.Node, 0, len(n.Children()))
		same := assetIsSeq(cfg) && cfg.Len() == len(n.Children())
		for i, c := range n.Children() {
			v := c.Value()
			if assetNil(v) {
				same = false
				continue
			}
			same = same && cfg.Item(i) == v
			items = append(items, v)
		}
		if same {
			return cfg
		}
		return tree.NewSeq(items, n.Normalized(cfg))
	},
}
