// Upstream: config/initializers/chronic_duration.rb
// Upstream: lib/gitlab/ci/build/duration_parser.rb

// Package duration reproduces ChronicDuration.parse as GitLab runs it: the gem
// gitlab_chronic_duration 0.13.0 (with numerizer 0.2.0, which it calls to read
// number words) and raise_exceptions = true, which GitLab's
// config/initializers/chronic_duration.rb sets. It decides what `timeout`,
// `expire_in`, `start_in` and a remote include's `cache` accept, and the error
// text for what they reject.
//
// Parse is exact, numbers and error messages included, for every input of the
// recorded table (testdata/cases.json, written by the real gem through
// testdata/regen.rb). Output covers the one call GitLab's CI configuration
// makes, ChronicDuration.output(seconds) with default options.
//
// Known limits, none of which a recorded case reaches: Ruby's final-sigma
// downcase rule (Σ at the end of a word), and a non-ASCII letter directly
// before a lone "a" (Ruby's \b treats it as a word character). Invalid UTF-8
// is not handled.
//
// It is layer L0 and imports only the standard library.
package duration

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// Error is a Ruby exception the gem raised: the class GitLab rescues is
// ChronicDuration::DurationParseError; NoMethodError is a gem bug on a
// multi-line chrono input that GitLab does not rescue.
type Error struct {
	Class   string
	Message string
}

func (e *Error) Error() string { return e.Class + ": " + e.Message }

// ParseErrorClass is the class of an invalid word.
const ParseErrorClass = "ChronicDuration::DurationParseError"

// Value is the result of Parse: a Ruby Integer (arbitrary size) or Float.
type Value struct {
	IsFloat bool
	Int     *big.Int
	Float   float64
}

// String is Ruby's #to_s of the value.
func (v Value) String() string {
	if v.IsFloat {
		return rubyFloat(v.Float)
	}
	return v.Int.String()
}

func (v Value) isZero() bool {
	if v.IsFloat {
		return v.Float == 0
	}
	return v.Int.Sign() == 0
}

func (v Value) float() float64 {
	if v.IsFloat {
		return v.Float
	}
	f, _ := new(big.Float).SetInt(v.Int).Float64()
	return f
}

// Parse is ChronicDuration.parse(s). ok is false when Ruby returns nil (zero,
// or nothing recognisable); err is an *Error when it raises.
func Parse(s string) (v Value, ok bool, err error) {
	words, e := cleanup(s)
	if e != nil {
		return Value{}, false, e
	}
	val := Value{Int: new(big.Int)}
	for k, w := range words {
		if !floatMatcher.MatchString(w) {
			continue
		}
		unit := "seconds"
		if k+1 < len(words) {
			unit = words[k+1]
		}
		val = add(val, mul(toNumber(w), multiplier(unit)))
	}
	if val.isZero() {
		return Value{}, false, nil
	}
	return val, true, nil
}

// Output is ChronicDuration.output(seconds) with default options, for whole
// non-negative seconds. ok is false when Ruby returns nil (zero).
func Output(seconds int64) (string, bool) {
	const minute, hour, day = 60, 3600, 86400
	const month, year = 30 * day, 31557600
	var years, months, days, hours, minutes int64
	if seconds >= year && seconds%year < seconds%month {
		years = seconds / year
		months = seconds % year / month
		days = seconds % year % month / day
		hours = seconds % year % month % day / hour
		minutes = seconds % year % month % day % hour / minute
		seconds = seconds % year % month % day % hour % minute
	} else if seconds >= 60 {
		minutes = seconds / 60
		seconds %= 60
		if minutes >= 60 {
			hours = minutes / 60
			minutes %= 60
			if hours >= 24 {
				days = hours / 24
				hours %= 24
				if days >= 30 {
					months = days / 30
					days %= 30
				}
			}
		}
	}
	var parts []string
	for _, p := range []struct {
		n    int64
		unit string
	}{{years, " yr"}, {months, " mo"}, {days, " day"}, {hours, " hr"}, {minutes, " min"}, {seconds, " sec"}} {
		if p.n == 0 {
			continue
		}
		t := strconv.FormatInt(p.n, 10) + p.unit
		if p.n != 1 {
			t += "s"
		}
		parts = append(parts, t)
	}
	return strings.Join(parts, " "), len(parts) > 0
}

var (
	floatMatcher = regexp.MustCompile(`[0-9]*\.?[0-9]+`)
	timeMatcher  = regexp.MustCompile(`(?m)^[0-9]+:[0-9]+(:[0-9]+){0,4}(\.[0-9]*)?$`)

	mappings = map[string]string{
		"seconds": "seconds", "second": "seconds", "secs": "seconds", "sec": "seconds", "s": "seconds",
		"minutes": "minutes", "minute": "minutes", "mins": "minutes", "min": "minutes", "m": "minutes",
		"hours": "hours", "hour": "hours", "hrs": "hours", "hr": "hours", "h": "hours",
		"days": "days", "day": "days", "dy": "days", "d": "days",
		"weeks": "weeks", "week": "weeks", "wks": "weeks", "wk": "weeks", "w": "weeks",
		"months": "months", "mo": "months", "mos": "months", "month": "months",
		"years": "years", "year": "years", "yrs": "years", "yr": "years", "y": "years",
	}
	chronoUnits = []string{"seconds", "minutes", "hours", "days", "months", "years"}
)

