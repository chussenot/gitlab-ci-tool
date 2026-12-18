// Upstream: lib/gitlab/ci/config/entry/trigger.rb
// Upstream: lib/gitlab/ci/config/entry/trigger/forward.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const triggerUpstream = "lib/gitlab/ci/config/entry/trigger.rb"

// triggerIncludeMaxSize is SameProjectTrigger::INCLUDE_MAX_SIZE.
const triggerIncludeMaxSize = 3

// Trigger is Entry::Trigger, a bridge's `trigger:`: a project path (String)
// or a Hash, which is a cross-project trigger without `include` and a
// same-project (child pipeline) trigger with it.
var Trigger = &entry.Def{
	Name:     "Trigger",
	Upstream: triggerUpstream,
	Strategies: []entry.Strategy{
		{Def: SimpleTrigger, If: isStr},
		{Def: ComplexTrigger, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: &entry.Def{
		Name:     "UnknownStrategy",
		Upstream: triggerUpstream,
		Errors:   func(n *entry.Node) []string { return []string{n.Location() + " has to be either a string or a hash"} },
	},
}

// SimpleTrigger is Entry::Trigger::SimpleTrigger: `trigger: project`.
var SimpleTrigger = &entry.Def{
	Name:        "SimpleTrigger",
	Upstream:    triggerUpstream,
	Validations: []entry.Validation{entry.Validates("config", entry.Presence())},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), false, kv{"project", n.Config()})
	},
}

// ComplexTrigger is Entry::Trigger::ComplexTrigger, the dispatch of a Hash.
var ComplexTrigger = &entry.Def{
	Name:     "ComplexTrigger",
	Upstream: triggerUpstream,
	Strategies: []entry.Strategy{
		{Def: CrossProjectTrigger, If: func(c *tree.Node) bool { return !has(c, "include") }},
		{Def: SameProjectTrigger, If: func(c *tree.Node) bool { return has(c, "include") }},
	},
	Unknown: &entry.Def{
		Name:     "UnknownStrategy",
		Upstream: triggerUpstream,
		Errors:   func(*entry.Node) []string { return []string{"config must specify either project or include"} },
	},
}

var triggerStrategyInclusion = entry.Inclusion("depend", "mirror").WithMessage("should be depend or mirror")

// CrossProjectTrigger is Entry::Trigger::ComplexTrigger::CrossProjectTrigger.
var CrossProjectTrigger = &entry.Def{
	Name:     "CrossProjectTrigger",
	Upstream: triggerUpstream,
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("project", "branch", "strategy", "forward", "inputs")),
		entry.Validates("inputs", entry.Type(entry.ClassHash)).AllowNil(),
		entry.Validates("project", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("branch", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("strategy", entry.Type(entry.ClassString), triggerStrategyInclusion).AllowNil(),
	},
	Children: []entry.Child{{Key: "forward", Def: TriggerForward}},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), true,
			kv{"project", n.Attr("project")}, kv{"branch", n.Attr("branch")}, kv{"strategy", n.Attr("strategy")},
			kv{"forward", definedValue(n, "forward")}, kv{"inputs", n.Attr("inputs")})
	},
}

// SameProjectTrigger is Entry::Trigger::ComplexTrigger::SameProjectTrigger,
// the parent-child trigger.
var SameProjectTrigger = &entry.Def{
	Name:     "SameProjectTrigger",
	Upstream: triggerUpstream,
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("strategy", "include", "forward")),
		entry.Validates("strategy", entry.Type(entry.ClassString), triggerStrategyInclusion).AllowNil(),
	},
	Children: []entry.Child{
		{Key: "include", Def: Includes, Reserved: true, Metadata: map[string]any{"max_size": triggerIncludeMaxSize}},
		{Key: "forward", Def: TriggerForward},
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), true,
			kv{"include", n.Attr("include")}, kv{"strategy", n.Attr("strategy")}, kv{"forward", definedValue(n, "forward")})
	},
}

// TriggerForward is Entry::Trigger::Forward: two booleans.
var TriggerForward = &entry.Def{
	Name:     "Forward",
	Upstream: "lib/gitlab/ci/config/entry/trigger/forward.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("yaml_variables", "pipeline_variables")),
		entry.Validates("yaml_variables", entry.Boolean()).AllowNil(),
		entry.Validates("pipeline_variables", entry.Boolean()).AllowNil(),
	},
}
