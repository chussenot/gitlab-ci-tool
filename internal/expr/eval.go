// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/logical_operator.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/equals.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/not_equals.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/matches.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/not_matches.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/and.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/or.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/not.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/pattern.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/variable.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/input.rb

package expr

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/untrusted"
)

// Kind is the Ruby class of a Value.
type Kind uint8

// The kinds an expression evaluates to.
const (
	Nil    Kind = iota // nil
	String             // String
	Bool               // true or false
	Regexp             // Gitlab::UntrustedRegexp
	Number             // Integer or Float, only from an input
)

// Value is a Ruby value of the expression language.
type Value struct {
	kind Kind
	s    string // a String, or a Number's to_s
	b    bool
	re   *untrusted.Regexp
	num  *big.Float
}

// StringValue is the Ruby String s.
func StringValue(s string) Value { return Value{kind: String, s: s} }

// BoolValue is true or false.
func BoolValue(b bool) Value { return Value{kind: Bool, b: b} }

// NumberValue is the Integer or finite Float n, whose to_s is s.
func NumberValue(n *big.Float, s string) Value { return Value{kind: Number, num: n, s: s} }

// Kind is v's class.
func (v Value) Kind() Kind { return v.kind }

// String renders v for messages: nil, true, false, a quoted string, a number,
// or /source/.
func (v Value) String() string {
	switch v.kind {
	case String:
		return strconv.Quote(v.s)
	case Bool:
		return strconv.FormatBool(v.b)
	case Regexp:
		return "/" + v.re.Source() + "/"
	case Number:
		return v.s
	}
	return "nil"
}

// truthy is Ruby truthiness: only nil and false are false. && and || use it.
func (v Value) truthy() bool { return v.kind != Nil && (v.kind != Bool || v.b) }

// Env holds what an expression reads. A nil function reads nothing: every
// variable or input is nil.
type Env struct {
	// Variables returns a variable's raw value (variables_hash: unexpanded,
	// the last of a key wins).
	Variables func(name string) (string, bool)
	// Inputs returns an input of `$[[ inputs.name ]]`; include rules have
	// none.
	Inputs func(name string) (Value, bool)
}

// Evaluate is Statement#evaluate. Its only error is an *UnsupportedError.
func (s *Statement) Evaluate(env Env) (Value, error) { return eval(s.root, env) }

// Truthful is Statement#truthful? on a parsed statement: evaluate, then
// present?.
func (s *Statement) Truthful(env Env) (bool, error) {
	v, err := s.Evaluate(env)
	if err != nil {
		return false, err
	}
	return present(v, s.root.tok.off)
}

// Truthful is Statement.new(src, variables).truthful?: a statement GitLab
// cannot parse is false. Its only error is an *UnsupportedError.
func Truthful(src string, env Env) (bool, error) {
	s, err := Parse(src)
	var syn *SyntaxError
	if errors.As(err, &syn) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.Truthful(env)
}

// Valid is Statement#valid?, what ExpressionValidator checks ("Invalid
// expression syntax"): the statement parses and evaluates with no variables.
// Its only error is an *UnsupportedError.
func Valid(src string) (bool, error) {
	s, err := Parse(src)
	var syn *SyntaxError
	if errors.As(err, &syn) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := s.Evaluate(Env{}); err != nil {
		return false, err
	}
	return true, nil
}

func eval(n *node, env Env) (Value, error) {
	off := n.tok.off
	switch n.tok.lx.name {
	case "string", "null", "boolean", "pattern":
		return n.lit, nil
	case "variable":
		if env.Variables != nil {
			if v, ok := env.Variables(n.tok.group); ok {
				return StringValue(v), nil
			}
		}
		return Value{}, nil
	case "input":
		if env.Inputs != nil {
			if v, ok := env.Inputs(n.tok.group); ok {
				return v, nil
			}
		}
		return Value{}, nil
	case "not":
		v, err := eval(n.operand, env)
		if err != nil {
			return Value{}, err
		}
		p, err := present(v, off)
		return BoolValue(!p), err
	case "and", "or":
		l, err := eval(n.left, env)
		if err != nil || l.truthy() != (n.tok.lx.name == "and") {
			return l, err
		}
		return eval(n.right, env)
	}
	l, err := eval(n.left, env)
	if err != nil {
		return Value{}, err
	}
	r, err := eval(n.right, env)
	if err != nil {
		return Value{}, err
	}
	switch n.tok.lx.name {
	case "equals", "not_equals":
		eq, err := equal(l, r, off)
		return BoolValue(eq == (n.tok.lx.name == "equals")), err
	}
	// matches, not_matches
	negate := n.tok.lx.name == "not_matches"
	if !r.truthy() {
		return BoolValue(negate), nil
	}
	m, err := match(l, r, off)
	return BoolValue(m != negate), err
}

