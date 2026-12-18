// Upstream: lib/gitlab/ci/config/entry/inherit/variables.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

const inheritVariablesUpstream = "lib/gitlab/ci/config/entry/inherit/variables.rb"

// InheritVariables is Entry::Inherit::Variables, `inherit:variables`: a
// boolean or the names of the top-level variables to inherit (not checked
// against them).
var InheritVariables = &entry.Def{
	Name:     "Variables",
	Upstream: inheritVariablesUpstream,
	Strategies: []entry.Strategy{
		// BooleanStrategy < Boolean: Ruby keeps validations per class, so it has none.
		{Def: &entry.Def{Name: "BooleanStrategy", Upstream: inheritVariablesUpstream}, If: isBoolNode},
		{Def: &entry.Def{Name: "ArrayStrategy", Upstream: inheritVariablesUpstream,
			Validations: []entry.Validation{
				entry.Validates("config", entry.Type(entry.ClassArray)),
				entry.Validates("config", entry.ArrayOfStrings()),
			}}, If: isSeqNode},
	},
	Unknown: &entry.Def{Name: "UnknownStrategy", Upstream: inheritVariablesUpstream, Errors: inheritUnknownErrors},
}
