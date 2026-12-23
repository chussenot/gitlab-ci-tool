// Upstream: lib/gitlab/config/entry/validators.rb
// Upstream: lib/gitlab/config/entry/validators/nested_array_helpers.rb
// Upstream: lib/gitlab/ci/build/duration_parser.rb
// Upstream: gems/gitlab-utils/lib/gitlab/untrusted_regexp/ruby_syntax.rb

package entry

import (
	"encoding/hex"
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/expr"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/duration"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/untrusted"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The validators of Gitlab::Config::Entry::Validators, one constructor per
// `validates` option, each with GitLab's message.

func each(fn func(p *pass, attr string, v *tree.Node)) Check { return Check{each: fn} }

// AllowedKeys is `allowed_keys: %i[...]`: keys of a Hash config, compared as
// strings, that are not listed.
func AllowedKeys(keys ...string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		var unknown []tree.RubyString // to_s before the join: an Array key keeps its brackets
		for _, k := range keysOf(v) {
			if !contains(keys, p.toS(k)) {
				unknown = append(unknown, tree.TextOf(k, p.ruby34()))
			}
		}
		if len(unknown) == 0 {
			return
		}
		s, ok := tree.Join(unknown, ", ")
		if !ok {
			p.crash(attr, mixedMessage)
			return
		}
		p.add(diag.KEYUnknownKeys, attr, "contains unknown keys: "+s.String(), v)
	})
}

// DisallowedKeys is `disallowed_keys: %i[...]` (message: replaces "contains
// disallowed keys").
func DisallowedKeys(keys ...string) Check { return disallowedKeys(false, keys) }

// DisallowedKeysIgnoringNil is `disallowed_keys: { in: ..., ignore_nil: true }`:
// keys whose value is nil do not count.
func DisallowedKeysIgnoringNil(keys ...string) Check { return disallowedKeys(true, keys) }

func disallowedKeys(ignoreNil bool, keys []string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		var present []string
		if isKind(v, tree.KindMap) {
			for k, val := range v.Map().All() {
				if (!ignoreNil || !isNil(val)) && symIn(k, keys) {
					present = append(present, p.toS(k))
				}
			}
		}
		if len(present) > 0 {
			p.add(diag.KEYDisallowedKeys, attr, p.msg("contains disallowed keys")+": "+strings.Join(present, ", "), v)
		}
	})
}

// RequiredKeys is `required_keys: %i[...]`: listed keys missing from the
// config, in the listed order.
func RequiredKeys(keys ...string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		var missing []string
		for _, k := range keys {
			if !hasSym(v, k) {
				missing = append(missing, k)
			}
		}
		if len(missing) > 0 {
			p.add(diag.KEYRequiredKeys, attr, "missing required keys: "+strings.Join(missing, ", "), v)
		}
	})
}

// OnlyOneOfKeys is `only_one_of_keys: %i[...]`.
func OnlyOneOfKeys(keys ...string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		n := 0
		for _, k := range keys {
			if hasSym(v, k) {
				n++
			}
		}
		if n != 1 {
			p.add(diag.KEYOneOfKeys, attr, "must use exactly one of these keys: "+strings.Join(keys, ", "), v)
		}
	})
}

// MutuallyExclusiveKeys is `mutually_exclusive_keys: %i[...]`: the listed keys
// present, in config order, when there are several.
func MutuallyExclusiveKeys(keys ...string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		var present []string
		for _, k := range keysOf(v) {
			if symIn(k, keys) {
				present = append(present, p.toS(k))
			}
		}
		if len(present) > 1 {
			p.add(diag.KEYExclusiveKeys, attr, "these keys cannot be used together: "+strings.Join(present, ", "), v)
		}
	})
}

// AllowedValues is `allowed_values: [...]`: the value's to_s must be listed.
func AllowedValues(values ...string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !contains(values, p.toS(v)) {
			p.add(diag.KEYUnknownValue, attr, "unknown value: "+p.toS(v), v)
		}
	})
}

