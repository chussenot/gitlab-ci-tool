// Upstream: lib/gitlab/ci/config/entry/rules.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Rules is Entry::Rules, `rules:` of a job or of workflow: a non-empty array
// (nested arrays flattened) of Rule. The parent's metadata allowed_when and
// allowed_keys say what a rule accepts.
var Rules = &entry.Def{
	Name:     "Rules",
	Upstream: "lib/gitlab/ci/config/entry/rules.rb",
	Kind:     entry.ComposableArray,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.Type(entry.ClassArray)),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Rule },
	// value is [super].flatten: a rule's value is a Hash, so the list itself.
}
