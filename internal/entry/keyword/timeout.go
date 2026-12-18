// Upstream: lib/gitlab/ci/config/entry/timeout.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/duration"
)

// maxBuildTimeout is Project::MAX_BUILD_TIMEOUT, 1.month: 2629746 seconds.
const maxBuildTimeout = 2629746

// Timeout is Entry::Timeout, a job's `timeout:`: a duration of at most
// ChronicDuration.output(Project::MAX_BUILD_TIMEOUT).
var Timeout = &entry.Def{
	Name:     "Timeout",
	Upstream: "lib/gitlab/ci/config/entry/timeout.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Duration(entry.DurationOpts{Limit: timeoutLimit()})),
	},
}

func timeoutLimit() string {
	s, _ := duration.Output(maxBuildTimeout)
	return s
}
