// Upstream: lib/gitlab/ci/config/entry/prefix.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// Prefix is Entry::Prefix, a cache key's `prefix:`.
var Prefix = &entry.Def{
	Name:        "Prefix",
	Upstream:    "lib/gitlab/ci/config/entry/prefix.rb",
	Validations: []entry.Validation{entry.Validates("config", entry.Key())},
}
