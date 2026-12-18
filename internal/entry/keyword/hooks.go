// Upstream: lib/gitlab/ci/config/entry/hooks.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

// Hooks is Entry::Hooks, a job's `hooks:`: only pre_get_sources_script. It
// includes Configurable and also declares `type: Hash`, so a non-hash
// config reports both.
var Hooks = &entry.Def{
	Name:     "Hooks",
	Upstream: "lib/gitlab/ci/config/entry/hooks.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash), entry.AllowedKeys("pre_get_sources_script")),
	},
	Children: []entry.Child{{Key: "pre_get_sources_script", Def: Commands}},
}
