// Upstream: lib/gitlab/ci/config/entry/policy.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const policyUpstream = "lib/gitlab/ci/config/entry/policy.rb"

// defaultOnly is Policy::DEFAULT_ONLY, a job's implicit `only:`.
func defaultOnly() *tree.Node {
	return entry.Inject(tree.ErasedMap{{Key: tree.Symbol("refs"), Value: []any{"branches", "tags"}}},
		"default only: of a job", policyUpstream+":14")
}

// Policy is Entry::Policy, a job's `only:` and `except:`: an array of refs
// (RefsPolicy) or a Hash (ComplexPolicy). Its value is the default deep
// merged with the strategy's value.
var Policy = &entry.Def{
	Name:     "Policy",
	Upstream: policyUpstream,
	Strategies: []entry.Strategy{
		{Def: RefsPolicy, If: func(c *tree.Node) bool { return isKind(c, tree.KindSeq) }},
		{Def: ComplexPolicy, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: policyUnknown,
	Value:   policyValue,
}

// policyValue is default.to_h.deep_merge(subject.value.to_h). The default
// (DEFAULT_ONLY or nil) has no nested Hash, so the deep merge is a merge.
func policyValue(n *entry.Node) *tree.Node {
	sub := n.Def().Value
	var v *tree.Node
	if sub != nil {
		v = sub(n)
	} else {
		v = n.Config()
	}
	d := n.Default()
	if !isKind(d, tree.KindMap) || d.Len() == 0 {
		if !isKind(v, tree.KindMap) { // nil.to_h
			return symMap(n.Normalized(v), false)
		}
		return v
	}
	b := tree.NewMapBuilder(d.Len() + v.Len())
	for k, x := range d.Map().All() {
		b.Set(k, x)
	}
	if isKind(v, tree.KindMap) {
		for k, x := range v.Map().All() {
			b.Set(k, x)
		}
	}
	return b.Node(n.Normalized(d, v))
}

// RefsPolicy is Entry::Policy::RefsPolicy: an array of refs and /regexps/;
// its value is {refs: config}.
var RefsPolicy = &entry.Def{
	Name:     "RefsPolicy",
	Upstream: policyUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOfStringsOrRegexps()),
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), false, kv{"refs", n.Config()})
	},
}

// ComplexPolicy is Entry::Policy::ComplexPolicy: {refs, kubernetes,
// variables, changes}. The syntax of each `variables` expression is not
// checked (TOOL).
var ComplexPolicy = &entry.Def{
	Name:     "ComplexPolicy",
	Upstream: policyUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("refs", "kubernetes", "variables", "changes")),
		entry.Validates("variables", entry.Expression()).If(func(n *entry.Node) bool {
			for _, it := range seqOf(n.Attr("variables")) {
				if isStr(it) {
					return true
				}
			}
			return false
		}),
		entry.Validate(func(v *entry.V) { // variables_expressions_syntax, its non-String half
			for _, it := range seqOf(v.Attr("variables")) {
				if !isStr(it) {
					v.Add("variables", "Invalid expression syntax")
				}
			}
		}),
		entry.Validates("refs", entry.ArrayOfStringsOrRegexps()).AllowNil(),
		entry.Validates("kubernetes", entry.AllowedValues("active")).AllowNil(),
		entry.Validates("variables", entry.ArrayOfStrings()).AllowNil(),
		entry.Validates("changes", entry.ArrayOfStrings()).AllowNil(),
	},
}

// policyUnknown is Entry::Policy::UnknownStrategy.
var policyUnknown = &entry.Def{
	Name:     "UnknownStrategy",
	Upstream: policyUpstream,
	Errors: func(n *entry.Node) []string {
		return []string{n.Location() + " has to be either an array of conditions or a hash"}
	},
}

// seqOf is the items of an Array, none for anything else.
func seqOf(v *tree.Node) []*tree.Node {
	if !isKind(v, tree.KindSeq) {
		return nil
	}
	return v.ItemSlice()
}
