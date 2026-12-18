// Upstream: lib/gitlab/ci/config/entry/allow_failure.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// AllowFailure is Entry::AllowFailure, a job's `allow_failure:`: a boolean
// or {exit_codes: integer or array of integers}. Its value wraps exit_codes
// in an array (GitLab rewrites the config in place; gct-auo.1 emulates that).
var AllowFailure = &entry.Def{
	Name:     "AllowFailure",
	Upstream: "lib/gitlab/ci/config/entry/allow_failure.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.HashOrBoolean()),
		entry.Validates("config", entry.AllowedKeys("exit_codes")),
		entry.Validates("exit_codes", entry.ArrayOfIntegersOrInteger()).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node {
		codes := n.Attr("exit_codes")
		if entry.Blank(codes) {
			return n.Config()
		}
		return merged(n, n.Config(), false, kv{"exit_codes", wrap(n, codes)})
	},
}
