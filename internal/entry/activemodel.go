// Upstream: lib/gitlab/config/entry/validator.rb

package entry

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The ActiveModel 8.0 validators GitLab's entries use (activemodel
// lib/active_model/validations/*.rb), with the messages of its en.yml.

// Presence is `presence: true`: "can't be blank".
func Presence() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if blank(v) {
			p.add(diag.KEYBlank, attr, p.msg("can't be blank"), v)
		}
	})
}

// Absence is `absence: true`: "must be blank".
func Absence() Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !blank(v) {
			p.add(diag.KEYPresent, attr, p.msg("must be blank"), v)
		}
	})
}

// Inclusion is `inclusion: { in: [...] }` over Strings: the value, or every
// item of an Array value, must be listed.
func Inclusion(values ...string) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		ok := stringIn(v, values)
		if isKind(v, tree.KindSeq) {
			ok = all(v, func(it *tree.Node) bool { return stringIn(it, values) })
		}
		if !ok {
			p.add(diag.KEYUnknownValue, attr, p.msg("is not included in the list"), v)
		}
	})
}

// Format is `format: { with: re }`: re must match the value's to_s. re must be
// the Go equivalent of the Ruby regexp (\A and \z, not ^ and $).
func Format(re *regexp.Regexp) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		if !re.MatchString(p.toS(v)) {
			p.add(diag.KEYFormat, attr, p.msg("is invalid"), v)
		}
	})
}

// LengthOpts are the options of `length:`. A zero bound is not checked.
type LengthOpts struct {
	Is, Min, Max int
	// MaxFunc is a `maximum: ->(entry) { ... }`; it wins over Max.
	MaxFunc func(n *Node) int
	// TooLong, TooShort and WrongLength replace the default messages;
	// "%{count}" is replaced by the bound.
	TooLong, TooShort, WrongLength string
	// NilTooLong is an `allow_nil: false` written out: skip_nil_check? looks for
	// an absent option, so nil fails the maximum.
	NilTooLong bool
}

// Length is `length: {...}`, ActiveModel's LengthValidator: the length of a
// String (characters), Symbol, Array or Hash, or of any other value's to_s.
func Length(o LengthOpts) Check {
	type check struct {
		set                bool
		bound              func(*Node) int
		custom, one, other string
		ok                 func(l, b int) bool
	}
	maximum := func(*Node) int { return o.Max }
	if o.MaxFunc != nil {
		maximum = o.MaxFunc
	}
	checks := []check{ // ActiveModel's CHECKS order: is, minimum, maximum
		{o.Is != 0, func(*Node) int { return o.Is }, o.WrongLength,
			"is the wrong length (should be 1 character)", "is the wrong length (should be %{count} characters)",
			func(l, b int) bool { return l == b }},
		{o.Min != 0, func(*Node) int { return o.Min }, o.TooShort,
			"is too short (minimum is 1 character)", "is too short (minimum is %{count} characters)",
			func(l, b int) bool { return l >= b }},
		{o.Max != 0 || o.MaxFunc != nil, maximum, o.TooLong,
			"is too long (maximum is 1 character)", "is too long (maximum is %{count} characters)",
			func(l, b int) bool { return l <= b }},
	}
	return each(func(p *pass, attr string, v *tree.Node) {
		length := rubyLength(v)
		message := p.message // errors_options[:message], kept from one failing check to the next
		for i, c := range checks {
			if !c.set {
				continue
			}
			b := c.bound(p.n)
			skipNil := i == 2 && !p.allowNil && !p.allowBlank && !o.NilTooLong // skip_nil_check?(:maximum)
			if (!isNil(v) || skipNil) && c.ok(length, b) {
				continue
			}
			if message == "" {
				message = c.custom
			}
			text := message
			if text == "" {
				text = c.other
				if b == 1 {
					text = c.one
				}
			}
			p.add(diag.KEYLength, attr, strings.ReplaceAll(text, "%{count}", strconv.Itoa(b)), v)
		}
	})
}

