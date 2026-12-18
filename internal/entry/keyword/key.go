// Upstream: lib/gitlab/ci/config/entry/key.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const keyUpstream = "lib/gitlab/ci/config/entry/key.rb"

// Key is Entry::Key, a cache's `key:`: a name (SimpleKey) or a mapping of
// files and a prefix (ComplexKey). Its default is "default".
var Key = &entry.Def{
	Name:     "Key",
	Upstream: keyUpstream,
	Strategies: []entry.Strategy{
		{Def: SimpleKey, If: func(c *tree.Node) bool { return assetIsString(c) || (c != nil && c.Kind() == tree.KindSym) }},
		{Def: ComplexKey, If: assetIsMap},
	},
	Unknown: keyUnknownStrategy,
	Default: func() *tree.Node { return entry.Inject("default", "default cache key", keyUpstream+":60-62") },
}

// SimpleKey is Key::SimpleKey. Its value is the key's to_s.
var SimpleKey = &entry.Def{
	Name:     "SimpleKey",
	Upstream: keyUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Key()),
	},
	Default: func() *tree.Node { return entry.Inject("default", "default cache key", keyUpstream+":21-23") },
	Value: func(n *entry.Node) *tree.Node {
		cfg := n.Config()
		if s, ok := cfg.Sym(); ok && cfg.Kind() == tree.KindSym {
			return tree.NewStr(s, n.Normalized(cfg))
		}
		return cfg
	},
}

// ComplexKey is Key::ComplexKey: exactly one of files and files_commits, and
// an optional prefix.
var ComplexKey = &entry.Def{
	Name:     "ComplexKey",
	Upstream: keyUpstream,
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("files", "files_commits", "prefix")),
		entry.Validates("config", entry.OnlyOneOfKeys("files", "files_commits")),
	},
	Children: []entry.Child{
		{Key: "files", Def: Files, Metadata: map[string]any{"max_size": 10}},
		{Key: "files_commits", Def: Files, Metadata: map[string]any{"max_size": 2}},
		{Key: "prefix", Def: Prefix},
	},
}

// keyUnknownStrategy is Key::UnknownStrategy.
var keyUnknownStrategy = &entry.Def{
	Name:     "UnknownStrategy",
	Upstream: keyUpstream,
	Errors: func(n *entry.Node) []string {
		return []string{n.Location() + " should be a hash, a string or a symbol"}
	},
}
