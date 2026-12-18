package entry_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// loadYAML loads src as GitLab's Yaml#load! does (keys symbolised).
func loadYAML(t *testing.T, src string) *tree.Node {
	t.Helper()
	doc, diags := yamlx.LoadDocument([]byte(src), yamlx.Options{})
	if doc == nil {
		t.Fatalf("yaml %q: %v", src, diags)
	}
	return doc
}

// yamlValue loads `v: <src>` and returns v.
func yamlValue(t *testing.T, src string) *tree.Node {
	t.Helper()
	v, _ := loadYAML(t, "v: "+src).Get("v")
	return v
}

// TestValidatorsAgainstGitLab runs each validator, as `validates` of an
// ad-hoc entry at jobs:job:k, on values whose messages were recorded from
// GitLab 19.7.0: an anonymous Node class with the same `validations`, with
// ChronicDuration.raise_exceptions = true as GitLab's initializer sets it.
// GitLab gave the duration rows the same messages with
// ci_config_duration_validator_parse_once on, so they run twice.
func TestValidatorsAgainstGitLab(t *testing.T) {
	cases := []struct {
		name string
		v    entry.Validation
		yaml string
		want []string
	}{
		{"allowed_keys", entry.Validates("config", entry.AllowedKeys("a", "b")), "{a: 1}", []string{}},
		{"allowed_keys", entry.Validates("config", entry.AllowedKeys("a", "b")), "{c: 1, a: 2, d: 3}", []string{"jobs:job:k config contains unknown keys: c, d"}},
		{"allowed_keys", entry.Validates("config", entry.AllowedKeys("a", "b")), "[1]", []string{}},
		{"allowed_keys", entry.Validates("config", entry.AllowedKeys("a", "b")), "x", []string{}},
		{"allowed_keys", entry.Validates("config", entry.AllowedKeys("a", "b")), "{1: 2, '1': 3}", []string{"jobs:job:k config contains unknown keys: 1, 1"}},
		{"disallowed_keys", entry.Validates("config", entry.DisallowedKeys("a", "b")), "{b: 1, c: 2, a: 3}", []string{"jobs:job:k config contains disallowed keys: b, a"}},
		{"disallowed_keys", entry.Validates("config", entry.DisallowedKeys("a", "b")), "{c: 1}", []string{}},
		{"disallowed_keys", entry.Validates("config", entry.DisallowedKeys("a", "b")), "{a: null}", []string{"jobs:job:k config contains disallowed keys: a"}},
		{"disallowed_keys_ignore_nil", entry.Validates("config", entry.DisallowedKeysIgnoringNil("a", "b").WithMessage("key may not be used with `rules`")), "{a: null, b: 1}", []string{"jobs:job:k config key may not be used with `rules`: b"}},
		{"disallowed_keys_ignore_nil", entry.Validates("config", entry.DisallowedKeysIgnoringNil("a", "b").WithMessage("key may not be used with `rules`")), "{a: null}", []string{}},
		{"required_keys", entry.Validates("config", entry.RequiredKeys("a", "b")), "{b: 1}", []string{"jobs:job:k config missing required keys: a"}},
		{"required_keys", entry.Validates("config", entry.RequiredKeys("a", "b")), "{}", []string{"jobs:job:k config missing required keys: a, b"}},
		{"required_keys", entry.Validates("config", entry.RequiredKeys("a", "b")), "x", []string{"jobs:job:k config missing required keys: a, b"}},
		{"required_keys", entry.Validates("config", entry.RequiredKeys("a", "b")), "{a: 1, b: 2}", []string{}},
		{"only_one_of_keys", entry.Validates("config", entry.OnlyOneOfKeys("a", "b")), "{a: 1, b: 2}", []string{"jobs:job:k config must use exactly one of these keys: a, b"}},
		{"only_one_of_keys", entry.Validates("config", entry.OnlyOneOfKeys("a", "b")), "{c: 1}", []string{"jobs:job:k config must use exactly one of these keys: a, b"}},
		{"only_one_of_keys", entry.Validates("config", entry.OnlyOneOfKeys("a", "b")), "{a: 1}", []string{}},
		{"mutually_exclusive_keys", entry.Validates("config", entry.MutuallyExclusiveKeys("a", "b", "c")), "{c: 1, x: 0, a: 2}", []string{"jobs:job:k config these keys cannot be used together: c, a"}},
		{"mutually_exclusive_keys", entry.Validates("config", entry.MutuallyExclusiveKeys("a", "b", "c")), "{a: 1}", []string{}},
		{"allowed_values", entry.Validates("config", entry.AllowedValues("x", "y")), "x", []string{}},
		{"allowed_values", entry.Validates("config", entry.AllowedValues("x", "y")), "z", []string{"jobs:job:k config unknown value: z"}},
		{"allowed_values", entry.Validates("config", entry.AllowedValues("x", "y")), "1", []string{"jobs:job:k config unknown value: 1"}},
		{"allowed_values", entry.Validates("config", entry.AllowedValues("x", "y")), "[x]", []string{"jobs:job:k config unknown value: [\"x\"]"}},
		{"allowed_values", entry.Validates("config", entry.AllowedValues("x", "y")), ":x", []string{}},
		{"allowed_values", entry.Validates("config", entry.AllowedValues("x", "y")), "{a: 1}", []string{"jobs:job:k config unknown value: {a: 1}"}},
		{"allowed_array_values", entry.Validates("config", entry.AllowedArrayValues("x", "y")), "[x, z, w, z]", []string{"jobs:job:k config contains unknown values: z, w, z"}},
		{"allowed_array_values", entry.Validates("config", entry.AllowedArrayValues("x", "y")), "x", []string{}},
		{"allowed_array_values", entry.Validates("config", entry.AllowedArrayValues("x", "y")), "[x]", []string{}},
		{"allowed_array_values", entry.Validates("config", entry.AllowedArrayValues("x", "y")), "[[z, w]]", []string{"jobs:job:k config contains unknown values: z, w"}},
		{"array_of_strings", entry.Validates("config", entry.ArrayOfStrings()), "[a, 1]", []string{"jobs:job:k config should be an array of strings"}},
		{"array_of_strings", entry.Validates("config", entry.ArrayOfStrings()), "a", []string{"jobs:job:k config should be an array of strings"}},
		{"array_of_strings", entry.Validates("config", entry.ArrayOfStrings()), "[]", []string{}},
		{"array_of_strings_with", entry.Validates("config", entry.ArrayOfStringsMatching(regexp.MustCompile(`\A[a-z]+\z`))), "[ab, cD]", []string{"jobs:job:k config contains elements that do not match the format"}},
		{"array_of_strings_with", entry.Validates("config", entry.ArrayOfStringsMatching(regexp.MustCompile(`\A[a-z]+\z`))), "[ab]", []string{}},
		{"array_of_strings_with", entry.Validates("config", entry.ArrayOfStringsMatching(regexp.MustCompile(`\A[a-z]+\z`))), "[1]", []string{"jobs:job:k config should be an array of strings"}},
		{"array_of_hashes", entry.Validates("config", entry.ArrayOfHashes()), "[{a: 1}]", []string{}},
		{"array_of_hashes", entry.Validates("config", entry.ArrayOfHashes()), "[{a: 1}, 1]", []string{"jobs:job:k config should be an array of hashes"}},
		{"array_of_hashes", entry.Validates("config", entry.ArrayOfHashes()), "{}", []string{"jobs:job:k config should be an array of hashes"}},
		{"nested_array_of_hashes_or_arrays", entry.Validates("config", entry.NestedArrayOfHashesOrArrays(2)), "[{a: 1}, [{b: 1}]]", []string{}},
		{"nested_array_of_hashes_or_arrays", entry.Validates("config", entry.NestedArrayOfHashesOrArrays(2)), "[[[{a: 1}]]]", []string{"jobs:job:k config should be an array containing hashes and arrays of hashes"}},
		{"nested_array_of_hashes_or_arrays", entry.Validates("config", entry.NestedArrayOfHashesOrArrays(2)), "[1]", []string{"jobs:job:k config should be an array containing hashes and arrays of hashes"}},
		{"nested_array_of_hashes_or_arrays", entry.Validates("config", entry.NestedArrayOfHashesOrArrays(2)), "{}", []string{"jobs:job:k config should be an array containing hashes and arrays of hashes"}},
		{"array_or_string", entry.Validates("config", entry.ArrayOrString()), "[1]", []string{}},
		{"array_or_string", entry.Validates("config", entry.ArrayOrString()), "a", []string{}},
		{"array_or_string", entry.Validates("config", entry.ArrayOrString()), ":a", []string{"jobs:job:k config should be an array or a string"}},
		{"array_or_string", entry.Validates("config", entry.ArrayOrString()), "1", []string{"jobs:job:k config should be an array or a string"}},
		{"boolean", entry.Validates("config", entry.Boolean()), "true", []string{}},
		{"boolean", entry.Validates("config", entry.Boolean()), "1", []string{"jobs:job:k config should be a boolean value"}},
		{"boolean", entry.Validates("config", entry.Boolean()), "'true'", []string{"jobs:job:k config should be a boolean value"}},
		{"hash_or_string", entry.Validates("config", entry.HashOrString()), "{}", []string{}},
		{"hash_or_string", entry.Validates("config", entry.HashOrString()), "a", []string{}},
		{"hash_or_string", entry.Validates("config", entry.HashOrString()), "1", []string{"jobs:job:k config should be a hash or a string"}},
		{"hash_or_integer", entry.Validates("config", entry.HashOrInteger()), "1", []string{}},
		{"hash_or_integer", entry.Validates("config", entry.HashOrInteger()), "a", []string{"jobs:job:k config should be a hash or an integer"}},
		{"hash_or_integer", entry.Validates("config", entry.HashOrInteger()), "1.5", []string{"jobs:job:k config should be a hash or an integer"}},
		{"hash_or_boolean", entry.Validates("config", entry.HashOrBoolean()), "false", []string{}},
		{"hash_or_boolean", entry.Validates("config", entry.HashOrBoolean()), "a", []string{"jobs:job:k config should be a hash or a boolean value"}},
		{"string", entry.Validates("config", entry.String()), "a", []string{}},
		{"string", entry.Validates("config", entry.String()), ":a", []string{}},
		{"string", entry.Validates("config", entry.String()), "1", []string{"jobs:job:k config should be a string or symbol"}},
		{"key", entry.Validates("config", entry.Key()), "a/b", []string{"jobs:job:k config cannot contain the \"/\" character"}},
		{"key", entry.Validates("config", entry.Key()), "a%2Fb", []string{"jobs:job:k config cannot contain the \"/\" character"}},
		{"key", entry.Validates("config", entry.Key()), "..", []string{"jobs:job:k config cannot be \".\" or \"..\""}},
		{"key", entry.Validates("config", entry.Key()), "'%2E'", []string{"jobs:job:k config cannot be \".\" or \"..\""}},
		{"key", entry.Validates("config", entry.Key()), "1", []string{"jobs:job:k config should be a string or symbol"}},
		{"key", entry.Validates("config", entry.Key()), "a+b", []string{}},
		{"key", entry.Validates("config", entry.Key()), "'%zz'", []string{}},
		{"array_of_integers_or_integer", entry.Validates("config", entry.ArrayOfIntegersOrInteger()), "1", []string{}},
		{"array_of_integers_or_integer", entry.Validates("config", entry.ArrayOfIntegersOrInteger()), "[1, 2]", []string{}},
		{"array_of_integers_or_integer", entry.Validates("config", entry.ArrayOfIntegersOrInteger()), "[1, a]", []string{"jobs:job:k config should be an array of integers or an integer"}},
		{"array_of_integers_or_integer", entry.Validates("config", entry.ArrayOfIntegersOrInteger()), "a", []string{"jobs:job:k config should be an array of integers or an integer"}},
		{"regexp", entry.Validates("config", entry.Regexp()), "/a+/", []string{}},
		{"regexp", entry.Validates("config", entry.Regexp()), "/a(/", []string{"jobs:job:k config must be a regular expression with re2 syntax"}},
		{"regexp", entry.Validates("config", entry.Regexp()), "a", []string{"jobs:job:k config must be a regular expression with re2 syntax"}},
		{"regexp", entry.Validates("config", entry.Regexp()), "/a/i", []string{}},
		{"regexp", entry.Validates("config", entry.Regexp()), "'/(?<n>a)/'", []string{}},
		{"regexp", entry.Validates("config", entry.Regexp()), "\"x\\n/a/\"", []string{}},
		{"regexp", entry.Validates("config", entry.Regexp()), "/a/z", []string{"jobs:job:k config must be a regular expression with re2 syntax"}},
		{"regexp", entry.Validates("config", entry.Regexp()), "/a/U", []string{}},
		{"regexp", entry.Validates("config", entry.Regexp()), "1", []string{"jobs:job:k config must be a regular expression with re2 syntax"}},
		{"array_of_strings_or_regexps", entry.Validates("config", entry.ArrayOfStringsOrRegexps()), "[a, /b/]", []string{}},
		{"array_of_strings_or_regexps", entry.Validates("config", entry.ArrayOfStringsOrRegexps()), "['/b(/']", []string{"jobs:job:k config should be an array of strings or regular expressions using re2 syntax"}},
		{"array_of_strings_or_regexps", entry.Validates("config", entry.ArrayOfStringsOrRegexps()), "[1]", []string{"jobs:job:k config should be an array of strings or regular expressions using re2 syntax"}},
		{"array_of_strings_or_regexps", entry.Validates("config", entry.ArrayOfStringsOrRegexps()), "a", []string{"jobs:job:k config should be an array of strings or regular expressions using re2 syntax"}},
		{"array_of_strings_or_string", entry.Validates("config", entry.ArrayOfStringsOrString()), "a", []string{}},
		{"array_of_strings_or_string", entry.Validates("config", entry.ArrayOfStringsOrString()), "[a]", []string{}},
		{"array_of_strings_or_string", entry.Validates("config", entry.ArrayOfStringsOrString()), ":a", []string{}},
		{"array_of_strings_or_string", entry.Validates("config", entry.ArrayOfStringsOrString()), "[1]", []string{"jobs:job:k config should be an array of strings or a string"}},
		{"array_of_strings_or_string", entry.Validates("config", entry.ArrayOfStringsOrString()), "1", []string{"jobs:job:k config should be an array of strings or a string"}},
		{"string_or_nested_array_of_strings", entry.Validates("config", entry.StringOrNestedArrayOfStrings(2)), "a", []string{}},
		{"string_or_nested_array_of_strings", entry.Validates("config", entry.StringOrNestedArrayOfStrings(2)), "[a, [b, [c]]]", []string{"jobs:job:k config should be a string or a nested array of strings up to 2 levels deep"}},
		{"string_or_nested_array_of_strings", entry.Validates("config", entry.StringOrNestedArrayOfStrings(2)), "[a, [b, [c, [d]]]]", []string{"jobs:job:k config should be a string or a nested array of strings up to 2 levels deep"}},
		{"string_or_nested_array_of_strings", entry.Validates("config", entry.StringOrNestedArrayOfStrings(2)), "{}", []string{"jobs:job:k config should be a string or a nested array of strings up to 2 levels deep"}},
		{"nested_array_of_strings", entry.Validates("config", entry.NestedArrayOfStrings(1)), "[a, [b]]", []string{"jobs:job:k config should be an array of strings or a nested array of strings up to 1 levels deep"}},
		{"nested_array_of_strings", entry.Validates("config", entry.NestedArrayOfStrings(1)), "[a]", []string{}},
		{"nested_array_of_strings", entry.Validates("config", entry.NestedArrayOfStrings(1)), "a", []string{"jobs:job:k config should be an array of strings or a nested array of strings up to 1 levels deep"}},
		{"type_string", entry.Validates("config", entry.Type(entry.ClassString)), "a", []string{}},
		{"type_string", entry.Validates("config", entry.Type(entry.ClassString)), "1", []string{"jobs:job:k config should be a string"}},
		{"type_string", entry.Validates("config", entry.Type(entry.ClassString)), ":a", []string{"jobs:job:k config should be a string"}},
		{"type_hash", entry.Validates("config", entry.Type(entry.ClassHash)), "[]", []string{"jobs:job:k config should be a hash"}},
		{"type_hash", entry.Validates("config", entry.Type(entry.ClassHash)), "{}", []string{}},
		{"type_array", entry.Validates("config", entry.Type(entry.ClassArray)), "{}", []string{"jobs:job:k config should be an array"}},
		{"type_integer", entry.Validates("config", entry.Type(entry.ClassInteger)), "a", []string{"jobs:job:k config should be an integer"}},
		{"type_integer", entry.Validates("config", entry.Type(entry.ClassInteger)), "1.0", []string{"jobs:job:k config should be an integer"}},
		{"type_symbol", entry.Validates("config", entry.Type(entry.ClassSymbol)), "a", []string{"jobs:job:k config should be a symbol"}},
		{"type_symbol", entry.Validates("config", entry.Type(entry.ClassSymbol)), ":a", []string{}},
		{"type_message", entry.Validates("config", entry.Type(entry.ClassHash).WithMessage("should be a hash or nothing")), "a", []string{"jobs:job:k config should be a hash or nothing"}},
		{"variables", entry.Validates("config", entry.Variables(false, false)), "{A: 1, B: b}", []string{}},
		{"variables", entry.Validates("config", entry.Variables(false, false)), "{A: [1]}", []string{"jobs:job:k config should be a hash of key value pairs"}},
		{"variables", entry.Validates("config", entry.Variables(false, false)), "{A: null}", []string{"jobs:job:k config should be a hash of key value pairs"}},
		{"variables", entry.Validates("config", entry.Variables(false, false)), "[1]", []string{"jobs:job:k config should be a hash of key value pairs"}},
		{"variables", entry.Validates("config", entry.Variables(false, false)), "{A: 1.5}", []string{"jobs:job:k config should be a hash of key value pairs"}},
		{"variables_array", entry.Validates("config", entry.Variables(true, false)), "{A: [a, 1]}", []string{}},
		{"variables_array", entry.Validates("config", entry.Variables(true, false)), "{A: null}", []string{"jobs:job:k config should be a hash of key value pairs, value can be an array"}},
		{"variables_array", entry.Validates("config", entry.Variables(true, false)), "{A: [{b: 1}]}", []string{"jobs:job:k config should be a hash of key value pairs, value can be an array"}},
		{"variables_array", entry.Validates("config", entry.Variables(true, false)), "{A: [[a]]}", []string{"jobs:job:k config should be a hash of key value pairs, value can be an array"}},
		{"variables_array_hash", entry.Validates("config", entry.Variables(true, true)), "{A: [{b: 1}], B: {c: 1}}", []string{}},
		{"variables_array_hash", entry.Validates("config", entry.Variables(true, true)), "{A: [1.5]}", []string{"jobs:job:k config should be a hash of key value pairs, value can be an array"}},
		{"alphanumeric", entry.Validates("config", entry.Alphanumeric()), "a", []string{}},
		{"alphanumeric", entry.Validates("config", entry.Alphanumeric()), "1", []string{}},
		{"alphanumeric", entry.Validates("config", entry.Alphanumeric()), "1.5", []string{"jobs:job:k config must be an alphanumeric string"}},
		{"alphanumeric", entry.Validates("config", entry.Alphanumeric()), "true", []string{"jobs:job:k config must be an alphanumeric string"}},
		{"scalar", entry.Validates("config", entry.Scalar()), "1.5", []string{}},
		{"scalar", entry.Validates("config", entry.Scalar()), "true", []string{}},
		{"scalar", entry.Validates("config", entry.Scalar()), "[1]", []string{"jobs:job:k config must be a scalar"}},
		{"scalar", entry.Validates("config", entry.Scalar()), "{}", []string{"jobs:job:k config must be a scalar"}},
		{"port_name_present_and_unique", entry.Validates("config", entry.PortNamePresentAndUnique()), "[{number: 80, name: A}, {number: 81, name: a}]", []string{"jobs:job:k config each port name must be different"}},
		{"port_name_present_and_unique", entry.Validates("config", entry.PortNamePresentAndUnique()), "[80, 81]", []string{"jobs:job:k config when there is more than one port, a unique name should be added", "jobs:job:k config each port name must be different"}},
		{"port_name_present_and_unique", entry.Validates("config", entry.PortNamePresentAndUnique()), "[80]", []string{}},
		{"port_name_present_and_unique", entry.Validates("config", entry.PortNamePresentAndUnique()), "[{number: 1, name: a}, {number: 2, name: b}]", []string{}},
		{"port_unique", entry.Validates("config", entry.PortUnique()), "[80, {number: 80}]", []string{"jobs:job:k config each port number can only be referenced once"}},
		{"port_unique", entry.Validates("config", entry.PortUnique()), "[80, 81]", []string{}},
		{"port_unique", entry.Validates("config", entry.PortUnique()), "[{number: 1}, {name: x}, {name: y}]", []string{"jobs:job:k config each port number can only be referenced once"}},
		{"job_port_unique", entry.Validates("config", entry.JobPortUnique()), "{image: {ports: [80]}, services: [{ports: [80]}]}", []string{"jobs:job:k config each port number can only be referenced once"}},
		{"job_port_unique", entry.Validates("config", entry.JobPortUnique()), "{image: {ports: [80]}, services: [{ports: [81]}, x]}", []string{}},
		{"job_port_unique", entry.Validates("config", entry.JobPortUnique()), "{image: x}", []string{}},
		{"services_with_ports_alias_unique", entry.Validates("config", entry.ServicesWithPortsAliasUnique()), "[{ports: [1], alias: a}, {ports: [2], alias: a}]", []string{"jobs:job:k config alias must be unique in services with ports"}},
		{"services_with_ports_alias_unique", entry.Validates("config", entry.ServicesWithPortsAliasUnique()), "[{ports: [1]}, {ports: [2]}]", []string{"jobs:job:k config alias must be unique in services with ports"}},
		{"services_with_ports_alias_unique", entry.Validates("config", entry.ServicesWithPortsAliasUnique()), "[{alias: a}, {alias: a}]", []string{}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{remote: x, cache: true}", []string{}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{local: x, cache: true}", []string{"jobs:job:k config cache can only be specified for remote includes"}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{remote: x, cache: 1}", []string{"jobs:job:k config cache must be a boolean or a duration string"}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{remote: x, cache: bogus}", []string{"jobs:job:k config cache contains an invalid duration"}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{remote: x, cache: 30s}", []string{"jobs:job:k config cache duration must be at least 1 minute"}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{remote: x, cache: 1h}", []string{}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{remote: x, cache: false}", []string{}},
		{"include_cache", entry.Validates("cache", entry.IncludeCache()), "{local: x, cache: 2s}", []string{"jobs:job:k config cache can only be specified for remote includes", "jobs:job:k config cache duration must be at least 1 minute"}},
		{"duration", entry.Validates("config", entry.Duration(entry.DurationOpts{})), "1h", []string{}},
		{"duration", entry.Validates("config", entry.Duration(entry.DurationOpts{})), "'0'", []string{"jobs:job:k config should be a duration"}},
		{"duration", entry.Validates("config", entry.Duration(entry.DurationOpts{})), "bogus", []string{"jobs:job:k config should be a duration"}},
		{"duration", entry.Validates("config", entry.Duration(entry.DurationOpts{})), "1", []string{"jobs:job:k config should be a duration"}},
		{"duration", entry.Validates("config", entry.Duration(entry.DurationOpts{})), "never", []string{"jobs:job:k config should be a duration"}},
		{"duration_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Limit: "1 day"})), "2 days", []string{"jobs:job:k config should not exceed the limit"}},
		{"duration_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Limit: "1 day"})), "1 day", []string{}},
		{"duration_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Limit: "1 day"})), "bogus", []string{"jobs:job:k config should be a duration", "jobs:job:k config should not exceed the limit"}},
		{"duration_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Limit: "1 day"})), "1", []string{"jobs:job:k config should be a duration", "jobs:job:k config should not exceed the limit"}},
		{"duration_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Limit: "1 day"})), "23h", []string{}},
		{"duration_parser", entry.Validates("config", entry.Duration(entry.DurationOpts{Parser: true})), "never", []string{}},
		{"duration_parser", entry.Validates("config", entry.Duration(entry.DurationOpts{Parser: true})), "NEVER", []string{}},
		{"duration_parser", entry.Validates("config", entry.Duration(entry.DurationOpts{Parser: true})), "bogus", []string{"jobs:job:k config should be a duration"}},
		{"duration_parser", entry.Validates("config", entry.Duration(entry.DurationOpts{Parser: true})), "1 week", []string{}},
		{"duration_parser_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Parser: true, Limit: "1 day"})), "never", []string{"jobs:job:k config should not exceed the limit"}},
		{"duration_parser_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Parser: true, Limit: "1 day"})), "2h", []string{}},
		{"duration_parser_limit", entry.Validates("config", entry.Duration(entry.DurationOpts{Parser: true, Limit: "1 day"})), "2d", []string{"jobs:job:k config should not exceed the limit"}},
		{"duration_variable", entry.Validates("config", entry.Duration(entry.DurationOpts{Variable: true})), "$X", []string{}},
		{"duration_variable", entry.Validates("config", entry.Duration(entry.DurationOpts{Variable: true})), "${X}h", []string{}},
		{"duration_variable", entry.Validates("config", entry.Duration(entry.DurationOpts{Variable: true})), "'%X%'", []string{}},
		{"duration_variable", entry.Validates("config", entry.Duration(entry.DurationOpts{Variable: true})), "bogus", []string{"jobs:job:k config should be a duration"}},
		{"duration_variable", entry.Validates("config", entry.Duration(entry.DurationOpts{Variable: true})), "$1", []string{"jobs:job:k config should be a duration"}},
		{"presence", entry.Validates("config", entry.Presence()), "''", []string{"jobs:job:k config can't be blank"}},
		{"presence", entry.Validates("config", entry.Presence()), "' '", []string{"jobs:job:k config can't be blank"}},
		{"presence", entry.Validates("config", entry.Presence()), "[]", []string{"jobs:job:k config can't be blank"}},
		{"presence", entry.Validates("config", entry.Presence()), "a", []string{}},
		{"presence", entry.Validates("config", entry.Presence()), "false", []string{"jobs:job:k config can't be blank"}},
		{"presence", entry.Validates("config", entry.Presence()), "0", []string{}},
		{"presence", entry.Validates("config", entry.Presence()), "{}", []string{"jobs:job:k config can't be blank"}},
		{"presence_attr", entry.Validates("name", entry.Presence()), "{}", []string{"jobs:job:k name can't be blank"}},
		{"presence_attr", entry.Validates("name", entry.Presence()), "{name: a}", []string{}},
		{"absence", entry.Validates("config", entry.Absence().WithMessage("can only be used within a `pages` job")), "a", []string{"jobs:job:k config can only be used within a `pages` job"}},
		{"absence", entry.Validates("config", entry.Absence().WithMessage("can only be used within a `pages` job")), "''", []string{}},
		{"inclusion", entry.Validates("config", entry.Inclusion("a", "b")), "a", []string{}},
		{"inclusion", entry.Validates("config", entry.Inclusion("a", "b")), "c", []string{"jobs:job:k config is not included in the list"}},
		{"inclusion", entry.Validates("config", entry.Inclusion("a", "b")), "[a, b]", []string{}},
		{"inclusion", entry.Validates("config", entry.Inclusion("a", "b")), "[a, c]", []string{"jobs:job:k config is not included in the list"}},
		{"inclusion", entry.Validates("config", entry.Inclusion("a", "b")), "[]", []string{}},
		{"inclusion", entry.Validates("config", entry.Inclusion("a", "b")), ":a", []string{"jobs:job:k config is not included in the list"}},
		{"inclusion_message", entry.Validates("config", entry.Inclusion("http", "https").WithMessage("should be http or https")), "ftp", []string{"jobs:job:k config should be http or https"}},
		{"format", entry.Validates("config", entry.Format(regexp.MustCompile(`\A\d+\z`))), "'12'", []string{}},
		{"format", entry.Validates("config", entry.Format(regexp.MustCompile(`\A\d+\z`))), "1a", []string{"jobs:job:k config is invalid"}},
		{"format", entry.Validates("config", entry.Format(regexp.MustCompile(`\A\d+\z`))), "12", []string{}},
		{"length_max", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 3})), "abcd", []string{"jobs:job:k config is too long (maximum is 3 characters)"}},
		{"length_max", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 3})), "[1, 2, 3, 4]", []string{"jobs:job:k config is too long (maximum is 3 characters)"}},
		{"length_max", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 3})), "abc", []string{}},
		{"length_max", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 3})), "12345", []string{"jobs:job:k config is too long (maximum is 3 characters)"}},
		{"length_max", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 3})), "{a: 1}", []string{}},
		{"length_max", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 3})), "'ééé'", []string{}},
		{"length_max_1", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 1})), "ab", []string{"jobs:job:k config is too long (maximum is 1 character)"}},
		{"length_min_message", entry.Validates("config", entry.Length(entry.LengthOpts{Min: 2, TooShort: "requires at least %{count} items"})), "[1]", []string{"jobs:job:k config requires at least 2 items"}},
		{"length_min_message", entry.Validates("config", entry.Length(entry.LengthOpts{Min: 2, TooShort: "requires at least %{count} items"})), "[1, 2]", []string{}},
		{"length_in", entry.Validates("config", entry.Length(entry.LengthOpts{Min: 1, Max: 2})), "[]", []string{"jobs:job:k config is too short (minimum is 1 character)"}},
		{"length_in", entry.Validates("config", entry.Length(entry.LengthOpts{Min: 1, Max: 2})), "[1, 2, 3]", []string{"jobs:job:k config is too long (maximum is 2 characters)"}},
		{"length_is", entry.Validates("config", entry.Length(entry.LengthOpts{Is: 2})), "a", []string{"jobs:job:k config is the wrong length (should be 2 characters)"}},
		{"length_is", entry.Validates("config", entry.Length(entry.LengthOpts{Is: 2})), "ab", []string{}},
		{"length_max_too_long", entry.Validates("config", entry.Length(entry.LengthOpts{Max: 2, TooLong: "has too many entries (maximum %{count})"})), "[1, 2, 3]", []string{"jobs:job:k config has too many entries (maximum 2)"}},
		{"length_attr_nil", entry.Validates("name", entry.Length(entry.LengthOpts{Max: 255})), "{}", []string{}},
		{"length_attr_nil_min", entry.Validates("name", entry.Length(entry.LengthOpts{Min: 1})), "{}", []string{"jobs:job:k name is too short (minimum is 1 character)"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "1", []string{}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "3", []string{"jobs:job:k config must be less than or equal to 2"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "-1", []string{"jobs:job:k config must be greater than or equal to 0"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "'2'", []string{}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "1.5", []string{"jobs:job:k config must be an integer"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "a", []string{"jobs:job:k config is not a number"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "true", []string{"jobs:job:k config is not a number"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "'1.5'", []string{"jobs:job:k config must be an integer"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "' 2 '", []string{"jobs:job:k config must be an integer"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "'0x1'", []string{"jobs:job:k config is not a number"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "[1]", []string{"jobs:job:k config is not a number"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "2.0", []string{"jobs:job:k config must be an integer"}},
		{"numericality_retry", entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))), "'1_0'", []string{"jobs:job:k config must be an integer"}},
		{"numericality_range", entry.Validates("config", entry.Numericality(false, entry.LessThan(3), entry.GreaterThan(1))), "1.5", []string{}},
		{"numericality_range", entry.Validates("config", entry.Numericality(false, entry.LessThan(3), entry.GreaterThan(1))), "3.5", []string{"jobs:job:k config must be less than 3"}},
		{"numericality_range", entry.Validates("config", entry.Numericality(false, entry.LessThan(3), entry.GreaterThan(1))), "'2.5'", []string{}},
		{"numericality_range", entry.Validates("config", entry.Numericality(false, entry.LessThan(3), entry.GreaterThan(1))), "1", []string{"jobs:job:k config must be greater than 1"}},
		{"numericality_range", entry.Validates("config", entry.Numericality(false, entry.LessThan(3), entry.GreaterThan(1))), "'1e1'", []string{"jobs:job:k config must be less than 3"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'.5'", []string{}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'1.'", []string{}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'1e'", []string{"jobs:job:k config is not a number"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'0b1'", []string{"jobs:job:k config is not a number"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'1__0'", []string{"jobs:job:k config is not a number"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'_1'", []string{"jobs:job:k config is not a number"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "' 1'", []string{}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "\"1\\n\"", []string{}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'+1'", []string{}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'-.5'", []string{}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'1e400'", []string{"jobs:job:k config must be less than 3"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'Infinity'", []string{"jobs:job:k config is not a number"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'NaN'", []string{"jobs:job:k config is not a number"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'0o7'", []string{"jobs:job:k config is not a number"}},
		{"numericality_kernel_float", entry.Validates("config", entry.Numericality(false, entry.LessThan(3))), "'07'", []string{"jobs:job:k config must be less than 3"}},
		{"humanize_id", entry.Validates("foo_id", entry.Type(entry.ClassString)), "{foo_id: 1}", []string{"jobs:job:k foo should be a string"}},
		{"humanize_underscore", entry.Validates("allow_failure", entry.HashOrBoolean()), "{allow_failure: 1}", []string{"jobs:job:k allow failure should be a hash or a boolean value"}},
		{"allow_nil", entry.Validates("name", entry.Type(entry.ClassString)).AllowNil(), "{}", []string{}},
		{"allow_nil", entry.Validates("name", entry.Type(entry.ClassString)).AllowNil(), "{name: null}", []string{}},
		{"allow_nil", entry.Validates("name", entry.Type(entry.ClassString)).AllowNil(), "{name: 1}", []string{"jobs:job:k name should be a string"}},
		{"allow_blank", entry.Validates("name", entry.Type(entry.ClassString), entry.Format(regexp.MustCompile(`\Aa`))).AllowBlank(), "{name: ''}", []string{}},
		{"allow_blank", entry.Validates("name", entry.Type(entry.ClassString), entry.Format(regexp.MustCompile(`\Aa`))).AllowBlank(), "{name: 1}", []string{"jobs:job:k name should be a string", "jobs:job:k name is invalid"}},
		{"allow_blank", entry.Validates("name", entry.Type(entry.ClassString), entry.Format(regexp.MustCompile(`\Aa`))).AllowBlank(), "{name: b}", []string{"jobs:job:k name is invalid"}},
		{"each_attrs", entry.ValidatesEach([]string{"a", "b"}, entry.Type(entry.ClassString), entry.Presence()), "{a: 1}", []string{"jobs:job:k a should be a string", "jobs:job:k b should be a string", "jobs:job:k b can't be blank"}},
	}
	// Recorded under Ruby 3.4.13; TestValidatorsRuby33 has the rows Ruby 3.3 answers otherwise.
	ruby34, _ := gitlabversion.DefaultProfile().WithSetting(gitlabversion.SettingRuby, "3.4.13")
	parseOnce := ruby34.WithFeatureFlag("ci_config_duration_validator_parse_once", true)
	for _, c := range cases {
		profiles := []gitlabversion.Profile{ruby34}
		if strings.HasPrefix(c.name, "duration") {
			profiles = append(profiles, parseOnce)
		}
		for _, prof := range profiles {
			def := &entry.Def{Name: "Probe", Validations: []entry.Validation{c.v}}
			o := entry.Options{Profile: prof, Ancestors: []string{"jobs", "job"}, Key: "k"}
			res := entry.Run(def, yamlValue(t, c.yaml), o)
			if got := res.Messages(); !slices.Equal(got, c.want) {
				t.Errorf("%s %s (%v):\n got %q\nwant %q", c.name, c.yaml, prof.FeatureFlags, got, c.want)
			}
			if !res.Complete() {
				t.Errorf("%s %s: unexpected TOOL %v", c.name, c.yaml, res.Tools)
			}
		}
	}
}

// The validator rows whose answer differs under Ruby 3.3.14, the default
// profile's (ADR-0011): Kernel#Float wants a digit after the point, and a Hash
// is inspected {:a=>1}. Checked with Ruby 3.3.14 (`Float("1.")` raises,
// `{a: 1}.to_s`).
func TestValidatorsRuby33(t *testing.T) {
	num := entry.Validates("config", entry.Numericality(false, entry.LessThan(3)))
	for _, c := range []struct {
		v    entry.Validation
		yaml string
		want []string
	}{
		{num, "'1.'", []string{"jobs:job:k config is not a number"}},
		{num, "'1.e5'", []string{"jobs:job:k config is not a number"}},
		{num, "'.5'", []string{}},
		{num, "'-1.5e1'", []string{}},
		{entry.Validates("config", entry.AllowedValues("x", "y")), "{a: 1, b: [{c: 1}]}", []string{"jobs:job:k config unknown value: {:a=>1, :b=>[{:c=>1}]}"}},
	} {
		def := &entry.Def{Name: "Probe", Validations: []entry.Validation{c.v}}
		o := entry.Options{Profile: gitlabversion.DefaultProfile(), Ancestors: []string{"jobs", "job"}, Key: "k"}
		if got := entry.Run(def, yamlValue(t, c.yaml), o).Messages(); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.yaml, got, c.want)
		}
	}
}
