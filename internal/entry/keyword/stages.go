// Upstream: lib/gitlab/ci/config/entry/stages.rb
// Upstream: lib/gitlab/ci/config/stages.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// stagesMaxNesting is Stages::MAX_NESTING_LEVEL.
const stagesMaxNesting = 10

// Stages is Entry::Stages, the root `stages:` list. Its default is the
// default stage list between the edge stages (Config::Stages.wrap_with_edge_stages)
// and its value is the list flattened.
var Stages = &entry.Def{
	Name:     "Stages",
	Upstream: "lib/gitlab/ci/config/entry/stages.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.NestedArrayOfStrings(stagesMaxNesting)),
	},
	Default: func() *tree.Node {
		return entry.Inject([]string{".pre", "build", "test", "deploy", ".post"},
			"default stage list", "lib/gitlab/ci/config/entry/stages.rb:19-21")
	},
	Value: func(n *entry.Node) *tree.Node { return entry.Flatten(n.Config()) },
}
