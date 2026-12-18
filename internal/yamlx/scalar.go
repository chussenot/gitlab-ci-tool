// Upstream: lib/gitlab/config/loader/yaml.rb

package yamlx

// This file ports Psych::ScalarScanner#tokenize (psych 5.2.2 of Ruby 3.4, and
// 5.1.2 of Ruby 3.3 where it differs: its INTEGER_LEGACY, ADR-0011;
// lib/psych/scalar_scanner.rb), the YAML 1.1 implicit typing Psych applies to
// untagged plain scalars, with the restricted class loader GitLab's
// safe_load uses (yaml.rb:30-35): Time and Date are refused, Symbol is
// permitted with any name. The Upstream line names the GitLab caller; Psych
// itself is not part of the GitLab checkout the upstream map covers.

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Resolution rules, the CoerceDetail.Rule values of plain scalars.
const (
	ruleNull         = "null"
	ruleBool         = "bool"
	ruleInt          = "int"
	ruleIntBinary    = "int-binary"
	ruleIntOctal     = "int-octal"
	ruleIntHex       = "int-hex"
	ruleIntSexa      = "int-sexagesimal"
	ruleFloat        = "float"
	ruleFloatSexa    = "float-sexagesimal"
	ruleFloatInf     = "float-inf"
	ruleFloatNaN     = "float-nan"
	ruleSymbol       = "symbol"
	ruleTagFloat     = "tag-float"
	ruleTagBinary    = "tag-binary"
	ruleTagSymbol    = "tag-symbol"
	ruleTagClassNull = "tag-class-null"
)

// token is a Ruby value tokenize (or a tag) produced from a scalar's text.
type token struct {
	kind tree.Kind // KindNull, KindBool, KindInt, KindFloat, KindStr, KindSym, KindBytes
	b    bool
	i    *big.Int
	f    float64
	s    string // Str, Sym, Bytes
	rule string // "" when the text stayed the string it was
}

func strToken(s string) token { return token{kind: tree.KindStr, s: s} }

// The regular expressions of ScalarScanner. Ruby's ^ and $ are line anchors,
// but every string reaching them has no "\n" (tokenize sends those to the
// word branch first), so they are anchored to the whole string here. Ruby's
// \d is ASCII and its \s is [ \t\n\v\f\r].
var (
	reTime      = regexp.MustCompile(`^-?[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}(?:[Tt]|[ \t\n\v\f\r]+)[0-9]{1,2}:[0-9][0-9]:[0-9][0-9](?:\.[0-9]*)?(?:[ \t\n\v\f\r]*(?:Z|[-+][0-9]{1,2}:?(?:[0-9][0-9])?))?$`)
	reDate      = regexp.MustCompile(`^[0-9]{4}-(?:1[012]|0[0-9]|[0-9])-(?:[12][0-9]|3[01]|0[0-9]|[0-9])$`)
	rePosInf    = regexp.MustCompile(`^(?i)\+?\.inf$`)
	reNegInf    = regexp.MustCompile(`^(?i)-\.inf$`)
	reNaN       = regexp.MustCompile(`^(?i)\.nan$`)
	reSexaInt   = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(:[0-5]?[0-9]){1,2}$`)
	reSexaFloat = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(:[0-5]?[0-9]){1,2}\.[0-9_]*$`)
	reFloat     = regexp.MustCompile(`^[-+]?([0-9][0-9_,]*)?\.[0-9]*([eE][-+][0-9]+)?$`)
	// reIntLegacy33 is Psych 5.1.2's INTEGER_LEGACY: no digit is needed after
	// a prefix, so "0x_" matches and parse_int raises, and "0_" is 0.
	reIntLegacy33  = regexp.MustCompile(`^(?:[-+]?0b[0-1_,]+|[-+]?0[0-7_,]+|[-+]?(?:0|[1-9](?:[0-9]|,[0-9]|_[0-9])*)|[-+]?0x[0-9a-fA-F_,]+)$`)
	reIntLegacy    = regexp.MustCompile(`^(?:[-+]?0b[_,]*[0-1][0-1_,]*|[-+]?0[_,]*[0-7][0-7_,]*|[-+]?(?:0|[1-9](?:[0-9]|,[0-9]|_[0-9])*)|[-+]?0x[_,]*[0-9a-fA-F][0-9a-fA-F_,]*)$`)
	reDotBeforeExp = regexp.MustCompile(`\.([Ee]|$)`)
)

