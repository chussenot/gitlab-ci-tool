// Port of Psych 5.2.2 lib/psych/scalar_scanner.rb (Ruby stdlib, not GitLab code),
// and of Psych 5.1.2's INTEGER_LEGACY (the Ruby 3.3 profile, ADR-0011).

package render

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// errUnrepresentable reports a value Ruby cannot dump deterministically.
var errUnrepresentable = errors.New("render: value cannot be dumped by Psych")

func inRanges(t [][2]rune, r rune) bool {
	lo, hi := 0, len(t)
	for lo < hi {
		m := (lo + hi) / 2
		switch {
		case r < t[m][0]:
			hi = m
		case r > t[m][1]:
			lo = m + 1
		default:
			return true
		}
	}
	return false
}

// isAlpha is Ruby's [[:alpha:]] on a UTF-8 string (Ruby's Unicode tables).
func isAlpha(r rune) bool { return inRanges(rubyAlpha, r) }

// isWord is Ruby's [[:word:]] (Ruby's Unicode tables).
func isWord(r rune) bool { return inRanges(rubyWord, r) }

// lineStarts calls f at every position Ruby's ^ matches in s: the start of s
// and after every "\n" that is not at the very end of s.
func lineStarts(s string, f func(p int) bool) bool {
	if f(0) {
		return true
	}
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '\n' && f(i+1) {
			return true
		}
	}
	return false
}

// literalStyle is /\n(?!\Z)/: a line break that is not the last character
// and not the one before a final line break.
func literalStyle(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '\n' {
			continue
		}
		p := i + 1
		if p == len(s) || (p == len(s)-1 && s[p] == '\n') {
			continue
		}
		return true
	}
	return false
}

// startsWithNonWordNoQuote is /^[^[:word:]][^"]*$/: some line start holds a
// non-word character, followed (possibly across lines) by no double quote up
// to a line end.
func startsWithNonWordNoQuote(s string) bool {
	return lineStarts(s, func(p int) bool {
		if p >= len(s) {
			return false
		}
		r, w := utf8.DecodeRuneInString(s[p:])
		if isWord(r) {
			return false
		}
		q := p + w
		for {
			if q == len(s) || s[q] == '\n' {
				return true
			}
			if s[q] == '"' {
				return false
			}
			q++
		}
	})
}