// AllowedArrayValues is `allowed_array_values: [...]`: items of an Array that
// are not one of the listed Strings.
func AllowedArrayValues(values ...string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !isKind(v, tree.KindSeq) {
			return
		}
		var unknown []*tree.Node
		for _, it := range v.ItemSlice() {
			if !stringIn(it, values) {
				unknown = append(unknown, it)
			}
		}
		if len(unknown) == 0 {
			return
		}
		if s, ok := p.join(attr, unknown); ok {
			p.add(diag.KEYUnknownValue, attr, "contains unknown values: "+s, v)
		}
	})
}

// ArrayOfStrings is `array_of_strings: true`.
func ArrayOfStrings() Check { return ArrayOfStringsMatching(nil) }

// ArrayOfStringsMatching is `array_of_strings: { with: re }`: an array of
// strings whose every item matches re (message: replaces "contains elements
// that do not match the format"). re must be the Go equivalent of the Ruby
// regexp.
func ArrayOfStringsMatching(re *regexp.Regexp) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !arrayOfStrings(v) {
			p.add(diag.KEYType, attr, "should be an array of strings", v)
			return
		}
		if re == nil {
			return
		}
		for _, it := range v.ItemSlice() {
			if s, _ := it.Text(); !re.MatchString(s) {
				p.add(diag.KEYFormat, attr, p.msg("contains elements that do not match the format"), v)
				return
			}
		}
	})
}

// ArrayOfHashes is `array_of_hashes: true`.
func ArrayOfHashes() Check {
	return shape("should be an array of hashes", func(v *tree.Node) bool {
		return isKind(v, tree.KindSeq) && all(v, func(it *tree.Node) bool { return isKind(it, tree.KindMap) })
	})
}

// NestedArrayOfHashesOrArrays is `nested_array_of_hashes_or_arrays: { max_level: n }`
// (GitLab's default level is 1).
func NestedArrayOfHashesOrArrays(maxLevel int) Check {
	return shape("should be an array containing hashes and arrays of hashes", func(v *tree.Node) bool {
		return nestedArray(v, maxLevel, func(it *tree.Node) bool { return isKind(it, tree.KindMap) })
	})
}

// ArrayOrString is `array_or_string: true` (a Symbol is neither).
func ArrayOrString() Check {
	return shape("should be an array or a string", func(v *tree.Node) bool { return isKind(v, tree.KindSeq) || isString(v) })
}

// Boolean is `boolean: true`.
func Boolean() Check { return shape("should be a boolean value", isBool) }

// HashOrString is `hash_or_string: true`.
func HashOrString() Check {
	return shape("should be a hash or a string", func(v *tree.Node) bool { return isKind(v, tree.KindMap) || isString(v) })
}

// HashOrInteger is `hash_or_integer: true`.
func HashOrInteger() Check {
	return shape("should be a hash or an integer", func(v *tree.Node) bool { return isKind(v, tree.KindMap) || isKind(v, tree.KindInt) })
}

// HashOrBoolean is `hash_or_boolean: true`.
func HashOrBoolean() Check {
	return shape("should be a hash or a boolean value", func(v *tree.Node) bool { return isKind(v, tree.KindMap) || isBool(v) })
}

// String is `string: true`: a String or a Symbol.
func String() Check { return shape("should be a string or symbol", stringOrSymbol) }

// Key is `key: true`: a string or symbol that, URL-unescaped, has no "/" and
// is not "." or "..".
func Key() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !stringOrSymbol(v) {
			p.add(diag.KEYType, attr, "should be a string or symbol", v)
			return
		}
		switch path := cgiUnescape(p.toS(v)); {
		case strings.Contains(path, "/"):
			p.add(diag.KEYFormat, attr, `cannot contain the "/" character`, v)
		case path == "." || path == "..":
			p.add(diag.KEYFormat, attr, `cannot be "." or ".."`, v)
		}
	})
}

// ArrayOfIntegersOrInteger is `array_of_integers_or_integer: true`.
func ArrayOfIntegersOrInteger() Check {
	isInt := func(v *tree.Node) bool { return isKind(v, tree.KindInt) }
	return shape("should be an array of integers or an integer", func(v *tree.Node) bool {
		return isInt(v) || (isKind(v, tree.KindSeq) && all(v, isInt))
	})
}

// Regexp is `regexp: true`: a `/pattern/flags` string RE2 compiles.
func Regexp() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		switch valid, certain := validRegexp(v); {
		case !certain:
			p.n.skip(p.ctx, attr, re2Skip)
		case !valid:
			p.add(diag.KEYFormat, attr, "must be a regular expression with re2 syntax", v)
		}
	})
}

