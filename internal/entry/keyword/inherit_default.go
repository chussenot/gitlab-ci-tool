// Upstream: lib/gitlab/ci/config/entry/inherit/default.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const inheritDefaultUpstream = "lib/gitlab/ci/config/entry/inherit/default.rb"

func isBoolNode(c *tree.Node) bool { return isKind(c, tree.KindBool) }

func isSeqNode(c *tree.Node) bool { return isKind(c, tree.KindSeq) }

// inheritUnknownErrors is the UnknownStrategy#errors of both Inherit classes.
func inheritUnknownErrors(n *entry.Node) []string {
	return []string{n.Location() + " should be a bool or array of strings"}
}

// InheritDefault is Entry::Inherit::Default, `inherit:default`: a boolean
// or the list of default: keys to inherit.
var InheritDefault = &entry.Def{
	Name:     "Default",
	Upstream: inheritDefaultUpstream,
	Strategies: []entry.Strategy{
		// BooleanStrategy < Boolean: Ruby keeps validations per class, so it has none.
		{Def: &entry.Def{Name: "BooleanStrategy", Upstream: inheritDefaultUpstream}, If: isBoolNode},
		{Def: &entry.Def{Name: "ArrayStrategy", Upstream: inheritDefaultUpstream,
			Validations: []entry.Validation{
				entry.Validates("config", entry.Type(entry.ClassArray)),
				entry.Validates("config", entry.ArrayOfStrings()),
				entry.Validates("config", entry.AllowedArrayValues(defaultAllowedKeys...)),
			}}, If: isSeqNode},
	},
	Unknown: &entry.Def{Name: "UnknownStrategy", Upstream: inheritDefaultUpstream, Errors: inheritUnknownErrors},
}

// inheritsDefault is inherit_entry&.default_entry&.inherit?(key), with the
// setting that decided it: true or false for BooleanStrategy, the item
// naming key for ArrayStrategy, false for UnknownStrategy and for a job
// without an inherit entry (invalid at :new).
func inheritsDefault(inherit *entry.Node, key string) (bool, *tree.Node) {
	d := inherit.Child("default")
	if d == nil {
		return false, nil
	}
	c := d.Config()
	switch {
	case isBoolNode(c):
		b, _ := c.Bool()
		return b, c
	case isSeqNode(c):
		for _, it := range c.Items() {
			if strEq(it, key) {
				return true, it
			}
		}
	}
	return false, nil
}