// equal is LogicalOperator#compare_with_coercion: a boolean compared with a
// string is compared as its to_s; otherwise Ruby's ==.
func equal(l, r Value, off int) (bool, error) {
	switch {
	case l.kind == Bool && r.kind == String:
		return strconv.FormatBool(l.b) == r.s, nil
	case l.kind == String && r.kind == Bool:
		return l.s == strconv.FormatBool(r.b), nil
	case l.kind == Regexp && r.kind == Regexp:
		return l.re.Source() == r.re.Source(), nil
	case l.kind == Regexp:
		// UntrustedRegexp#== calls other.source: NoMethodError.
		return false, &UnsupportedError{Construct: "a regular expression compared with " + r.String(), Offset: off}
	case l.kind == Number && r.kind == Regexp:
		// Numeric#== asks the other operand: UntrustedRegexp#== again.
		return false, &UnsupportedError{Construct: "a regular expression compared with " + l.String(), Offset: off}
	case l.kind != r.kind:
		return false, nil
	case l.kind == Number:
		return l.num.Cmp(r.num) == 0, nil // 3 == 3.0
	}
	return l.s == r.s && l.b == r.b, nil
}

// match is Matches#evaluate once the right operand is known to be truthy.
func match(l, r Value, off int) (bool, error) {
	re := r.re
	switch r.kind {
	case Bool: // true: Pattern.build calls true.gsub, NoMethodError
		return false, &UnsupportedError{Construct: "=~ or !~ with a boolean right operand", Offset: off}
	case Number: // Pattern.build calls gsub on it, NoMethodError
		return false, &UnsupportedError{Construct: "=~ or !~ with a number right operand", Offset: off}
	case String:
		// Pattern.build_and_evaluate: a String that is not /pattern/flags, or
		// that RE2 refuses, stays a String and is searched literally.
		var err error
		re, err = pattern(r.s)
		switch {
		case errors.Is(err, untrusted.ErrInvalid):
			text, err := toS(l, off)
			return strings.Contains(r.s, text), err
		case err != nil:
			return false, &UnsupportedError{Construct: "a regular expression RE2 may treat differently: " + r.String(), Offset: off}
		}
	}
	text, err := toS(l, off)
	if err != nil {
		return false, err
	}
	if invalidUTF8(text) >= 0 {
		return false, &UnsupportedError{Construct: "a regular expression matched against text that is not valid UTF-8", Offset: off}
	}
	return re.MatchString(text), nil
}

// toS is the left operand's to_s.
func toS(v Value, off int) (string, error) {
	switch v.kind {
	case String, Number:
		return v.s, nil
	case Bool:
		return strconv.FormatBool(v.b), nil
	case Regexp: // Object#to_s holds the object's address
		return "", &UnsupportedError{Construct: "a regular expression as the left operand of =~ or !~", Offset: off}
	}
	return "", nil
}

// present is ActiveSupport's present?: nil, false, "" and whitespace-only
// strings are blank. Go's unicode.IsSpace is the White_Space set Ruby's
// [[:space:]] is (checked over every code point).
func present(v Value, off int) (bool, error) {
	switch v.kind {
	case Nil:
		return false, nil
	case Bool:
		return v.b, nil
	case String:
		if v.s != "" && invalidUTF8(v.s) >= 0 {
			// String#blank? raises ArgumentError on a broken string.
			return false, &UnsupportedError{Construct: "a string that is not valid UTF-8", Offset: off}
		}
		return strings.TrimFunc(v.s, unicode.IsSpace) != "", nil
	}
	return true, nil
}
