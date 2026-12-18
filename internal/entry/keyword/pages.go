// Upstream: lib/gitlab/ci/config/entry/pages.rb
// Upstream: lib/gitlab/ci/config/entry/publish.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Pages is Entry::Pages, a job's `pages:`: a boolean or {path_prefix,
// expire_in, publish}.
var Pages = &entry.Def{
	Name:     "Pages",
	Upstream: "lib/gitlab/ci/config/entry/pages.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.HashOrBoolean()),
		entry.Validates("config", entry.AllowedKeys("path_prefix", "expire_in", "publish")),
		entry.Validates("path_prefix", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("expire_in", entry.Duration(entry.DurationOpts{Parser: true, Variable: true})).AllowNil(),
		entry.Validates("publish", entry.Type(entry.ClassString)).AllowNil(),
	},
}

// Publish is Entry::Publish, a job's `publish:`, a path; `public` by default.
var Publish = &entry.Def{
	Name:     "Publish",
	Upstream: "lib/gitlab/ci/config/entry/publish.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassString)),
	},
	Default: func() *tree.Node {
		return entry.Inject("public", "default publish path", "lib/gitlab/ci/config/entry/publish.rb:18-20")
	},
}
