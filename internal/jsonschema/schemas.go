// Upstream: lib/gitlab/ci/config/entry/schemas/imageable/executor_opts.json
// Upstream: lib/gitlab/ci/config/entry/schemas/kubernetes/dashboard.json
// Upstream: lib/gitlab/ci/config/entry/schemas/kubernetes/managed_resources.json
// Upstream: app/validators/json_schemas/ci_job_definition_run_steps.json

package jsonschema

import (
	"embed"
	"fmt"
)

// The schema files under schemas/ are verbatim copies of GitLab's, at the
// commit of gitlab-pin.yaml (e550935b1397d0dc9aac49ed0f18e585e5732e27),
// under GitLab's MIT licence; none comes from ee/. Each is named after
// GitLab's `filename:` option; its upstream path is in the header above and
// in docs/upstream-map.yaml, whose check compares the bytes with the pinned
// checkout.
//
//go:embed schemas/*.json
var files embed.FS

// Filenames are the vendored schemas, by GitLab's `filename:` option.
var Filenames = []string{"executor_opts", "dashboard", "managed_resources", "ci_job_definition_run_steps"}

// loaded holds every vendored schema, loaded once at start-up: a schema the
// port cannot load stops the program (and every test) at once.
var loaded = func() map[string]*Schema {
	m := map[string]*Schema{}
	for _, name := range Filenames {
		s, err := LoadFile(name)
		if err != nil {
			panic(err)
		}
		m[name] = s
	}
	return m
}()

// Get returns the vendored schema GitLab loads for `filename:`; it panics on
// a name that is not vendored.
func Get(filename string) *Schema {
	s, ok := loaded[filename]
	if !ok {
		panic("jsonschema: no vendored schema " + filename)
	}
	return s
}

// LoadFile loads a vendored schema by GitLab's `filename:`.
func LoadFile(filename string) (*Schema, error) {
	data, err := files.ReadFile("schemas/" + filename + ".json")
	if err != nil {
		return nil, fmt.Errorf("jsonschema: no vendored schema %q", filename)
	}
	s, err := Load(data)
	if err != nil {
		return nil, fmt.Errorf("jsonschema: %s.json: %w", filename, err)
	}
	return s, nil
}