// rubyLength is `value.respond_to?(:length) ? value.length : value.to_s.length`.
func rubyLength(v *tree.Node) int {
	if isNil(v) {
		return 0
	}
	switch v.Kind() {
	case tree.KindSeq, tree.KindMap:
		return v.Len()
	}
	return tree.TextOf(v, false).Len() // a binary String or Symbol counts its bytes
}

// Bound is one comparison of `numericality:`.
type Bound struct {
	op    int // index in compareChecks
	value int64
}

// compareChecks are ActiveModel's COMPARE_CHECKS, in the order it runs them.
var compareChecks = []struct {
	message string
	ok      func(c int) bool
}{
	{"must be greater than %d", func(c int) bool { return c > 0 }},
	{"must be greater than or equal to %d", func(c int) bool { return c >= 0 }},
	{"must be less than %d", func(c int) bool { return c < 0 }},
	{"must be less than or equal to %d", func(c int) bool { return c <= 0 }},
}

// GreaterThan is `greater_than: v`.
func GreaterThan(v int64) Bound { return Bound{0, v} }

// GreaterThanOrEqualTo is `greater_than_or_equal_to: v`.
func GreaterThanOrEqualTo(v int64) Bound { return Bound{1, v} }

// LessThan is `less_than: v`.
func LessThan(v int64) Bound { return Bound{2, v} }

// LessThanOrEqualTo is `less_than_or_equal_to: v`.
func LessThanOrEqualTo(v int64) Bound { return Bound{3, v} }

var (
	integerRE     = regexp.MustCompile(`\A[+-]?[0-9]+\z`)
	hexadecimalRE = regexp.MustCompile(`\A[+-]?0[xX]`)
)

// Numericality is `numericality: { only_integer:, <bounds> }`: an Integer, a
// Float or a String Kernel#Float reads, then the bounds in ActiveModel's
// order whatever the order given.
func Numericality(onlyInteger bool, bounds ...Bound) Check {
	return each(func(p *pass, attr string, v *tree.Node) {
		num, ok := parseNumber(v, p.ruby34())
		if !ok {
			p.add(diag.KEYNumber, attr, p.msg("is not a number"), v)
			return
		}
		if onlyInteger && !integerRE.MatchString(p.toS(v)) {
			p.add(diag.KEYNumber, attr, p.msg("must be an integer"), v)
			return
		}
		for i, c := range compareChecks {
			for _, b := range bounds {
				if b.op == i && !c.ok(num.cmp(b.value)) {
					p.add(diag.KEYNumber, attr, p.msg(strings.Replace(c.message, "%d", strconv.FormatInt(b.value, 10), 1)), v)
				}
			}
		}
	})
}

// parseNumber is NumericalityValidator#parse_as_number, as is_number? sees it,
// with Kernel#Float of Ruby 3.4 when ruby34 is set, else of Ruby 3.3.
func parseNumber(v *tree.Node, ruby34 bool) (number, bool) {
	switch {
	case isKind(v, tree.KindInt):
		i, _ := v.BigInt()
		return number{isInt: true, i: i}, true
	case isKind(v, tree.KindFloat):
		f, _ := v.Float()
		return number{f: f}, true
	case isString(v):
		s, _ := v.Text()
		if integerRE.MatchString(s) {
			i, _ := new(big.Int).SetString(strings.TrimPrefix(s, "+"), 10)
			return number{isInt: true, i: i}, true
		}
		if hexadecimalRE.MatchString(s) {
			return number{}, false
		}
		f, ok := kernelFloat(s, ruby34)
		return number{f: f}, ok
	}
	// Kernel.Float raises TypeError on nil, true, false, Arrays and Hashes.
	// shortcut: a Symbol makes Ruby raise NoMethodError (an HTTP 500); it is
	// reported as not a number.
	return number{}, false
}
