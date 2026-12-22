// Upstream: lib/gitlab/ci/config/entry/coverage.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Coverage is Entry::Coverage, a job's `coverage:`: an RE2 regular
// expression in /.../ form. Its value is the string without its first and
// last characters (@config[1...-1]), flags included.
var Coverage = &entry.Def{
	Name:     "Coverage",
	Upstream: "lib/gitlab/ci/config/entry/coverage.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Regexp()),
	},
	Value: func(n *entry.Node) *tree.Node {
		s := tree.TextOf(n.Config(), false)
		r := []rune(s.String())
		if len(r) < 2 { // unreachable: the regexp check needs "/.../"
			return n.Config()
		}
		return s.WithText(string(r[1 : len(r)-1])).Str(n.Normalized(n.Config()))
	},
}
