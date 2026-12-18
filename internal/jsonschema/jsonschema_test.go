package jsonschema

import (
	"slices"
	"strings"
	"testing"
)

// TestVendoredSchemasLoad loads every vendored schema: a GitLab bump that
// makes one use a keyword the port lacks fails here.
func TestVendoredSchemasLoad(t *testing.T) {
	for _, name := range Filenames {
		if _, err := LoadFile(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUnportedFailsAtLoad(t *testing.T) {
	for _, doc := range []string{
		`{"type": "string", "enum": ["a"]}`,
		`{"properties": {"a": {"format": "uri"}}}`,
		`{"$schema": "http://json-schema.org/draft-07/schema#", "$ref": "#/definitions/a", "definitions": {"a": {}}}`,
		`{"$ref": "https://example.com/s"}`,
		`{"$ref": "#/definitions/missing"}`,
		`{"$schema": "http://json-schema.org/draft-04/schema#"}`,
		`{"type": "decimal"}`,
		`{"pattern": "^a.b$"}`,
		`{"definitions": {"a": {"anyOf": []}}}`,
		`{"items": [{}]}`,
	} {
		if _, err := Load([]byte(doc)); err == nil {
			t.Errorf("Load(%s): no error", doc)
		}
	}
	_, err := Load([]byte(`{"type": "string", "enum": ["a"]}`))
	if err == nil || !strings.Contains(err.Error(), `"enum"`) {
		t.Errorf("error does not name the keyword: %v", err)
	}
}

func obj(kv ...any) *Object {
	o := &Object{}
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// TestMessages checks recorded json_schemer answers (ADR-0012), the run
// schema's oneOf walk among them; the corpus fixtures check them end to end.
func TestMessages(t *testing.T) {
	for _, tc := range []struct {
		schema string
		in     any
		want   []string
	}{
		{"executor_opts", obj("docker", obj("user", Integer("6"), "platform", Integer("5"))), []string{
			"value at `/docker/platform` is not a string",
			"value at `/docker/user` is not a string",
		}},
		{"executor_opts", obj("kubernetes", obj("user", []any{Integer("1")})), []string{
			`value at ` + "`/kubernetes/user`" + ` is not one of the types: ["string", "integer"]`,
		}},
		{"executor_opts", obj("kubernetes", obj("user", 1.0)), nil},
		{"executor_opts", obj("docker", obj("a/b~", true)), []string{
			"object property at `/docker/a~1b~0` is a disallowed additional property",
		}},
		{"dashboard", obj("flux_resource_path", "p"), []string{"object at root is missing required properties: namespace"}},
		{"run_steps", []any{Integer("5")}, []string{
			"value at `/0` matches `not` schema",
			"value at `/0` matches `not` schema",
			"value at `/0` is not an object",
			"value at `/0` is not an object",
		}},
		{"run_steps", []any{obj("name", "1a", "script", "echo")}, []string{
			"object at `/0` is missing required properties: step",
			"object at `/0` is missing required properties: func",
			"string at `/0/name` does not match pattern: ^[a-zA-Z_][a-zA-Z0-9_]*$",
			"object property at `/0/script` is a disallowed additional property",
			"string at `/0/name` does not match pattern: ^[a-zA-Z_][a-zA-Z0-9_]*$",
		}},
		{"run_steps", []any{obj("name", "a\n1", "script", "x")}, nil}, // ^ and $ are Ruby line anchors
		{"run_steps", []any{}, nil},
	} {
		name := tc.schema
		if name == "run_steps" {
			name = "ci_job_definition_run_steps"
		}
		var got []string
		for _, e := range Get(name).Validate(tc.in) {
			got = append(got, e.Message)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s %v:\n got %q\nwant %q", tc.schema, tc.in, got, tc.want)
		}
	}
}

func TestOneOfWithTwoMatchesIsFlagged(t *testing.T) {
	s, err := Load([]byte(`{"oneOf": [{"type": "string"}, {"minLength": 1}]}`))
	if err != nil {
		t.Fatal(err)
	}
	errs := s.Validate("a")
	if len(errs) != 1 || errs[0].Keyword != "oneOf" || errs[0].Message != "value at root does not match exactly one `oneOf` schema" {
		t.Errorf("got %+v", errs)
	}
}
