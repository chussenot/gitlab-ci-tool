// Upstream: lib/gitlab/ci/config/entry/jobs.rb
// Upstream: lib/gitlab/ci/config/entry/job.rb
// Upstream: lib/gitlab/ci/config/entry/bridge.rb

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Placeholders for the job classes gct-6sa implements; the orchestrator
// replaces them with the real Defs at merge. Classification (their
// `matching?` and `visible?`) is ported here, in findJobType.
var (
	jobPlaceholder    = entry.Unsupported("keyword.core.job") // Entry::Job (gct-6sa)
	bridgePlaceholder = entry.Unsupported("keyword.core.job") // Entry::Bridge (gct-6sa)
)

// findJobType is Jobs.find_type: the first of Hidden, Job and Bridge whose
// `matching?` accepts the name and config, nil when none does.
func findJobType(name, config *tree.Node) *entry.Def {
	if strings.HasPrefix(tree.KeyString(name), ".") { // Hidden.matching?
		return Hidden
	}
	if config == nil || config.Kind() != tree.KindMap {
		return nil
	}
	has := func(k string) bool { _, ok := config.Get(k); return ok }
	switch {
	case has("script") || has("run"): // Job.matching?
		return jobPlaceholder
	case has("trigger") || has("needs"): // Bridge.matching?
		return bridgePlaceholder
	}
	return nil
}

// Jobs is Entry::Jobs, the jobs Root moved out of its config: one child per
// job, of the class findJobType gives.
var Jobs = &entry.Def{
	Name:     "Jobs",
	Upstream: "lib/gitlab/ci/config/entry/jobs.rb",
	Kind:     entry.ComposableHash,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validate(func(v *entry.V) {
			cfg := v.Config()
			if cfg == nil || cfg.Kind() != tree.KindMap {
				return // shortcut: Ruby would iterate a non-Hash; Root only ever gives a Hash
			}
			visible := false
			for name, value := range cfg.Map().All() {
				switch findJobType(name, value) {
				case nil:
					v.Add("base", tree.KeyString(name)+" config should implement the script:, run:, or trigger: keyword")
				case Hidden:
				default:
					visible = true
				}
			}
			if !visible {
				v.Add("config", "should contain at least one visible job")
			}
		}),
	},
	Composable: func(_ *entry.Node, key, value *tree.Node) *entry.Def { return findJobType(key, value) },
}
