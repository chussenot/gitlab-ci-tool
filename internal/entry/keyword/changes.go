// Upstream: lib/gitlab/ci/config/entry/rules/rule/changes.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const changesUpstream = "lib/gitlab/ci/config/entry/rules/rule/changes.rb"

// regexpMaxLength is Gitlab::Ci::Build::Rules::Rule::Clause::REGEXP_MAX_LENGTH.
const regexpMaxLength = 255

// rulesPathsLimit is the 50 paths `changes` and `exists` accept.
var rulesPaths = entry.Length(entry.LengthOpts{Max: 50, TooLong: "has too many entries (maximum %{count})"})

// regexpChecked is the condition of regexp_is_valid's compilation: a String
// short enough. The tool does not compile Onigmo patterns (TOOL).
func regexpChecked(n *entry.Node) bool {
	r := n.Attr("regexp")
	if !isStr(r) {
		return false
	}
	s, _ := r.Text()
	return len([]rune(s)) <= regexpMaxLength
}

var regexpSkip = entry.Skip("rules.regexp", "the Onigmo `regexp`")

// Changes is Entry::Rules::Rule::Changes, a rule's `changes:`: an array of
// paths (SimpleChanges) or a Hash (ComplexChanges).
var Changes = &entry.Def{
	Name:     "Changes",
	Upstream: changesUpstream,
	Strategies: []entry.Strategy{
		{Def: SimpleChanges, If: func(c *tree.Node) bool { return isKind(c, tree.KindSeq) }},
		{Def: ComplexChanges, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: &entry.Def{
		Name:     "UnknownStrategy",
		Upstream: changesUpstream,
		Errors: func(n *entry.Node) []string {
			return []string{n.Location() + " should be an array or a hash"}
		},
	},
}

// SimpleChanges is Entry::Rules::Rule::Changes::SimpleChanges; its value is
// {paths: config}.
var SimpleChanges = &entry.Def{
	Name:     "SimpleChanges",
	Upstream: changesUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOfStrings(), rulesPaths),
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), true, kv{"paths", n.Config()})
	},
}

// ComplexChanges is Entry::Rules::Rule::Changes::ComplexChanges: {paths,
// compare_to, regexp}.
var ComplexChanges = &entry.Def{
	Name:     "ComplexChanges",
	Upstream: changesUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("paths", "compare_to", "regexp")),
		entry.Validates("config", entry.OnlyOneOfKeys("paths", "regexp")),
		entry.Validates("compare_to", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("regexp", entry.Type(entry.ClassString), entry.Length(entry.LengthOpts{Max: regexpMaxLength})).AllowNil(),
		entry.Validates("paths", entry.ArrayOfStrings(), rulesPaths).If(func(n *entry.Node) bool { return n.Has("paths") }),
		entry.Validates("regexp", regexpSkip).If(regexpChecked),
	},
}