// ArrayOfStringsOrRegexps is `array_of_strings_or_regexps: true`.
func ArrayOfStringsOrRegexps() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		ok, undecided := isKind(v, tree.KindSeq), false
		for _, it := range seqItems(v) {
			if !isString(it) {
				ok = false
			} else if matchesRegexpSyntax(it) {
				valid, certain := validRegexp(it)
				ok = ok && (valid || !certain)
				undecided = undecided || !certain
			}
		}
		switch {
		case !ok:
			p.add(diag.KEYType, attr, "should be an array of strings or regular expressions using re2 syntax", v)
		case undecided:
			p.n.skip(p.ctx, attr, re2Skip)
		}
	})
}

// re2Skip is the check of a regular expression untrusted.Verdict does not decide.
var re2Skip = Skip("entry.regexp", "a regular expression whose RE2 syntax the tool cannot decide (a non-ASCII group name, more than 1000 nested groups, a very large pattern)")

// ArrayOfStringsOrString is `array_of_strings_or_string: true` (symbols count
// as strings).
func ArrayOfStringsOrString() Check {
	return shape("should be an array of strings or a string", func(v *tree.Node) bool { return arrayOfStrings(v) || stringOrSymbol(v) })
}

// StringOrNestedArrayOfStrings is `string_or_nested_array_of_strings: { max_level: n }`.
func StringOrNestedArrayOfStrings(maxLevel int) Check {
	return shape("should be a string or a nested array of strings up to "+strconv.Itoa(maxLevel)+" levels deep", func(v *tree.Node) bool {
		return stringOrSymbol(v) || nestedArray(v, maxLevel, stringOrSymbol)
	})
}

// NestedArrayOfStrings is `nested_array_of_strings: { max_level: n }`.
func NestedArrayOfStrings(maxLevel int) Check {
	return shape("should be an array of strings or a nested array of strings up to "+strconv.Itoa(maxLevel)+" levels deep", func(v *tree.Node) bool {
		return nestedArray(v, maxLevel, stringOrSymbol)
	})
}

// Type is `type: Class` (message: replaces "should be a/an <class>").
func Type(c rubyClass) Check {
	article := "a"
	if strings.ContainsRune("AEIOUaeiou", rune(c.name[0])) {
		article = "an"
	}
	def := "should be " + article + " " + strings.ToLower(c.name)
	return each(func(p *pass, attr string, v *tree.Node) {
		if !c.is(v) {
			p.add(diag.KEYType, attr, p.msg(def), v)
		}
	})
}

// Variables is `variables: true` (arrayValues: `array_values: true`,
// allowHashValues: `allow_hash_values: true`).
func Variables(arrayValues, allowHashValues bool) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !arrayValues {
			ok := isKind(v, tree.KindMap)
			for k, val := range v.Map().All() {
				ok = ok && alphanumeric(k) && alphanumeric(val)
			}
			if !ok {
				p.add(diag.KEYType, attr, "should be a hash of key value pairs", v)
			}
			return
		}
		ok := isKind(v, tree.KindMap)
		for k, val := range v.Map().All() {
			ok = ok && alphanumeric(k) && !isNil(val)
		}
		value := func(it *tree.Node) bool { return (allowHashValues && isKind(it, tree.KindMap)) || alphanumeric(it) }
		for _, val := range v.Map().All() {
			if isKind(val, tree.KindSeq) { // values.flatten(1)
				ok = ok && all(val, value)
			} else {
				ok = ok && value(val)
			}
		}
		if !ok {
			p.add(diag.KEYType, attr, "should be a hash of key value pairs, value can be an array", v)
		}
	})
}

// Alphanumeric is `alphanumeric: true`: a String, Symbol or Integer.
func Alphanumeric() Check { return shape("must be an alphanumeric string", alphanumeric) }

// Scalar is `scalar: true`.
func Scalar() Check {
	return shape("must be a scalar", func(v *tree.Node) bool {
		return alphanumeric(v) || isKind(v, tree.KindFloat) || isBool(v)
	})
}