// rubySpace is what String#split(' ') and #strip treat as white space
// (strip also takes NUL).
const rubySpace = " \t\n\v\f\r"

func rubyFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(rubySpace, r) })
}

func rubyStrip(s string) string { return strings.Trim(s, rubySpace+"\x00") }

func downcase(s string) string {
	// Ruby applies SpecialCasing: İ lowers to i + combining dot; Go's table says i.
	return strings.ToLower(strings.ReplaceAll(s, "İ", "i\u0307"))
}

// cleanup is ChronicDuration#cleanup followed by the split of
// calculate_from_words: the words left after the white list.
func cleanup(s string) ([]string, *Error) {
	res := numerize(downcase(s))
	res, ok := filterByType(res)
	if !ok {
		return nil, &Error{"NoMethodError", "undefined method 'gsub' for nil"}
	}
	res = floatMatcher.ReplaceAllStringFunc(res, func(n string) string { return " " + n + " " })
	res = rubyStrip(squeezeSpaces(res))
	return filterThroughWhiteList(res)
}

func squeezeSpaces(s string) string {
	var b strings.Builder
	prev := false
	for _, r := range s {
		if r == ' ' && prev {
			continue
		}
		prev = r == ' '
		b.WriteRune(r)
	}
	return b.String()
}

func filterByType(s string) (string, bool) {
	compact := strings.ReplaceAll(s, " ", "")
	if !timeMatcher.MatchString(compact) {
		return s, true
	}
	parts := strings.Split(compact, ":")
	for len(parts) > 0 && parts[len(parts)-1] == "" { // Ruby's split drops trailing empties
		parts = parts[:len(parts)-1]
	}
	res := make([]string, len(parts))
	for k := range parts {
		v := parts[len(parts)-1-k]
		if k >= len(chronoUnits) {
			return "", false
		}
		res[len(parts)-1-k] = v + " " + chronoUnits[k]
	}
	return strings.Join(res, " "), true
}

func filterThroughWhiteList(s string) ([]string, *Error) {
	var res []string
	for _, word := range rubyFields(s) {
		if floatMatcher.MatchString(word) {
			res = append(res, rubyStrip(word))
			continue
		}
		stripped := strings.TrimPrefix(rubyStrip(word), ",")
		stripped = strings.TrimSuffix(stripped, ",")
		if m, ok := mappings[stripped]; ok {
			res = append(res, m)
		} else if stripped != "and" && stripped != "with" && stripped != "plus" {
			return nil, &Error{ParseErrorClass, "An invalid word " + rstr.String(word) + " was used in the string to be parsed."}
		}
	}
	// "day" or "minute 30sec": a leading unit gets an implicit 1.
	if len(res) > 0 {
		if _, ok := mappings[res[0]]; ok {
			res = append([]string{"1"}, res...)
		}
	}
	return rubyFields(strings.Join(res, " ")), nil
}

func multiplier(unit string) int64 {
	const hoursPerDay, daysPerMonth = 24, 30
	switch unit {
	case "years":
		return 31557600
	case "months":
		return 3600 * hoursPerDay * daysPerMonth
	case "weeks":
		return 3600 * hoursPerDay * (daysPerMonth / 4)
	case "days":
		return 3600 * hoursPerDay
	case "hours":
		return 3600
	case "minutes":
		return 60
	case "seconds":
		return 1
	}
	return 0
}

// toNumber is convert_to_number: String#to_f when it has a fraction, else #to_i.
func toNumber(w string) Value {
	f, _ := strconv.ParseFloat(w, 64) // out of range gives ±Inf, as Ruby's to_f
	if math.Mod(f, 1) > 0 {
		return Value{IsFloat: true, Float: f}
	}
	end := 0
	for end < len(w) && w[end] >= '0' && w[end] <= '9' {
		end++
	}
	i, _ := new(big.Int).SetString("0"+w[:end], 10)
	return Value{Int: i}
}

func mul(a Value, m int64) Value {
	if a.IsFloat {
		return Value{IsFloat: true, Float: a.Float * float64(m)}
	}
	return Value{Int: new(big.Int).Mul(a.Int, big.NewInt(m))}
}

func add(a, b Value) Value {
	if !a.IsFloat && !b.IsFloat {
		return Value{Int: new(big.Int).Add(a.Int, b.Int)}
	}
	return Value{IsFloat: true, Float: a.float() + b.float()}
}

// rubyFloat is Float#to_s.
func rubyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±xx
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	decpt := x + 1
	switch {
	case decpt > 0 && decpt <= 16:
		if len(digits) <= decpt {
			return sign + digits + strings.Repeat("0", decpt-len(digits)) + ".0"
		}
		return sign + digits[:decpt] + "." + digits[decpt:]
	case decpt <= 0 && decpt > -4:
		return sign + "0." + strings.Repeat("0", -decpt) + digits
	}
	frac := digits[1:]
	if frac == "" {
		frac = "0"
	}
	return fmt.Sprintf("%s%c.%se%+03d", sign, digits[0], frac, x)
}
