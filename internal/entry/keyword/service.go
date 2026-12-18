// Upstream: lib/gitlab/ci/config/entry/service.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Placeholders for classes other beads own; replace them with the real Defs
// (Variables, gct-fdt; Commands, gct-6sa) once those land.
var (
	serviceVariablesPlaceholder = entry.Unsupported("keyword.core.variables")
	serviceCommandsPlaceholder  = entry.Unsupported("keyword.core.script")
)

// Service is Entry::Service, one item of `services:`: Imageable plus
// `command`, `alias` and `variables`.
var Service = &entry.Def{
	Name:                     "Service",
	Upstream:                 "lib/gitlab/ci/config/entry/service.rb",
	Kind:                     entry.Configurable,
	SkipConfigHashValidation: skipConfigHash,
	Validations: append(imageableValidations(),
		entry.Validates("config", entry.AllowedKeys(append([]string{"command", "alias", "variables"}, imageableAllowedKeys...)...)),
		entry.Validates("alias", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("alias", entry.Type(entry.ClassString), entry.Presence()).
			Unless(func(n *entry.Node) bool { return assetBlank(n.Attr("ports")) }),
	),
	Children: append(imageableChildren(),
		entry.Child{Key: "variables", Def: serviceVariablesPlaceholder},
		entry.Child{Key: "command", Def: serviceCommandsPlaceholder},
	),
	Attrs: imageableAttrs(),
	Value: func(n *entry.Node) *tree.Node {
		v := imageableValue(n)
		if !assetIsMap(n.Config()) {
			return v
		}
		var pairs []assetKV
		for k, val := range v.Map().All() {
			pairs = append(pairs, assetKV{key: tree.KeyString(k), val: val, node: k})
		}
		var command, variables *tree.Node
		if n.Defined("command") {
			command = n.ChildValue("command")
		}
		if n.Defined("variables") {
			variables = n.ChildValue("variables")
		}
		return assetHash(n, append(pairs,
			assetKV{key: "command", val: command},
			assetKV{key: "alias", val: n.Attr("alias")},
			assetKV{key: "variables", val: variables})...)
	},
}
