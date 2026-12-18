// Upstream: lib/gitlab/config/entry/boolean.rb
// Upstream: lib/gitlab/config/entry/array_of_strings.rb

package entry

// The generic entry classes of lib/gitlab/config/entry/.

// BooleanEntry is Gitlab::Config::Entry::Boolean.
var BooleanEntry = &Def{
	Name:        "Boolean",
	Upstream:    "lib/gitlab/config/entry/boolean.rb",
	Validations: []Validation{Validates("config", Boolean())},
}

// ArrayOfStringsEntry is Gitlab::Config::Entry::ArrayOfStrings.
var ArrayOfStringsEntry = &Def{
	Name:        "ArrayOfStrings",
	Upstream:    "lib/gitlab/config/entry/array_of_strings.rb",
	Validations: []Validation{Validates("config", ArrayOfStrings())},
}

// Unsupported is the class of a keyword the tool does not implement: a node
// built from a value reports one TOOL diagnostic for feature (a
// compatibility-matrix id) at its position and nothing else. It counts as
// defined, it is valid, and it is left out of its parent's value: the tool
// does not guess what GitLab would report or compose. Reading it through V
// makes the messages of that validation uncertain.
func Unsupported(feature string) *Def {
	return &Def{Name: "Unsupported", unsupported: feature}
}
