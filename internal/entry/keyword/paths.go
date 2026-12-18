// Upstream: lib/gitlab/ci/config/entry/paths.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// Paths is Entry::Paths, a cache's `paths:`.
var Paths = &entry.Def{
	Name:        "Paths",
	Upstream:    "lib/gitlab/ci/config/entry/paths.rb",
	Validations: []entry.Validation{entry.Validates("config", entry.ArrayOfStrings())},
}