// tokenize is ScalarScanner#tokenize, of Psych 5.2.2 when ruby34 is set, else
// of 5.1.2. It returns a *failure for what Ruby raises: the refused Time and
// Date classes, and the ArgumentError of Float() on a malformed float
// (".e+3") or, under 5.1.2, of Integer() on a prefix without digits ("0x_").
func tokenize(s string, ruby34 bool) (token, error) {
	if s == "" {
		return token{kind: tree.KindNull, rule: ruleNull}, nil
	}
	if isWordLike(s) || strings.Contains(s, "\n") {
		return tokenizeWord(s), nil
	}
	switch {
	case reTime.MatchString(s):
		// parse_time loads the Time class first, which safe_load refuses.
		return token{}, disallowed("Time")
	case reDate.MatchString(s):
		// class_loader.date: refused before strptime runs.
		return token{}, disallowed("Date")
	case rePosInf.MatchString(s):
		return token{kind: tree.KindFloat, f: math.Inf(1), rule: ruleFloatInf}, nil
	case reNegInf.MatchString(s):
		return token{kind: tree.KindFloat, f: math.Inf(-1), rule: ruleFloatInf}, nil
	case reNaN.MatchString(s):
		return token{kind: tree.KindFloat, f: rubyNaN, rule: ruleFloatNaN}, nil
	case len(s) >= 2 && s[0] == ':' && s[1] != '\n':
		return token{kind: tree.KindSym, s: symbolName(s), rule: ruleSymbol}, nil
	case reSexaInt.MatchString(s):
		return token{kind: tree.KindInt, i: sexagesimalInt(s), rule: ruleIntSexa}, nil
	case reSexaFloat.MatchString(s):
		return token{kind: tree.KindFloat, f: sexagesimalFloat(s), rule: ruleFloatSexa}, nil
	case reFloat.MatchString(s):
		if isLoneDot(s) {
			return strToken(s), nil
		}
		cleaned := strings.NewReplacer(",", "", "_", "").Replace(s)
		cleaned = reDotBeforeExp.ReplaceAllString(cleaned, "$1")
		f, ok := rubyFloat(cleaned, ruby34)
		if !ok {
			return token{}, argumentError("invalid value for Float(): " + strconv.Quote(cleaned))
		}
		return token{kind: tree.KindFloat, f: f, rule: ruleFloat}, nil
	case ruby34 && reIntLegacy.MatchString(s), !ruby34 && reIntLegacy33.MatchString(s):
		return parseInt(s)
	}
	return strToken(s), nil
}

// rubyNaN is Float::NAN's bit pattern.
var rubyNaN = math.Float64frombits(0x7ff8000000000000)

// isLoneDot reports whether s is `\A[-+]?\.\Z`.
func isLoneDot(s string) bool {
	if s != "" && (s[0] == '-' || s[0] == '+') {
		s = s[1:]
	}
	return s == "."
}

// isWordLike reports whether s matches
// %r{^[^\d.:-]?[[:alpha:]_\s!@#$%\^&*(){}<>|/\\~;=]+} at its start. (Ruby
// would also try every line start, but a string with a "\n" takes the word
// branch anyway.)
func isWordLike(s string) bool {
	r0, n0 := utf8.DecodeRuneInString(s)
	if isWordRune(r0) {
		return true
	}
	if r0 == '\n' || (r0 >= '0' && r0 <= '9') || r0 == '.' || r0 == ':' || r0 == '-' {
		return false
	}
	r1, n1 := utf8.DecodeRuneInString(s[n0:])
	return n1 > 0 && isWordRune(r1)
}

// isWordRune is the character class [[:alpha:]_\s!@#$%\^&*(){}<>|/\\~;=],
// [[:alpha:]] being Unicode's Alphabetic property as Onigmo implements it.
func isWordRune(r rune) bool {
	switch r {
	case '_', ' ', '\t', '\n', '\v', '\f', '\r', '!', '@', '#', '$', '%', '^', '&', '*', '(', ')', '{', '}', '<', '>', '|', '/', '\\', '~', ';', '=':
		return true
	}
	if r < utf8.RuneSelf {
		return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	}
	return unicode.IsLetter(r) || unicode.Is(unicode.Nl, r) || unicode.Is(unicode.Other_Alphabetic, r)
}

