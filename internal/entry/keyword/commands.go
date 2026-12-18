// Upstream: lib/gitlab/ci/config/entry/commands.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Commands is Entry::Commands: `script`, `before_script` and `after_script`,
// a string or arrays of strings nested up to 10 levels. Its value is
// Array(@config).flatten.
var Commands = &entry.Def{
	Name:     "Commands",
	Upstream: "lib/gitlab/ci/config/entry/commands.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.StringOrNestedArrayOfStrings(10)),
	},
	Value: func(n *entry.Node) *tree.Node {
		c := n.Config()
		if isKind(c, tree.KindSeq) {
			return entry.Flatten(c)
		}
		return wrap(n, c)
	},
}
