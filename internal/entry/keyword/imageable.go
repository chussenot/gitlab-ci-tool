// Upstream: lib/gitlab/ci/config/entry/imageable.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Imageable is a module (Image and Service include it), so it is not a Def:
// these are its declarations, which each including class lists.

// imageableAllowedKeys is IMAGEABLE_ALLOWED_KEYS.
var imageableAllowedKeys = []string{"docker", "kubernetes", "name", "entrypoint", "ports", "pull_policy"}

// imageableValidations are the validations Imageable's included block adds,
// after Configurable's `type: Hash` (skipped: skip_config_hash_validation?
// is true).
func imageableValidations() []entry.Validation {
	return []entry.Validation{
		entry.Validates("config", entry.HashOrString()),
		entry.Validates("config", entry.DisallowedKeys("ports")).Unless(withImagePorts),
		entry.Validates("name", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("entrypoint", entry.ArrayOfStrings()).AllowNil(),
		entry.Validates("executor_opts", entry.JSONSchema("keyword.schema", "executor_opts", 0)).AllowNil(),
	}
}

func withImagePorts(n *entry.Node) bool {
	return n.Opt("with_image_ports") != nil && n.Opt("with_image_ports") != false
}

func skipConfigHash(*entry.Node) bool { return true }

// imageableChildren are Imageable's `entry` declarations.
func imageableChildren() []entry.Child {
	return []entry.Child{
		{Key: "ports", Def: Ports},
		{Key: "pull_policy", Def: PullPolicy},
	}
}

// imageableAttrs are the methods the validations read: name and entrypoint
// (value[:name], value[:entrypoint]) and executor_opts.
func imageableAttrs() map[string]func(n *entry.Node) *tree.Node {
	return map[string]func(n *entry.Node) *tree.Node{
		"name": func(n *entry.Node) *tree.Node {
			if assetIsString(n.Config()) {
				return n.Config()
			}
			return assetGet(n.Config(), "name")
		},
		"entrypoint":    func(n *entry.Node) *tree.Node { return assetGet(n.Config(), "entrypoint") },
		"executor_opts": executorOpts,
	}
}

// executorOpts is `config.slice(:docker, :kubernetes).compact.presence`; slice
// gives the keys in the order of its arguments.
func executorOpts(n *entry.Node) *tree.Node {
	cfg := n.Config()
	if !assetIsMap(cfg) {
		return nil
	}
	b := tree.NewMapBuilder(2)
	for _, name := range []string{"docker", "kubernetes"} {
		for k, v := range cfg.Map().All() {
			if s, ok := k.Sym(); ok && s == name && !assetNil(v) {
				b.Set(k, v)
			}
		}
	}
	if b.Len() == 0 {
		return nil
	}
	return b.Node(n.Normalized(cfg))
}

// imageableValue is Imageable#value.
func imageableValue(n *entry.Node) *tree.Node {
	cfg := n.Config()
	switch {
	case assetIsString(cfg):
		return assetHash(n, assetKV{key: "name", val: cfg})
	case assetIsMap(cfg):
		var ports *tree.Node
		if n.Defined("ports") {
			ports = n.ChildValue("ports")
		}
		return assetHash(n,
			assetKV{key: "name", val: assetGet(cfg, "name")},
			assetKV{key: "entrypoint", val: assetGet(cfg, "entrypoint")},
			assetKV{key: "executor_opts", val: executorOpts(n)},
			assetKV{key: "ports", val: ports},
			assetKV{key: "pull_policy", val: n.ChildValue("pull_policy")},
		)
	}
	return tree.NewMapBuilder(0).Node(n.Normalized(cfg))
}
