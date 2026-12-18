// Upstream: lib/gitlab/ci/config/entry/processable.rb

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Entry::Processable is a module included by Job and Bridge: its
// validations, entries, compose!, overwrite_entry and value are shared here.

const processableUpstream = "lib/gitlab/ci/config/entry/processable.rb"

// variablesValueWithData is variables_entry.value_with_data: each
// variable's value_with_data under its name as a String. An invalid
// variable (UnknownStrategy, which has no such method) gives nil.
func variablesValueWithData(variables *entry.Node) *tree.Node {
	if variables == nil {
		return nil
	}
	m := variables.Normalized(variables.Config())
	b := tree.NewMapBuilder(len(variables.Children()))
	for _, c := range variables.Children() {
		k := c.Key()
		if k.Kind() != tree.KindStr {
			k = tree.NewStr(tree.KeyString(k), variables.Normalized(k))
		}
		var data *tree.Node
		switch c.Def() {
		case SimpleVariable:
			data = symMap(c.Normalized(c.Config()), false, kv{"value", c.Value()})
		case ComplexVariable:
			var raw *tree.Node
			if x := c.Attr("expand"); c.Has("expand") {
				raw = tree.NewBool(!truthy(x), c.Normalized(x))
			}
			data = symMap(c.Normalized(c.Config()), true, kv{"value", c.Value()}, kv{"raw", raw})
		default:
			return nil
		}
		b.Set(k, data)
	}
	return b.Node(m)
}

// inheritVariablesValue is inherit_entry&.variables_entry&.value: the
// config of inherit:variables (true when absent), nil without an inherit
// entry.
func inheritVariablesValue(inherit *entry.Node) *tree.Node {
	return inherit.Child("variables").Value()
}

var (
	ruleAllowedWhen = []string{"on_success", "on_failure", "always", "never", "manual", "delayed"}
	ruleAllowedKeys = []string{"if", "changes", "exists", "when", "start_in", "allow_failure", "variables", "needs", "interruptible"}
)

// processableAllowedKeys is PROCESSABLE_ALLOWED_KEYS.
var processableAllowedKeys = []string{"extends", "stage", "only", "except", "rules", "variables",
	"inherit", "allow_failure", "when", "needs", "resource_group", "environment",
	"interruptible", "description"}

// processableAttrs are the attributes Processable computes: name is
// metadata[:name], job_description config[:description].
var processableAttrs = map[string]func(n *entry.Node) *tree.Node{
	"name": func(n *entry.Node) *tree.Node { v, _ := n.Metadata("name").(*tree.Node); return v },
	"job_description": func(n *entry.Node) *tree.Node {
		if !isKind(n.Config(), tree.KindMap) {
			return nil
		}
		return n.Attr("description")
	},
}

// processableValidations are the module's validations, after Configurable's
// `type: Hash`.
func processableValidations() []entry.Validation {
	return []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("name", entry.Presence()),
		entry.Validates("name", entry.Type(entry.ClassSymbol)),
		entry.Validates("name", entry.Length(entry.LengthOpts{Max: 255})),
		entry.Validates("config", entry.MutuallyExclusiveKeys("script", "trigger")),
		entry.Validates("config", entry.MutuallyExclusiveKeys("run", "trigger")),
		entry.Validates("config", entry.DisallowedKeysIgnoringNil("only", "except", "start_in").
			WithMessage("key may not be used with `rules`")).If(func(n *entry.Node) bool { return n.HasValue("rules") }),
		entry.Validates("extends", entry.ArrayOfStringsOrString()).AllowNil(),
		entry.Validates("rules", entry.NestedArrayOfHashesOrArrays(10)).AllowNil(),
		entry.Validates("resource_group", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("job_description", entry.Type(entry.ClassString), entry.Length(entry.LengthOpts{Max: 128})).AllowNil(),
	}
}

