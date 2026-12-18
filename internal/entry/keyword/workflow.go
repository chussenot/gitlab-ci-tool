// Upstream: lib/gitlab/ci/config/entry/workflow.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// rulesPlaceholder stands for Entry::Rules (gct-6sa); the orchestrator
// replaces it with the real Def at merge.
var rulesPlaceholder = entry.Unsupported("keyword.core.rules")

// Workflow is Entry::Workflow. Configurable's `type: Hash` and the class's
// own run both, so a non-Hash workflow reports "should be a hash" twice, as
// GitLab does.
var Workflow = &entry.Def{
	Name:     "Workflow",
	Upstream: "lib/gitlab/ci/config/entry/workflow.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.AllowedKeys("rules", "name", "auto_cancel")),
		entry.Validates("name", entry.Type(entry.ClassString), entry.Length(entry.LengthOpts{Max: 255})).AllowNil(),
	},
	Children: []entry.Child{
		{Key: "rules", Def: rulesPlaceholder, Metadata: map[string]any{
			"allowed_when": []string{"always", "never"},
			"allowed_keys": []string{"if", "changes", "exists", "when", "start_in", "allow_failure", "variables", "needs", "auto_cancel"},
		}},
		{Key: "auto_cancel", Def: AutoCancel},
	},
}
