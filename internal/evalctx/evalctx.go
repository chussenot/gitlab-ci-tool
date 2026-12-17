// Package evalctx defines the evaluation context: everything outside the YAML
// that GitLab consults while composing a configuration. It is layer L0.
//
// Slice 1 (local composition) needs only the Profile, a variable list and the
// project/ref/SHA strings. The context grows in slice 5 (variables from all
// scopes, predefined variables, rules evaluation inputs); fields are added, not
// reshaped.
package evalctx

import "github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"

// Variable is one name/value pair. Order is significant: the list is ordered
// (lowest precedence first) so slice 5 can attach scope and precedence.
type Variable struct {
	Name  string
	Value string
}

// Context is the input environment of one composition run.
type Context struct {
	// Profile is the pinned GitLab limits, settings and feature flags.
	Profile gitlabversion.Profile
	// Variables is an ordered placeholder for the variable set (slice 5).
	Variables []Variable
	// Project is the project path, e.g. "group/project"; empty when unknown.
	Project string
	// Ref is the branch or tag name; empty when unknown.
	Ref string
	// SHA is the commit the configuration is read at; empty when unknown.
	SHA string
}

// New returns a Context with the default profile and no project data.
func New() Context {
	return Context{Profile: gitlabversion.DefaultProfile()}
}
