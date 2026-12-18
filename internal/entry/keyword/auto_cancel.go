// Upstream: lib/gitlab/ci/config/entry/auto_cancel.rb
// Upstream: app/models/ci/pipeline_metadata.rb

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
)

// The keys of Ci::PipelineMetadata's enums auto_cancel_on_new_commit and
// auto_cancel_on_job_failure, in declaration order.
var (
	autoCancelOnNewCommit  = []string{"conservative", "interruptible", "none"}
	autoCancelOnJobFailure = []string{"none", "all"}
)

// AutoCancel is Entry::AutoCancel, `workflow:auto_cancel` and a workflow
// rule's `auto_cancel`.
var AutoCancel = &entry.Def{
	Name:     "AutoCancel",
	Upstream: "lib/gitlab/ci/config/entry/auto_cancel.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash), entry.AllowedKeys("on_new_commit", "on_job_failure")),
		entry.Validates("on_new_commit", entry.Type(entry.ClassString),
			entry.Inclusion(autoCancelOnNewCommit...).WithMessage("must be one of: "+strings.Join(autoCancelOnNewCommit, ", "))).AllowNil(),
		entry.Validates("on_job_failure", entry.Type(entry.ClassString),
			entry.Inclusion(autoCancelOnJobFailure...).WithMessage("must be one of: "+strings.Join(autoCancelOnJobFailure, ", "))).AllowNil(),
	},
}
