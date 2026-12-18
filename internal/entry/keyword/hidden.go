// Upstream: lib/gitlab/ci/config/entry/hidden.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// Hidden is Entry::Hidden, a job whose name starts with ".": it must not be
// blank, and it is left out of the jobs' value.
var Hidden = &entry.Def{
	Name:     "Hidden",
	Upstream: "lib/gitlab/ci/config/entry/hidden.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
	},
	Irrelevant: true,
}
