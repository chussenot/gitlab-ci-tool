// Upstream: app/models/concerns/ci/maskable.rb
// Upstream: app/models/project.rb

// Package evalctx defines the evaluation context: everything outside the YAML
// that GitLab consults while composing a configuration. It is layer L0.
//
// The facts come from the `--context` file (Parse), never from the
// environment: the configuration variables (GitLab's config_variables, what
// include locations and include:rules read), the pipeline inputs, the project
// and the push's changed paths. The context grows in slice 5; fields are
// added, not reshaped.
package evalctx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
)

// Schema is the `schema` a context file must declare.
const Schema = "gitlab-ci-tool/context/v1"

// DefaultServerFQDN is the server name when the context gives none.
const DefaultServerFQDN = "gitlab.com"

// Variable is one configuration variable. Order is significant: the list is
// ordered lowest precedence first, a later entry of the same name winning.
type Variable struct {
	Name  string
	Value string
	// Masked values are replaced in GitLab's messages (MaskSecret).
	Masked bool
	// File marks a file variable; Value is then the file's content.
	File bool
}

// Context is the input environment of one composition run.
type Context struct {
	// Profile is the pinned GitLab limits, settings and feature flags.
	Profile gitlabversion.Profile
	// Variables are the configuration variables, lowest precedence first;
	// Parse puts the CI_SERVER_FQDN a given server_fqdn determines before them.
	Variables []Variable
	// Inputs are the pipeline inputs given to the entry's header in pipeline
	// mode: the JSON object as written (its key order and number literals
	// matter), nil when none.
	Inputs json.RawMessage
	// Project is the project path, e.g. "group/project"; empty when unknown.
	Project string
	// Ref is the branch or tag name; empty when unknown.
	Ref string
	// SHA is the commit the configuration is read at; empty when unknown.
	SHA string
	// ServerFQDN is the instance's host (with a non-default port and relative
	// URL root); DefaultServerFQDN when the context gives none.
	ServerFQDN string
	// ChangedPaths are the pipeline's changed files. Nil means GitLab has no
	// diff information; an empty, non-nil slice means nothing changed.
	ChangedPaths []string
}

// New returns a Context with the default profile and no project data.
func New() Context {
	return Context{Profile: gitlabversion.DefaultProfile(), ServerFQDN: DefaultServerFQDN}
}

// maskable is Ci::Maskable::REGEX (app/models/concerns/ci/maskable.rb), what
// GitLab requires of a masked variable that is expanded, as every context
// variable is: a shorter value, or one outside the alphabet, could not be
// masked in every form it takes in an output.
var maskable = regexp.MustCompile(`\A[a-zA-Z0-9_+=/@:.~-]{8,}\z`)

// file is the JSON form of a context file (evaluation-context spec).
type file struct {
	Schema    *string `json:"schema"`
	Variables []struct {
		Key    *string `json:"key"`
		Value  *string `json:"value"`
		Masked bool    `json:"masked"`
		File   bool    `json:"file"`
	} `json:"variables"`
	Inputs  json.RawMessage `json:"inputs"`
	Project *struct {
		FullPath string `json:"full_path"`
		SHA      string `json:"sha"`
	} `json:"project"`
	ServerFQDN   *string   `json:"server_fqdn"`
	ChangedPaths *[]string `json:"changed_paths"`
}

// Parse reads a context file into a Context with the default profile. A file
// that is not one JSON object, has another schema, or holds a field the spec
// does not define is an error naming the field.
func Parse(data []byte) (Context, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f file
	if err := dec.Decode(&f); err != nil {
		return Context{}, err
	}
	if dec.More() {
		return Context{}, errors.New("more than one JSON value")
	}
	if f.Schema == nil || *f.Schema != Schema {
		return Context{}, fmt.Errorf("field \"schema\": want %q", Schema)
	}
	c := New()
	// predefined_ci_server_variables: CI_SERVER_FQDN is the setting itself, and
	// first, so that a variable of the file wins. The default server name is a
	// guess, not a fact of the file: it sets nothing.
	if f.ServerFQDN != nil && *f.ServerFQDN != "" {
		c.Variables = append(c.Variables, Variable{Name: "CI_SERVER_FQDN", Value: *f.ServerFQDN})
	}
	for i, v := range f.Variables {
		if v.Key == nil || v.Value == nil {
			return Context{}, fmt.Errorf("field \"variables[%d]\": want a string key and value", i)
		}
		if v.Masked && !maskable.MatchString(*v.Value) {
			return Context{}, fmt.Errorf("field \"variables[%d]\": the value of %s cannot be masked: GitLab masks only a value of at least 8 characters from A-Z a-z 0-9 _ + = / @ : . ~ -", i, *v.Key)
		}
		c.Variables = append(c.Variables, Variable{Name: *v.Key, Value: *v.Value, Masked: v.Masked, File: v.File})
	}
	if t := bytes.TrimSpace(f.Inputs); len(t) > 0 && !bytes.Equal(t, []byte("null")) {
		if t[0] != '{' {
			return Context{}, errors.New(`field "inputs": want an object`)
		}
		c.Inputs = f.Inputs
	}
	if f.Project != nil {
		c.Project, c.SHA = f.Project.FullPath, f.Project.SHA
	}
	if f.ServerFQDN != nil {
		c.ServerFQDN = *f.ServerFQDN
	}
	if f.ChangedPaths != nil && *f.ChangedPaths != nil {
		c.ChangedPaths = *f.ChangedPaths
	}
	return c, nil
}
