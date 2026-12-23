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
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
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
	from string // the variable v was read from
}

// StringValue is the Ruby String s.
func StringValue(s string) Value { return Value{kind: String, s: s} }

// BoolValue is true or false.
func BoolValue(b bool) Value { return Value{kind: Bool, b: b} }

// NumberValue is the Integer or finite Float n, whose to_s is s.
func NumberValue(n *big.Float, s string) Value { return Value{kind: Number, num: n, s: s} }

// Kind is v's class.
func (v Value) Kind() Kind { return v.kind }

// Variable names the variable v was read from, also when && or || returned it;
// "" when v is a literal, an input or a result.
func (v Value) Variable() string { return v.from }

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

// operand is v as a decision record keeps it (ADR-0015).
func (v Value) operand() prov.Operand {
	o := prov.Operand{Kind: prov.OperandNil, Variable: v.from}
	switch v.kind {
	case String:
		o.Kind, o.Value = prov.OperandString, v.s
	case Bool:
		o.Kind, o.Value = prov.OperandBool, strconv.FormatBool(v.b)
	case Regexp:
		o.Kind, o.Value = prov.OperandRegexp, v.re.Source()
	case Number:
		o.Kind, o.Value = prov.OperandNumber, v.s
	}
	return o
}

// truthy is Ruby truthiness: only nil and false are false. && and || use it.
func (v Value) truthy() bool { return v.kind != Nil && (v.kind != Bool || v.b) }

// Env holds what an expression reads. A nil Variables sets no variable.
type Env struct {
	// Variables reads a variable's raw value (variables_hash: unexpanded, the
	// last of a key wins) and says where it came from; Name is filled in. It
	// is called once for each variable evaluated. VarUnknown, the zero state,
	// ends the evaluation.
	Variables func(name string) prov.VarRead
	// Inputs returns an input of `$[[ inputs.name ]]`. When nil, there are
	// none: only input rules have them.
	Inputs func(name string) (Value, bool)
}

// Trace is one evaluation: its result and what it read. Values are as read:
// masking them is the renderer's work.
type Trace struct {
	// Result is undecided when a variable is not known, then the last of
	// Vars, or when the evaluation returned an *UnsupportedError.
	Result prov.ClauseResult
	// Reason explains a Result that Vars does not: the variable that is not
	// known, GitLab's syntax error, or the construct that is not supported.
	Reason string
	// Vars are the variables read, in order of first read. One that && or ||
	// skipped is not there.
	Vars []prov.VarRead
	// Comparisons are the comparisons evaluated, in order of evaluation;
	// Right.Variable names the variable a pattern came from.
	Comparisons []prov.Comparison
}

// Truthful is Statement.new(src, variables).truthful?, with its trace: a
// statement GitLab cannot parse is false. Its only error is an
// *UnsupportedError; the trace then holds what was read before it.
func Truthful(src string, env Env) (Trace, error) {
	s, err := Parse(src)
	var syn *SyntaxError
	if errors.As(err, &syn) {
		return Trace{Result: prov.ResultFalse, Reason: syn.Msg}, nil
	}
	if err != nil {
		return Trace{Reason: err.Error()}, err
	}
	e := evaluation{env: env}
	var ok bool
	v, err := e.eval(s.root)
	if err == nil {
		ok, err = present(v, s.root.tok.off)
	}
	switch {
	case errors.Is(err, errUnknown):
		e.trace.Reason = "$" + e.trace.Vars[len(e.trace.Vars)-1].Name + " is not given"
		return e.trace, nil
	case err != nil:
		e.trace.Reason = err.Error()
		return e.trace, err
	}
	e.trace.Result = prov.ResultOf(ok)
	return e.trace, nil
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
	if _, err := (&evaluation{}).eval(s.root); err != nil {
		return false, err
	}
	return true, nil
}

// errUnknown ends an evaluation at a variable that is not known.
var errUnknown = errors.New("a variable is not known")

// evaluation is Statement#evaluate under way.
type evaluation struct {
	env   Env
	trace Trace
}