// Expression is `expression: true` (ExpressionValidator): a String that
// Expression::Statement#valid? accepts. A construct internal/expr does not
// reproduce is skipped (TOOL), naming it.
func Expression() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if isString(v) && validExpression(p, attr, v) {
			return
		}
		p.add(diag.KEYFormat, attr, "Invalid expression syntax", v)
	})
}

// StringExpressions is the String half of Policy#variables_expressions_syntax:
// each String item of an Array is an expression Statement#valid? accepts.
func StringExpressions() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		for _, it := range seqItems(v) {
			if isString(it) && !validExpression(p, attr, it) {
				p.add(diag.KEYFormat, attr, "Invalid expression syntax", it)
			}
		}
	})
}

// validExpression is Statement#valid? on the String v; a construct
// internal/expr does not reproduce is skipped (TOOL) and counts as valid.
func validExpression(p *pass, attr string, v *tree.Node) bool {
	s, _ := v.Text()
	valid, err := expr.Valid(s)
	var unsupported *expr.UnsupportedError
	if errors.As(err, &unsupported) {
		p.n.skip(p.ctx, attr, Skip("expr", "CI expression construct "+unsupported.Construct))
		return true
	}
	return valid
}

// PortNamePresentAndUnique is `port_name_present_and_unique: true`.
func PortNamePresentAndUnique() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !isKind(v, tree.KindSeq) || v.Len() <= 1 {
			return
		}
		var names []tree.RubyString
		for _, it := range v.ItemSlice() {
			if isKind(it, tree.KindMap) {
				if name, ok := it.Get("name"); ok && !isNil(name) && !isFalse(name) {
					names = append(names, downcaseText(tree.TextOf(name, p.ruby34())))
				}
			}
		}
		if v.Len() != len(names) {
			p.add(diag.KEYInvalid, attr, "when there is more than one port, a unique name should be added", v)
		}
		if v.Len() != len(uniqTexts(names)) {
			p.add(diag.KEYInvalid, attr, "each port name must be different", v)
		}
	})
}

// PortUnique is `port_unique: true`.
func PortUnique() Check { return portUnique(seqItems) }

// JobPortUnique is `job_port_unique: true`: the ports of the job's image and
// services.
func JobPortUnique() Check {
	return portUnique(func(v *tree.Node) []*tree.Node {
		if !isKind(v, tree.KindMap) {
			return nil
		}
		var ports []*tree.Node
		if image, _ := v.Get("image"); isKind(image, tree.KindMap) {
			p, _ := image.Get("ports")
			ports = append(ports, seqItems(p)...)
		}
		services, _ := v.Get("services")
		for _, s := range seqItems(services) {
			if !isKind(s, tree.KindMap) {
				continue
			}
			p, _ := s.Get("ports")
			if isKind(p, tree.KindSeq) {
				ports = append(ports, p.ItemSlice()...)
			} else {
				ports = append(ports, p)
			}
		}
		out := ports[:0] // .compact
		for _, p := range ports {
			if !isNil(p) {
				out = append(out, p)
			}
		}
		return out
	})
}

func portUnique(ports func(*tree.Node) []*tree.Node) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		list := ports(v)
		if len(list) <= 1 {
			return
		}
		seen := map[tree.KeyID]bool{}
		for _, port := range list {
			var number *tree.Node
			switch {
			case isKind(port, tree.KindInt):
				number = port
			case isKind(port, tree.KindMap):
				number, _ = port.Get("number")
			}
			seen[keyID(number)] = true
		}
		if len(seen) != len(list) {
			p.add(diag.KEYInvalid, attr, "each port number can only be referenced once", v)
		}
	})
}

// ServicesWithPortsAliasUnique is `services_with_ports_alias_unique: true`.
func ServicesWithPortsAliasUnique() Check {
	return each(func(p *pass, _ string, v *tree.Node) { // Ruby adds to :config, whatever the attribute
		var aliases []*tree.Node
		for _, s := range seqItems(v) {
			if ports, _ := s.Get("ports"); isKind(s, tree.KindMap) && !isNil(ports) && !isFalse(ports) {
				alias, _ := s.Get("alias")
				aliases = append(aliases, alias)
			}
		}
		seen := map[tree.KeyID]bool{}
		for _, a := range aliases {
			seen[keyID(a)] = true
		}
		if len(aliases) > 0 && len(seen) != len(aliases) {
			p.add(diag.KEYInvalid, "config", "alias must be unique in services with ports", v)
		}
	})
}

