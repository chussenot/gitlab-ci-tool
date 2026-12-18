// Upstream: lib/gitlab/ci/config/entry/rules/rule/exists.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const existsUpstream = "lib/gitlab/ci/config/entry/rules/rule/exists.rb"

// Exists is Entry::Rules::Rule::Exists, a rule's `exists:`: a String, an
// Array or a blank value (SimpleExists), or a Hash (ComplexExists).
var Exists = &entry.Def{
	Name:     "Exists",
	Upstream: existsUpstream,
	Strategies: []entry.Strategy{
		{Def: SimpleExists, If: func(c *tree.Node) bool {
			return isStr(c) || isKind(c, tree.KindSeq) || entry.Blank(c)
		}},
		{Def: ComplexExists, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: &entry.Def{
		Name:     "UnknownStrategy",
		Upstream: existsUpstream,
		Errors: func(n *entry.Node) []string {
			return []string{n.Location() + " should be a string, an array of strings, or a hash"}
		},
	},
}

func noPathsLimit(n *entry.Node) bool {
	return n.Opt("disable_simple_exists_paths_limit") != nil && n.Opt("disable_simple_exists_paths_limit") != false
}

// SimpleExists is Entry::Rules::Rule::Exists::SimpleExists; its value is
// {paths: Array(config)}.
var SimpleExists = &entry.Def{
	Name:     "SimpleExists",
	Upstream: existsUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOfStrings(), rulesPaths).If(func(n *entry.Node) bool {
			return isKind(n.Config(), tree.KindSeq) && !noPathsLimit(n)
		}),
		entry.Validates("config", entry.ArrayOfStrings()).If(func(n *entry.Node) bool {
			return isKind(n.Config(), tree.KindSeq) && noPathsLimit(n)
		}),
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), false, kv{"paths", rubyArray(n, n.Config())})
	},
}

// ComplexExists is Entry::Rules::Rule::Exists::ComplexExists: {paths,
// project, ref, regexp}.
var ComplexExists = &entry.Def{
	Name:     "ComplexExists",
	Upstream: existsUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("paths", "project", "ref", "regexp")),
		entry.Validates("config", entry.OnlyOneOfKeys("paths", "regexp")),
		entry.Validates("config", entry.RequiredKeys("project")).If(func(n *entry.Node) bool { return n.HasValue("ref") }),
		entry.Validates("paths", entry.ArrayOfStrings(), rulesPaths).AllowNil(),
		entry.Validates("project", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("ref", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("regexp", entry.Type(entry.ClassString), entry.Length(entry.LengthOpts{Max: regexpMaxLength})).AllowNil(),
		entry.Validates("regexp", regexpSkip).If(regexpChecked),
	},
	Value: func(n *entry.Node) *tree.Node {
		if n.Has("paths") {
			return merged(n, n.Config(), true, kv{"paths", rubyArray(n, n.Attr("paths"))})
		}
		return merged(n, n.Config(), true)
	},
}

// rubyArray is Kernel#Array for the values `exists` takes: nil and {} give
// [], an Array itself, anything else [v].
func rubyArray(n *entry.Node, v *tree.Node) *tree.Node {
	if isKind(v, tree.KindMap) && v.Len() == 0 {
		return tree.NewSeq(nil, n.Normalized(v))
	}
	return wrap(n, v)
}
