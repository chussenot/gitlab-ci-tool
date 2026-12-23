// Upstream: lib/gitlab/ci/config/entry/rules/rule/changes.rb

package keyword

import (
	"errors"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/onigmo"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const changesUpstream = "lib/gitlab/ci/config/entry/rules/rule/changes.rb"

// regexpMaxLength is Gitlab::Ci::Build::Rules::Rule::Clause::REGEXP_MAX_LENGTH.
const regexpMaxLength = 255

// rulesPaths is the 50 paths `changes` and `exists` accept.
var rulesPaths = entry.Length(rulesPathsLimit)

var rulesPathsLimit = entry.LengthOpts{Max: 50, TooLong: "has too many entries (maximum %{count})"}

// regexpValid is regexp_is_valid, the compilation of a String short enough.
// The patterns the tool evaluates (rubycompat/onigmo) are all valid, and those
// GitLab refuses on their text are not; any other is not checked.
func regexpValid(v *entry.V) {
	r := v.Attr("regexp")
	if !isStr(r) {
		return
	}
	text := tree.TextOf(r, false)
	if text.Len() > regexpMaxLength {
		return
	}
	what := "a non-ASCII !!binary string"
	if !text.IsBinary() {
		_, err := onigmo.Compile(text.String())
		if err == nil {
			return
		}
		var invalid *onigmo.InvalidError
		if errors.As(err, &invalid) {
			v.Add("regexp", "is invalid: "+invalid.Message)
			return
		}
		what = err.Error()
	}
	v.Check("regexp", entry.Skip("rules.regexp", "the Ruby regular expression: "+what))
}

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

// complexPaths is the length option of ComplexChanges' paths, with `allow_nil: false` (changes.rb:47-51).
func complexPaths() entry.Check {
	o := rulesPathsLimit
	o.NilTooLong = true
	return entry.Length(o)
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
		entry.Validates("paths", entry.ArrayOfStrings(), complexPaths()).If(func(n *entry.Node) bool { return n.Has("paths") }),
		entry.Validate(regexpValid),
	},
}
