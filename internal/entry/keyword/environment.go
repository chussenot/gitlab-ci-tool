// Upstream: lib/gitlab/ci/config/entry/environment.rb
// Upstream: lib/gitlab/regex.rb

package keyword

import (
	"regexp"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const environmentUpstream = "lib/gitlab/ci/config/entry/environment.rb"

// environmentNameRE is Gitlab::Regex.environment_name_regex.
var environmentNameRE = regexp.MustCompile(`\A[a-zA-Z0-9_\$\{\}\. -](?:[a-zA-Z0-9_/\$\{\}\. \-]*[a-zA-Z0-9_\$\{\}\. -])?\z`)

// environmentNameMessage is Gitlab::Regex.environment_name_regex_message.
const environmentNameMessage = "can contain only letters, digits, '-', '_', '/', '$', '{', '}', '.', and spaces, but it cannot start or end with '/'"

func environmentIsHash(n *entry.Node) bool { return assetIsMap(n.Config()) }

// Environment is Entry::Environment, a job's `environment:`: a name or a
// mapping. Its value is {name:, action: "start"} for a name, the mapping
// itself otherwise.
var Environment = &entry.Def{
	Name:                     "Environment",
	Upstream:                 environmentUpstream,
	Kind:                     entry.Configurable,
	SkipConfigHashValidation: skipConfigHash,
	Validations: []entry.Validation{
		entry.Validate(func(v *entry.V) {
			if cfg := v.Config(); !assetIsMap(cfg) && !assetIsString(cfg) {
				v.Add("config", "should be a hash or a string")
			}
		}),
		entry.Validates("name", entry.Presence()),
		entry.Validates("name", entry.Type(entry.ClassString).WithMessage(environmentNameMessage)),
		entry.Validates("name", entry.Format(environmentNameRE).WithMessage(environmentNameMessage)),
		entry.Validates("config", entry.AllowedKeys("name", "url", "action", "on_stop", "auto_stop_in", "kubernetes", "deployment_tier")).
			If(environmentIsHash),
		entry.Validates("url", entry.Type(entry.ClassString), entry.Length(entry.LengthOpts{Max: 255})).
			AllowNil().If(environmentIsHash),
		entry.Validates("action", entry.Type(entry.ClassString),
			entry.Inclusion("start", "stop", "prepare", "verify", "access").
				WithMessage("should be start, stop, prepare, verify, or access")).AllowNil().If(environmentIsHash),
		entry.Validates("deployment_tier", entry.Type(entry.ClassString)).AllowNil().If(environmentIsHash),
		entry.Validates("on_stop", entry.Type(entry.ClassString)).AllowNil().If(environmentIsHash),
		entry.Validates("kubernetes", entry.Type(entry.ClassHash)).AllowNil().If(environmentIsHash),
		entry.Validates("auto_stop_in", entry.Type(entry.ClassString)).AllowNil().If(environmentIsHash),
	},
	Children: []entry.Child{{Key: "kubernetes", Def: Kubernetes}},
	Attrs: map[string]func(n *entry.Node) *tree.Node{
		"name": func(n *entry.Node) *tree.Node {
			if assetIsString(n.Config()) {
				return n.Config()
			}
			return assetGet(n.Config(), "name")
		},
		"action": func(n *entry.Node) *tree.Node { // value[:action] || 'start'
			if a := assetGet(n.Config(), "action"); assetTruthy(a) {
				return a
			}
			return environmentStart()
		},
	},
	Value: func(n *entry.Node) *tree.Node {
		cfg := n.Config()
		switch {
		case assetIsString(cfg):
			return assetHash(n, assetKV{key: "name", val: cfg}, assetKV{key: "action", val: environmentStart()})
		case assetIsMap(cfg):
			return cfg
		}
		return tree.NewMapBuilder(0).Node(n.Normalized(cfg))
	},
}

func environmentStart() *tree.Node {
	return entry.Inject("start", "default environment action", environmentUpstream+":72,93")
}