// tokenizeWord is the first branch of tokenize: a string unless it is one of
// the YAML 1.1 null and boolean words. Ruby's ^ and $ are line anchors here,
// so a multi-line string is checked line by line: any line starting with
// another character makes it a string, and otherwise one line equal to a
// word decides, in the order null, true, false.
func tokenizeWord(s string) token {
	if utf8.RuneCountInString(s) > 5 {
		return strToken(s)
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if i == len(lines)-1 && line == "" && i > 0 {
			break // "^" does not match at the very end after a final "\n"
		}
		if line == "" || !strings.ContainsRune("ytonfYTONF~", rune(line[0])) {
			return strToken(s)
		}
	}
	if s == "~" || anyLineFolds(lines, "null") {
		return token{kind: tree.KindNull, rule: ruleNull}
	}
	if anyLineFolds(lines, "yes", "true", "on") {
		return token{kind: tree.KindBool, b: true, rule: ruleBool}
	}
	if anyLineFolds(lines, "no", "false", "off") {
		return token{kind: tree.KindBool, b: false, rule: ruleBool}
	}
	return strToken(s)
}

// anyLineFolds reports whether a line of lines equals one of words under
// Onigmo's case-insensitive matching (Unicode case folding, multi-character
// folds included: "yeſ" is yes, "oﬀ" is off).
func anyLineFolds(lines []string, words ...string) bool {
	for _, line := range lines {
		f := foldASCIITargets(line)
		for _, w := range words {
			if f == w {
				return true
			}
		}
	}
	return false
}

// foldASCIITargets case-folds s as far as matching it against lower-case
// ASCII words needs: ASCII letters, and the non-ASCII characters whose full
// case folding is ASCII only (ſ → s, K → k, ß/ẞ → ss, and the Latin
// ligatures ﬀ ﬁ ﬂ ﬃ ﬄ ﬅ ﬆ). Every other character is kept and so never
// matches.
func foldASCIITargets(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case 'A' <= r && r <= 'Z':
			sb.WriteRune(r + 'a' - 'A')
		case r == 'ſ':
			sb.WriteByte('s')
		case r == 'K':
			sb.WriteByte('k')
		case r == 'ß' || r == 'ẞ':
			sb.WriteString("ss")
		case r == 'ﬀ':
			sb.WriteString("ff")
		case r == 'ﬁ':
			sb.WriteString("fi")
		case r == 'ﬂ':
			sb.WriteString("fl")
		case r == 'ﬃ':
			sb.WriteString("ffi")
		case r == 'ﬄ':
			sb.WriteString("ffl")
		case r == 'ﬅ' || r == 'ﬆ':
			sb.WriteString("st")
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// symbolName is the symbol branch: `:"x"` and `:'x'` take the text between
// the opening quote and the LAST same quote (Ruby's greedy `(.*)\1`, which
// stops at a line end), less one leading ":"; anything else drops the
// leading ":".
func symbolName(s string) string {
	if q := s[1]; q == '"' || q == '\'' {
		line := s[2:]
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		if j := strings.LastIndexByte(line, q); j >= 0 {
			return strings.TrimPrefix(line[:j], ":")
		}
	}
	return s[1:]
}

// sexagesimalInt sums String#to_i of each ":" part times 60**|e-2|.
func sexagesimalInt(s string) *big.Int {
	parts := strings.Split(s, ":")
	sum := new(big.Int)
	for e, p := range parts {
		n := rubyStrToI(p)
		n.Mul(n, new(big.Int).Exp(big.NewInt(60), big.NewInt(int64(abs(e-2))), nil))
		sum.Add(sum, n)
	}
	return sum
}

// sexagesimalFloat sums String#to_f of each ":" part times 60**|e-2|, in
// Float arithmetic, left to right as Ruby does.
func sexagesimalFloat(s string) float64 {
	parts := strings.Split(s, ":")
	sum := 0.0
	for e, p := range parts {
		sum += rubyStrToF(p) * math.Pow(60, float64(abs(e-2)))
	}
	return sum
}

func abs(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

// parseInt is ScalarScanner#parse_int: Integer(string.delete(',_')) on a
// string INTEGER_LEGACY accepted (0b binary, leading-0 octal, 0x hex,
// decimal). Only Psych 5.1.2's lets through a prefix without digits, on
// which Integer() raises.
func parseInt(s string) (token, error) {
	clean := strings.NewReplacer(",", "", "_", "").Replace(s)
	body := strings.TrimLeft(clean, "+-")
	rule := ruleInt
	switch {
	case strings.HasPrefix(body, "0b"):
		rule = ruleIntBinary
	case strings.HasPrefix(body, "0x"):
		rule = ruleIntHex
	case len(body) > 1 && body[0] == '0':
		rule = ruleIntOctal
	}
	i, ok := new(big.Int).SetString(clean, 0)
	if !ok {
		return token{}, argumentError("invalid value for Integer(): " + strconv.Quote(clean))
	}
	return token{kind: tree.KindInt, i: i, rule: rule}, nil
}
