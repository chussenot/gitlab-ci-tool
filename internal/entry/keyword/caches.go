// Upstream: lib/gitlab/ci/config/entry/caches.rb

package keyword

import (
	"fmt"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Caches is Entry::Caches, `cache:` at the top level, in `default:` and in a
// job: one Cache mapping or an Array of at most ci_max_caches_per_job. It has
// no key (its location is "caches"); its items are located at "cache".
var Caches = &entry.Def{
	Name:     "Caches",
	Upstream: "lib/gitlab/ci/config/entry/caches.rb",
	Kind:     entry.ComposableArray,
	Validations: []entry.Validation{
		entry.Validate(func(v *entry.V) {
			cfg := v.Config()
			if !assetIsMap(cfg) && !assetIsSeq(cfg) {
				v.Add("config", "can only be a Hash or an Array")
			}
			limit := v.Node().Profile().MaxCachesPerJob
			if assetIsSeq(cfg) && cfg.Len() > limit {
				v.Add("config", fmt.Sprintf("no more than %d caches can be created", limit))
			}
		}),
	},
	Init:       func(n *entry.Node) { n.SetKey(nil) },
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Cache },
}