// IncludeCache is `include_cache: true`, on the cache of a remote include.
func IncludeCache() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if blank(v) {
			return
		}
		if remote, _ := p.n.config.Get("remote"); !isKind(p.n.config, tree.KindMap) || blank(remote) {
			p.add(diag.KEYInvalid, "config", attr+" can only be specified for remote includes", v)
		}
		if b, ok := v.Bool(); ok && b {
			return
		}
		if !isString(v) {
			p.add(diag.KEYInvalid, "config", attr+" must be a boolean or a duration string", v)
			return
		}
		s, _ := v.Text()
		if !DurationParser(s) {
			p.add(diag.KEYDuration, "config", attr+" contains an invalid duration", v)
			return
		}
		// MIN_DURATION is 60 s; ChronicDuration.output(60, format: :long) is "1 minute".
		if d, ok, err := duration.Parse(s); err == nil && ok && durationCmp(d, big.NewFloat(60)) < 0 {
			p.add(diag.KEYDuration, "config", attr+" duration must be at least 1 minute", v)
		}
	})
}

// DurationOpts are the options of `duration:`.
type DurationOpts struct {
	// Limit is `limit:`, a ChronicDuration string: longer values are refused.
	Limit string
	// Parser is `parser: Gitlab::Ci::Build::DurationParser`, which accepts
	// "never".
	Parser bool
	// Variable is `variable: true`: a value holding a CI variable is not
	// checked.
	Variable bool
}

// variablesRE is ExpandVariables::VARIABLES_REGEXP.
var variablesRE = regexp.MustCompile(`\$[a-zA-Z_][a-zA-Z0-9_]*|\$\{[a-zA-Z_][a-zA-Z0-9_]*\}|%[a-zA-Z_][a-zA-Z0-9_]*%`)

// Duration is `duration: {...}`: DurationValidator, or ParsedDurationValidator
// when feature flag ci_config_duration_validator_parse_once is on.
func Duration(o DurationOpts) Check {
	var limit *big.Float
	if o.Limit != "" {
		l, ok, err := duration.Parse(o.Limit)
		if err != nil || !ok {
			panic("entry: invalid duration limit " + strconv.Quote(o.Limit))
		}
		limit = durationFloat(l)
	}
	return each(func(p *pass, attr string, v *tree.Node) {
		if o.Variable && variablesRE.MatchString(p.toS(v)) {
			return
		}
		s, str := "", isString(v) // nil (an absent attribute) is not a String
		if str {
			s, _ = v.Text()
		}
		if p.n.FeatureFlag("ci_config_duration_validator_parse_once") {
			var parsed *duration.Value
			if str {
				if o.Parser && never(s) {
					parsed = nil // DurationParser returns true, which is not Numeric
				} else if d, ok, err := duration.Parse(s); err == nil && ok {
					parsed = &d
				} else {
					str = false
				}
			}
			if !str {
				p.add(diag.KEYDuration, attr, "should be a duration", v)
			}
			if limit != nil && (parsed == nil || durationCmp(*parsed, limit) > 0) {
				p.add(diag.KEYDuration, attr, "should not exceed the limit", v)
			}
			return
		}
		valid := false
		if str {
			if o.Parser {
				valid = DurationParser(s)
			} else {
				_, ok, err := duration.Parse(s)
				valid = err == nil && ok
			}
		}
		if !valid {
			p.add(diag.KEYDuration, attr, "should be a duration", v)
		}
		if limit == nil {
			return
		}
		// Ruby compares value.from_now < limit.from_now, the second computed
		// later: equal durations pass (design D9).
		if d, ok, err := duration.Parse(s); !str || err != nil || !ok || durationCmp(d, limit) > 0 {
			p.add(diag.KEYDuration, attr, "should not exceed the limit", v)
		}
	})
}

// DurationParser is Gitlab::Ci::Build::DurationParser.validate_duration:
// "never" in any ASCII case, or a duration ChronicDuration parses to a
// non-zero value.
func DurationParser(s string) bool {
	if never(s) {
		return true
	}
	_, ok, err := duration.Parse(s)
	return err == nil && ok
}