// processableChildren are the module's `entry` declarations.
func processableChildren() []entry.Child {
	return []entry.Child{
		{Key: "stage", Def: Stage},
		{Key: "only", Def: Policy, Default: defaultOnly},
		{Key: "except", Def: Policy},
		{Key: "rules", Def: Rules, Metadata: map[string]any{"allowed_when": ruleAllowedWhen, "allowed_keys": ruleAllowedKeys}},
		{Key: "variables", Def: Variables, Metadata: map[string]any{"allowed_value_data": []string{"value", "expand"}}},
		{Key: "inherit", Def: Inherit, Default: func() *tree.Node {
			return entry.Inject(tree.ErasedMap{}, "default inherit:", processableUpstream+":76")
		}},
		{Key: "environment", Def: Environment},
		{Key: "interruptible", Def: entry.BooleanEntry, Inherit: true},
	}
}

// hasWorkflowRules is deps&.workflow_entry&.has_rules?.
func hasWorkflowRules(deps *entry.Node) bool {
	w := deps.Child("workflow")
	return w != nil && w.Has("rules")
}

// processableCompose is the block Processable#compose! passes to super:
// with rules (the job's or workflow's), the implicit only and except go.
// skip_branch_pipelines_for_mrs? reads a project setting; the tool has no
// project, so it is false.
func processableCompose(n, deps *entry.Node) {
	if n.Has("rules") || hasWorkflowRules(deps) {
		if !n.Defined("only") {
			n.Delete("only")
		}
		if !n.Defined("except") {
			n.Delete("except")
		}
	}
}

// processableAfter is validate_against_warnings, unless workflow has rules.
func processableAfter(n, deps *entry.Node) {
	if hasWorkflowRules(deps) {
		return
	}
	rules := n.ChildValue("rules")
	if !isKind(rules, tree.KindSeq) || rules.Len() == 0 {
		return
	}
	last := rules.Item(rules.Len() - 1)
	if !isKind(last, tree.KindMap) || last.Len() != 1 {
		return
	}
	w, ok := last.Get("when")
	if !ok || strEq(w, "never") {
		return
	}
	n.AddWarning("may allow multiple pipelines to run for a single action due to `rules:when` clause with no `workflow:rules` - " +
		"read more: https://docs.gitlab.com/ee/ci/jobs/job_troubleshooting.html#warning-job-may-allow-multiple-pipelines-to-run-for-a-single-action")
}

// processableInherit is Processable#overwrite_entry.
func processableInherit(n, deps *entry.Node, key string, current *entry.Node) (*entry.Node, prov.Span) {
	ok, via := inheritsDefault(n.Child("inherit"), key)
	if !ok {
		return nil, prov.Span{}
	}
	d := deps.Child("default")
	if d == nil || current.Specified() {
		return nil, prov.Span{}
	}
	var span prov.Span
	if via != nil {
		span = via.Span()
	}
	return d.Child(key), span
}

// processableValue is Processable#value, before its compact (the caller
// merges its own keys and compacts).
func processableValue(n *entry.Node) []kv {
	var env, envName, desc, interruptible *tree.Node
	if n.Defined("environment") {
		env = childValue(n, "environment")
		envName = get(env, "name")
	}
	if d := n.Attr("description"); !entry.Blank(d) {
		desc = d
	}
	if n.Defined("interruptible") {
		interruptible = n.Inherited("interruptible", n.ChildValue("interruptible"))
	}
	return []kv{
		{"name", processableAttrs["name"](n)},
		{"stage", n.ChildValue("stage")},
		{"extends", n.Attr("extends")},
		{"rules", n.ChildValue("rules")},
		{"job_variables", variablesValueWithData(n.Child("variables"))},
		{"root_variables_inheritance", inheritVariablesValue(n.Child("inherit"))},
		{"only", n.ChildValue("only")},
		{"except", n.ChildValue("except")},
		{"environment", env},
		{"environment_name", envName},
		{"resource_group", n.Attr("resource_group")},
		{"description", desc},
		{"interruptible", interruptible},
	}
}

// matching is the common part of Job.matching? and Bridge.matching?: a
// Hash under a name that does not start with ".".
func matching(name, config *tree.Node) bool {
	return !strings.HasPrefix(toS(name), ".") && isKind(config, tree.KindMap)
}

// manualAction is Processable#manual_action?.
func manualAction(n *entry.Node) bool { return strEq(n.Attr("when"), "manual") }
