// Upstream: lib/gitlab/ci/config/entry/stage.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Stage is Entry::Stage, a job's `stage:`. Its default is "test".
var Stage = &entry.Def{
	Name:     "Stage",
	Upstream: "lib/gitlab/ci/config/entry/stage.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassString)),
	},
	Default: func() *tree.Node {
		return entry.Inject("test", "default stage", "lib/gitlab/ci/config/entry/stage.rb:17-19")
	},
}