func never(s string) bool { return asciiCaseEqual(s, "never") }

func durationFloat(d duration.Value) *big.Float {
	if d.IsFloat {
		return big.NewFloat(d.Float)
	}
	return new(big.Float).SetInt(d.Int)
}

func durationCmp(d duration.Value, limit *big.Float) int { return durationFloat(d).Cmp(limit) }

// shape is a validator that adds message when ok fails.
func shape(message string, ok func(*tree.Node) bool) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !ok(v) {
			p.add(diag.KEYType, attr, message, v)
		}
	})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// stringIn is `list.include?(v)` for a list of Strings.
func stringIn(v *tree.Node, list []string) bool {
	if !isString(v) {
		return false
	}
	s, _ := v.Text()
	if isKind(v, tree.KindBytes) && !ascii(s) {
		return false
	}
	return contains(list, s)
}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func hasSym(v *tree.Node, key string) bool {
	if !isKind(v, tree.KindMap) {
		return false
	}
	_, ok := v.Get(key)
	return ok
}

func all(seq *tree.Node, ok func(*tree.Node) bool) bool {
	for _, it := range seq.Items() {
		if !ok(it) {
			return false
		}
	}
	return true
}

func seqItems(v *tree.Node) []*tree.Node {
	if !isKind(v, tree.KindSeq) {
		return nil
	}
	return v.ItemSlice()
}

func isBool(v *tree.Node) bool { return isKind(v, tree.KindBool) }
func isFalse(v *tree.Node) bool {
	if v == nil {
		return false
	}
	b, ok := v.Bool()
	return ok && !b
}
func stringOrSymbol(v *tree.Node) bool { return isString(v) || isKind(v, tree.KindSym) }
func alphanumeric(v *tree.Node) bool {
	return stringOrSymbol(v) || isKind(v, tree.KindInt)
}

// arrayOfStrings is ArrayOfStringsValidator.validate.
func arrayOfStrings(v *tree.Node) bool { return isKind(v, tree.KindSeq) && all(v, stringOrSymbol) }

// nestedArray is NestedArrayHelpers#validate_nested_array.
func nestedArray(v *tree.Node, maxLevel int, ok func(*tree.Node) bool) bool {
	if !isKind(v, tree.KindSeq) {
		return false
	}
	var rec func(v *tree.Node, level int) bool
	rec = func(v *tree.Node, level int) bool {
		if ok(v) {
			return true
		}
		if level <= 0 || !isKind(v, tree.KindSeq) {
			return false
		}
		return all(v, func(it *tree.Node) bool { return rec(it, level-1) })
	}
	return rec(v, maxLevel)
}

func uniqTexts(list []tree.RubyString) []tree.RubyString {
	seen := map[tree.RubyString]bool{}
	var out []tree.RubyString
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// keyID identifies a value for Array#uniq; nil is its own value.
func keyID(n *tree.Node) tree.KeyID {
	if n == nil {
		return "\x00nil"
	}
	return tree.KeyOf(n)
}

// cgiUnescape is CGI.unescape: "+" is a space and %XX sequences are decoded.
func cgiUnescape(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if dec, err := hex.DecodeString(s[i+1 : i+3]); err == nil {
				b.Write(dec)
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// rubySyntaxRE is Gitlab::UntrustedRegexp::RubySyntax::PATTERN; Ruby's ^ and
// $ match at line boundaries.
var rubySyntaxRE = regexp.MustCompile(`(?m)^/(.*)/([ismU]*)$`)

func matchesRegexpSyntax(v *tree.Node) bool {
	s, _ := v.Text()
	return isString(v) && rubySyntaxRE.MatchString(s)
}

// validRegexp is RegexpValidator#validate_regexp: RubySyntax.matches_syntax?
// and an RE2 compile of "(?flags)pattern". certain is false when untrusted.Verdict
// does not decide.
func validRegexp(v *tree.Node) (valid, certain bool) {
	if !isString(v) {
		return false, true
	}
	s, _ := v.Text()
	m := rubySyntaxRE.FindStringSubmatch(s)
	if m == nil {
		return false, true
	}
	pattern := m[1]
	if m[2] != "" {
		pattern = "(?" + m[2] + ")" + pattern
	}
	return untrusted.Verdict(pattern)
}
