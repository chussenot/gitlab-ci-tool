// Upstream: lib/gitlab/ci/config/entry/cache.rb

package keyword

import (
	"regexp"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const cacheUpstream = "lib/gitlab/ci/config/entry/cache.rb"

// cachePolicyRE is Cache::ALLOWED_POLICY, unanchored as in Ruby.
// Onigmo reads `\$\w{1,255}*` as (\w{1,255})*, which RE2 refuses; it matches
// exactly what `\$\w*` matches.
var cachePolicyRE = regexp.MustCompile(`pull-push|push|pull|\$\w*`)

var cacheWhen = []string{"on_success", "on_failure", "always"}

// Cache is Entry::Cache, one cache of `cache:`. Its value is its specified
// entries followed by key, unprotect, policy, when and fallback_keys, with
// GitLab's defaults.
var Cache = &entry.Def{
	Name:     "Cache",
	Upstream: cacheUpstream,
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash),
			entry.AllowedKeys("key", "untracked", "paths", "when", "policy", "unprotect", "fallback_keys")),
		entry.Validates("policy", entry.Type(entry.ClassString),
			entry.Format(cachePolicyRE).WithMessage("should be a variable or one of: pull-push, push, pull")).AllowBlank(),
		entry.Validates("when", entry.Type(entry.ClassString),
			entry.Inclusion(cacheWhen...).WithMessage("should be one of: on_success, on_failure, always")).AllowNil(),
		entry.Validates("fallback_keys", entry.Length(entry.LengthOpts{Max: 5, TooLong: "has to many entries (maximum %{count})"})).AllowNil(),
	},
	Children: []entry.Child{
		{Key: "key", Def: Key},
		{Key: "unprotect", Def: entry.BooleanEntry},
		{Key: "untracked", Def: entry.BooleanEntry},
		{Key: "paths", Def: Paths},
		{Key: "fallback_keys", Def: entry.ArrayOfStringsEntry},
	},
	Value: cacheValue,
}

func cacheValue(n *entry.Node) *tree.Node {
	cfg := n.Config()
	b := tree.NewMapBuilder(8)
	for _, c := range n.Children() { // super
		if !c.Specified() || !c.Relevant() {
			continue
		}
		v := c.Value()
		if v == nil {
			v = tree.NewNull(n.Normalized())
		}
		b.Set(c.Key(), v)
	}
	or := func(attr string, dflt any, line string) *tree.Node {
		if v := n.Attr(attr); assetTruthy(v) {
			return v
		}
		return entry.Inject(dflt, "default cache "+attr, cacheUpstream+":"+line)
	}
	key := n.ChildValue("key")
	if key == nil {
		key = tree.NewNull(n.Normalized())
	}
	b.Set(assetKey(cfg, "key"), key)
	b.Set(assetKey(cfg, "unprotect"), or("unprotect", false, "57"))
	b.Set(assetKey(cfg, "policy"), or("policy", "pull-push", "58"))
	b.Set(assetKey(cfg, "when"), or("when", "on_success", "60"))
	b.Set(assetKey(cfg, "fallback_keys"), or("fallback_keys", []any{}, "61"))
	return b.Node(n.Normalized(cfg))
}
