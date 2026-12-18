// Upstream: lib/gitlab/ci/config/entry/port.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Port is Entry::Port, one item of `ports:`: a number or a mapping.
var Port = &entry.Def{
	Name:     "Port",
	Upstream: "lib/gitlab/ci/config/entry/port.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.HashOrInteger()),
		entry.Validates("config", entry.AllowedKeys("number", "protocol", "name")),
		entry.Validates("number", entry.Type(entry.ClassInteger), entry.Presence()),
		entry.Validates("protocol", entry.Type(entry.ClassString),
			entry.Inclusion("http", "https").WithMessage("should be http or https")).AllowBlank(),
		entry.Validates("name", entry.Type(entry.ClassString)).AllowNil(), // presence: false adds no validator
	},
	Attrs: map[string]func(n *entry.Node) *tree.Node{
		"number":   func(n *entry.Node) *tree.Node { return assetGet(n.Value(), "number") },
		"protocol": func(n *entry.Node) *tree.Node { return assetGet(n.Value(), "protocol") },
		"name":     func(n *entry.Node) *tree.Node { return assetGet(n.Value(), "name") },
	},
	Value: func(n *entry.Node) *tree.Node {
		cfg := n.Config()
		switch {
		case cfg != nil && cfg.Kind() == tree.KindInt:
			return assetHash(n, assetKV{key: "number", val: cfg})
		case assetIsMap(cfg):
			return cfg
		}
		return tree.NewMapBuilder(0).Node(n.Normalized(cfg))
	},
}
