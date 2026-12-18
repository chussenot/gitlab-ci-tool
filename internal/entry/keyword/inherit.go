// Upstream: lib/gitlab/ci/config/entry/inherit.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const inheritUpstream = "lib/gitlab/ci/config/entry/inherit.rb"

// inheritTrue is the declared `default: true` of Inherit's two entries.
func inheritTrue() *tree.Node {
	return entry.Inject(true, "declared default true", inheritUpstream+":19-25")
}

// Inherit is Entry::Inherit, a job's `inherit:`: whether it inherits
// `default:` and the top-level variables.
var Inherit = &entry.Def{
	Name:     "Inherit",
	Upstream: inheritUpstream,
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("default", "variables")),
	},
	Children: []entry.Child{
		{Key: "default", Def: InheritDefault, Default: inheritTrue},
		{Key: "variables", Def: InheritVariables, Default: inheritTrue},
	},
}
