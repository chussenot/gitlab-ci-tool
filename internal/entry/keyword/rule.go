// Upstream: lib/gitlab/ci/config/entry/rules/rule.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// ruleSpecifiesDelay is Rule#specifies_delay?.
func ruleSpecifiesDelay(n *entry.Node) bool { return strEq(n.Attr("when"), "delayed") }

// Rule is Entry::Rules::Rule, one item of `rules:`. The syntax of `if` is
// not checked (TOOL).
var Rule = &entry.Def{
	Name:     "Rule",
	Upstream: "lib/gitlab/ci/config/entry/rules/rule.rb",
	Kind:     entry.Configurable,
	Children: []entry.Child{
		{Key: "changes", Def: Changes},
		{Key: "exists", Def: Exists},
		{Key: "variables", Def: Variables},
		{Key: "needs", Def: Needs, Metadata: map[string]any{"allowed_needs": []string{"job"}}},
		{Key: "auto_cancel", Def: AutoCancel},
	},
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.DisallowedKeys("start_in")).Unless(ruleSpecifiesDelay),
		entry.Validates("start_in", entry.Presence()).If(ruleSpecifiesDelay),
		entry.Validates("start_in", entry.Duration(entry.DurationOpts{Limit: "1 week"})).If(ruleSpecifiesDelay),
		entry.Validates("if", entry.Expression()).AllowNil(),
		entry.Validates("allow_failure", entry.Boolean()).AllowNil(),
		entry.Validates("interruptible", entry.Boolean()).AllowNil(),
		entry.Validate(func(v *entry.V) {
			v.Check("when", entry.AllowedValues(strs(v.Node().Opt("allowed_when"))...).AllowNil())
			v.Check("config", entry.AllowedKeys(strs(v.Node().Opt("allowed_keys"))...))
		}),
	},
	Value: func(n *entry.Node) *tree.Node {
		val := func(key string) *tree.Node {
			c := n.Child(key)
			if !c.Specified() {
				return nil
			}
			if !c.Relevant() { // a placeholder: the value is not computed
				return n.Attr(key)
			}
			return n.ChildValue(key)
		}
		return merged(n, n.Config(), true,
			kv{"changes", val("changes")}, kv{"exists", val("exists")}, kv{"variables", val("variables")},
			kv{"needs", val("needs")}, kv{"auto_cancel", val("auto_cancel")})
	},
}