var (
	reTime  = regexp.MustCompile(`^-?[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}(?:[Tt]|[ \t\r\n\f\v]+)[0-9]{1,2}:[0-9][0-9]:[0-9][0-9](?:\.[0-9]*)?(?:[ \t\r\n\f\v]*(?:Z|[-+][0-9]{1,2}:?(?:[0-9][0-9])?))?$`)
	reDate  = regexp.MustCompile(`^([0-9]{4})-(1[012]|0[0-9]|[0-9])-([12][0-9]|3[01]|0[0-9]|[0-9])$`)
	reInf   = regexp.MustCompile(`(?i)^(?:\+?\.inf|-\.inf|\.nan)$`)
	reSexa  = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(?::[0-5]?[0-9]){1,2}(?:\.[0-9_]*)?$`)
	reFloat = regexp.MustCompile(`^[-+]?(?:[0-9][0-9_,]*)?\.[0-9]*(?:[eE][-+][0-9]+)?$`)
	// reInt33 is Psych 5.1.2's: a prefix needs no digit ("0_" is 0).
	reInt33 = regexp.MustCompile(`^(?:[-+]?0b[01_,]+|[-+]?0[0-7_,]+|[-+]?(?:0|[1-9](?:[0-9]|,[0-9]|_[0-9])*)|[-+]?0x[0-9a-fA-F_,]+)$`)
	reInt   = regexp.MustCompile(`^(?:[-+]?0b[_,]*[01][01_,]*|[-+]?0[_,]*[0-7][0-7_,]*|[-+]?(?:0|[1-9](?:[0-9]|,[0-9]|_[0-9])*)|[-+]?0x[_,]*[0-9a-fA-F][0-9a-fA-F_,]*)$`)
)

// stringChars is the class in ^[^\d.:-]?[[:alpha:]_\s!@#$%\^&*(){}<>|/\\~;=]+
func stringChar(r rune) bool {
	if isAlpha(r) {
		return true
	}
	switch r {
	case '_', ' ', '\t', '\r', '\n', '\f', '\v',
		'!', '@', '#', '$', '%', '^', '&', '*', '(', ')', '{', '}', '<', '>', '|', '/', '\\', '~', ';', '=':
		return true
	}
	return false
}

// looksLikeWord is the first test of ScalarScanner#tokenize:
// %r{^[^\d.:-]?[[:alpha:]_\s!@#$%\^&*(){}<>|/\\~;=]+} on any line.
func looksLikeWord(s string) bool {
	return lineStarts(s, func(p int) bool {
		if p >= len(s) {
			return false
		}
		r, w := utf8.DecodeRuneInString(s[p:])
		if stringChar(r) {
			return true
		}
		if (r >= '0' && r <= '9') || r == '.' || r == ':' || r == '-' {
			return false
		}
		if p+w >= len(s) {
			return false
		}
		r2, _ := utf8.DecodeRuneInString(s[p+w:])
		return stringChar(r2)
	})
}

// tokenizesAsString reports whether Psych's ScalarScanner#tokenize returns the
// string itself (true) or a non-String object: nil, a boolean, a number, a
// Symbol, a Time or a Date (false). The only strings for which tokenize raises
// (".e+5" and the like) never get here: they start with a non-word character
// and are double-quoted first.
func tokenizesAsString(s string, ruby34 bool) (bool, error) {
	if s == "" {
		return false, nil
	}
	nl := strings.Contains(s, "\n")
	if nl || looksLikeWord(s) {
		if utf8.RuneCountInString(s) > 5 {
			return true, nil
		}
		return smallWordIsString(s), nil
	}
	switch {
	case reTime.MatchString(s):
		return !timeParses(s), nil
	case reDate.MatchString(s):
		return !dateParses(s), nil
	case reInf.MatchString(s):
		return false, nil
	case strings.HasPrefix(s, ":") && len(s) > 1:
		return false, nil
	case reSexa.MatchString(s):
		return false, nil
	case reFloat.MatchString(s):
		// \A[-+]?\.\Z stays a string.
		t := strings.TrimLeft(s, "+-")
		return t == "." && len(s)-len(t) <= 1, nil
	case ruby34 && reInt.MatchString(s):
		return false, nil
	case !ruby34 && reInt33.MatchString(s):
		// parse_int's Integer() raises on a prefix without digits ("0x_"):
		// Psych 5.1.2 cannot dump the string.
		if t := strings.TrimLeft(strings.NewReplacer("_", "", ",", "").Replace(s), "+-"); t == "0x" || t == "0b" {
			return false, fmt.Errorf("%w: Psych 5.1.2 raises dumping %q", errUnrepresentable, s)
		}
		return false, nil
	}
	return true, nil
}

// smallWordIsString is the branch for strings of at most 5 characters that
// look like words: only the null and boolean spellings are not strings.
func smallWordIsString(s string) bool {
	lines := strings.Split(s, "\n")
	// ^[^ytonf~] (any line, case-insensitive)
	for i, l := range lines {
		if i == len(lines)-1 && l == "" && i > 0 {
			continue // ^ does not match after a final line break
		}
		if l == "" {
			if i < len(lines)-1 {
				return true // [^ytonf~] matches the line break itself
			}
			continue
		}
		r, _ := utf8.DecodeRuneInString(l)
		if !strings.ContainsRune("ytonf~", unicode.ToLower(r)) || r > 0x7f {
			return true
		}
	}
	anyLine := func(f func(string) bool) bool {
		for _, l := range lines {
			if f(l) {
				return true
			}
		}
		return false
	}
	switch {
	case s == "~" || anyLine(func(l string) bool { return strings.EqualFold(l, "null") }):
		return false
	case anyLine(func(l string) bool { return isOneOf(l, "yes", "true", "on") }):
		return false
	case anyLine(func(l string) bool { return isOneOf(l, "no", "false", "off") }):
		return false
	}
	return true
}

func isOneOf(l string, words ...string) bool {
	for _, w := range words {
		if strings.EqualFold(l, w) {
			return true
		}
	}
	return false
}

func daysIn(year, month int) int {
	switch month {
	case 2:
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}

// dateParses reports whether Date.strptime(s, '%F', Date::GREGORIAN) succeeds
// for a string that matched reDate.
func dateParses(s string) bool {
	m := reDate.FindStringSubmatch(s)
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	return mo >= 1 && mo <= 12 && d >= 1 && d <= daysIn(y, mo)
}

var (
	reTimeParts = regexp.MustCompile(`^(-?[0-9]{4})-([0-9]{1,2})-([0-9]{1,2})(?:[Tt]|[ \t\r\n\f\v]+)([0-9]{1,2}):([0-9][0-9]):([0-9][0-9])(?:\.([0-9]*))?(?:[ \t\r\n\f\v]*(Z|[-+][0-9]{1,2}:?(?:[0-9][0-9])?))?$`)
)

// timeParses reports whether Psych's parse_time succeeds (true) or raises
// ArgumentError, in which case the scanner returns the string (false).
func timeParses(s string) bool {
	m := reTimeParts.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	hh, _ := strconv.Atoi(m[4])
	mm, _ := strconv.Atoi(m[5])
	ss, _ := strconv.Atoi(m[6])
	if mo < 1 || mo > 12 || d < 1 || d > 31 || hh > 24 || mm > 59 || ss > 60 {
		return false
	}
	if hh == 24 && (mm != 0 || ss != 0) {
		return false
	}
	tz := m[8]
	if tz == "" || tz == "Z" {
		return true
	}
	sign := 1
	body := tz
	switch tz[0] {
	case '-':
		sign, body = -1, tz[1:]
	case '+':
		body = tz[1:]
	}
	body = strings.Replace(body, ":", "", 1)
	var h, mi int
	switch len(body) {
	case 1, 2:
		h, _ = strconv.Atoi(body)
	case 3:
		h, _ = strconv.Atoi(body[:1])
		mi, _ = strconv.Atoi(body[1:])
	default:
		h, _ = strconv.Atoi(body[:2])
		mi, _ = strconv.Atoi(body[2:])
	}
	off := sign * (h*3600 + mi*60)
	return off > -86400 && off < 86400
}
