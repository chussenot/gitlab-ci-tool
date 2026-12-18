// Upstream: lib/gitlab/ci/config/entry/default.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// defaultAllowedKeys is Default::ALLOWED_KEYS.
var defaultAllowedKeys = []string{"before_script", "after_script", "hooks", "cache", "image", "services",
	"interruptible", "timeout", "retry", "tags", "artifacts", "id_tokens"}

// Default is Entry::Default, the `default:` mapping the jobs inherit from.
// It takes the top-level before_script, after_script, cache, image and
// services it does not write itself (the same nodes); a key written in both
// places raises. hooks and id_tokens are keywords of a later slice.
var Default = &entry.Def{
	Name:     "Default",
	Upstream: "lib/gitlab/ci/config/entry/default.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys(defaultAllowedKeys...)),
	},
	Children: []entry.Child{
		{Key: "before_script", Def: Commands, Inherit: true},
		{Key: "after_script", Def: Commands, Inherit: true},
		{Key: "hooks", Def: laterSlice},
		{Key: "cache", Def: Caches, Inherit: true},
		{Key: "image", Def: Image, Inherit: true},
		{Key: "services", Def: Services, Inherit: true},
		{Key: "interruptible", Def: entry.BooleanEntry},
		{Key: "timeout", Def: Timeout},
		{Key: "retry", Def: Retry},
		{Key: "tags", Def: Tags},
		{Key: "artifacts", Def: Artifacts},
		{Key: "id_tokens", Def: laterSlice},
	},
	Inherit: defaultOverwrite,
}

// defaultOverwrite is Default#overwrite_entry: deps is Root, whose entry of
// the same key is taken when default: has none.
func defaultOverwrite(n, deps *entry.Node, key string, current *entry.Node) (*entry.Node, prov.Span) {
	inherited := deps.Child(key)
	if inherited.Specified() && current.Specified() {
		n.Raise(key + " is defined in top-level and `default:` entry")
	}
	if current.Specified() {
		return nil, prov.Span{}
	}
	return inherited, prov.Span{}
}
