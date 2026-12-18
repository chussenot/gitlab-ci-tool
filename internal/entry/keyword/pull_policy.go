// Upstream: lib/gitlab/ci/config/entry/pull_policy.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// pullPolicies is PullPolicy::ALLOWED_POLICIES.
var pullPolicies = []string{"always", "never", "if-not-present"}

// PullPolicy is Entry::PullPolicy, an image's or service's `pull_policy:`.
// Its value is the policies as an Array, nil when there are none.
var PullPolicy = &entry.Def{
	Name:     "PullPolicy",
	Upstream: "lib/gitlab/ci/config/entry/pull_policy.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOfStringsOrString()),
		entry.Validates("config", entry.AllowedArrayValues(pullPolicies...), entry.Presence()).
			If(func(n *entry.Node) bool { return assetIsSeq(n.Config()) }),
		entry.Validates("config", entry.Inclusion(pullPolicies...)).
			If(func(n *entry.Node) bool { return assetIsString(n.Config()) }),
	},
	Value: func(n *entry.Node) *tree.Node { // Array(@config).presence
		cfg := n.Config()
		if assetNil(cfg) || (assetIsSeq(cfg) && cfg.Len() == 0) {
			return nil
		}
		if assetIsMap(cfg) {
			return cfg // Array(hash) is its pairs; never valid, never composed
		}
		return assetArray(n, cfg)
	},
}