// read is variables.fetch(name, nil), recorded on the first read.
func (e *evaluation) read(name string) (Value, error) {
	i := slices.IndexFunc(e.trace.Vars, func(r prov.VarRead) bool { return r.Name == name })
	if i < 0 {
		r := prov.VarRead{State: prov.VarUndefined}
		if e.env.Variables != nil {
			r = e.env.Variables(name)
		}
		r.Name = name
		i = len(e.trace.Vars)
		e.trace.Vars = append(e.trace.Vars, r)
	}
	switch r := e.trace.Vars[i]; r.State {
	case prov.VarDefined:
		return Value{kind: String, s: r.Value, from: name}, nil
	case prov.VarUndefined:
		return Value{from: name}, nil
	}
	return Value{}, errUnknown
}

func (e *evaluation) eval(n *node) (Value, error) {
	off := n.tok.off
	switch n.tok.lx.name {
	case "string", "null", "boolean", "pattern":
		return n.lit, nil
	case "variable":
		return e.read(n.tok.group)
	case "input":
		if e.env.Inputs != nil {
			v, _ := e.env.Inputs(n.tok.group)
			return v, nil
		}
		// variables[:inputs]: null, unless a variable has that name.
		v, err := e.read("inputs")
		if err == nil && v.kind != Nil {
			// String#with_indifferent_access: NoMethodError.
			err = &UnsupportedError{Construct: "an input read while a variable is named `inputs`", Offset: off}
		}
		return Value{}, err
	case "not":
		v, err := e.eval(n.operand)
		if err != nil {
			return Value{}, err
		}
		p, err := present(v, off)
		return BoolValue(!p), err
	case "and", "or":
		l, err := e.eval(n.left)
		if err != nil || l.truthy() != (n.tok.lx.name == "and") {
			return l, err
		}
		return e.eval(n.right)
	}
	l, err := e.eval(n.left)
	if err != nil {
		return Value{}, err
	}
	r, err := e.eval(n.right)
	if err != nil {
		return Value{}, err
	}
	c := prov.Comparison{Op: n.tok.text, Offset: off, Left: l.operand(), Right: r.operand()}
	switch n.tok.lx.name {
	case "equals", "not_equals":
		c.Result, err = equal(l, r, off)
	default: // matches, not_matches
		if r.truthy() {
			c.Result, c.AsText, err = match(l, r, off)
		}
	}
	if err != nil {
		return Value{}, err
	}
	if n.tok.text[0] == '!' {
		c.Result = !c.Result
	}
	e.trace.Comparisons = append(e.trace.Comparisons, c)
	return BoolValue(c.Result), nil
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

// match is Matches#evaluate once the right operand is known to be truthy;
// asText reports that it is not a pattern.
func match(l, r Value, off int) (ok, asText bool, err error) {
	re := r.re
	switch r.kind {
	case Bool: // true: Pattern.build calls true.gsub, NoMethodError
		return false, false, &UnsupportedError{Construct: "=~ or !~ with a boolean right operand", Offset: off}
	case Number: // Pattern.build calls gsub on it, NoMethodError
		return false, false, &UnsupportedError{Construct: "=~ or !~ with a number right operand", Offset: off}
	case String:
		// Pattern.build_and_evaluate: a String that is not /pattern/flags, or
		// that RE2 refuses, stays a String and is searched literally.
		re, err = pattern(r.s)
		switch {
		case errors.Is(err, untrusted.ErrInvalid):
			text, err := toS(l, off)
			return strings.Contains(r.s, text), true, err
		case err != nil:
			return false, false, &UnsupportedError{Construct: "a regular expression RE2 may treat differently: " + r.String(), Offset: off}
		}
	}
	text, err := toS(l, off)
	if err != nil {
		return false, false, err
	}
	if invalidUTF8(text) >= 0 {
		return false, false, &UnsupportedError{Construct: "a regular expression matched against text that is not valid UTF-8", Offset: off}
	}
	return re.MatchString(text), false, nil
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
