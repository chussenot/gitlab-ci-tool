package entry

import (
	"errors"
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

// re2Verdict says whether RE2 compiles pattern, as RE2::Regexp.new(pattern,
// log_errors: false).ok? of the re2 gem GitLab bundles. Go's regexp/syntax is
// a port of RE2's parser, so it decides, except where the two are known to
// differ; each difference was established by probing the pinned gem
// (TestRE2Differential runs the comparison again):
//
//   - `\C` (any byte) exists in RE2 only: outside a character class it is
//     rewritten to an atom Go parses; inside one both refuse it.
//   - `\pN` and `\p{Name}`: RE2 takes the exact names of re2Groups; Go takes
//     more. A name outside the list is an RE2 error.
//   - Nested repetitions may not multiply above 1000; Go does not look under
//     a `{0}`, RE2 does (re2RepeatsOK).
//   - RE2 takes a capture name made of Unicode word characters, Go an ASCII
//     one: a non-ASCII name Go refuses is not decided here.
//   - Go refuses more than 1000 nested groups and a program above its own
//     size; RE2 has no depth limit: not decided here.
//   - RE2 refuses a program above about 699,000 instructions ("pattern too
//     large", from max_mem); Go has no such limit. A pattern whose upper
//     bound stays under half of that is certain; a larger one is not decided.
//
// certain is false when the verdict is not decided: the caller reports the
// value as not checked.
func re2Verdict(pattern string) (valid, certain bool) {
	if !utf8.ValidString(pattern) {
		return false, false
	}
	rewritten, badGroup := re2Rewrite(pattern)
	if badGroup {
		return false, true
	}
	re, err := syntax.Parse(rewritten, syntax.Perl)
	if err != nil {
		var e *syntax.Error
		if !errors.As(err, &e) {
			return false, false
		}
		switch e.Code {
		case syntax.ErrLarge, syntax.ErrNestingDepth, syntax.ErrInvalidUTF8:
			return false, false
		case syntax.ErrInvalidNamedCapture:
			return false, strings.IndexFunc(e.Expr, func(r rune) bool { return r >= utf8.RuneSelf }) < 0
		}
		return false, true
	}
	if !re2RepeatsOK(re) {
		return false, true
	}
	if len(pattern) > re2MaxCertainLen || re2Cost(re) > re2MaxCertainCost {
		return true, false
	}
	return true, true
}

const (
	// re2MaxCertainCost is half of the instruction count at which the pinned
	// RE2 answers "pattern too large - compile failed" (699,050: `a` repeated
	// 698,992 times compiles, 698,993 times does not). The other half is the
	// margin for what re2Cost does not model exactly: RE2's own Unicode tables.
	re2MaxCertainCost = 349_000
	// re2MaxCertainLen keeps the pattern far from the node budgets of RE2's
	// tree walkers (1,000,000 visits), which re2Cost does not model.
	re2MaxCertainLen = 100_000
)

// re2Rewrite scans pattern as RE2's parser does, far enough to tell a
// character class and a `\Q...\E` literal from the rest. It returns the
// pattern with each `\C` outside a class replaced by `(?s:.)`, and whether a
// Unicode group has a name RE2 does not know.
func re2Rewrite(pattern string) (rewritten string, badGroup bool) {
	var b strings.Builder
	t := pattern
	inClass := false
	take := func(n int) {
		b.WriteString(t[:n])
		t = t[n:]
	}
	for t != "" {
		switch {
		case t[0] == '\\' && len(t) >= 2 && (t[1] == 'p' || t[1] == 'P'):
			n, known := re2Group(t)
			if !known {
				return "", true
			}
			take(n)
		case t[0] == '\\' && !inClass && strings.HasPrefix(t, `\Q`):
			if i := strings.Index(t[2:], `\E`); i >= 0 {
				take(2 + i + 2)
			} else {
				take(len(t))
			}
		case t[0] == '\\' && !inClass && strings.HasPrefix(t, `\C`):
			b.WriteString(`(?s:.)`)
			t = t[2:]
		case t[0] == '\\':
			take(1)
			if t != "" {
				_, n := utf8.DecodeRuneInString(t)
				take(n)
			}
		case !inClass && t[0] == '[':
			inClass = true
			take(1)
			if strings.HasPrefix(t, "^") {
				take(1)
			}
			if strings.HasPrefix(t, "]") { // a first ] is a literal
				take(1)
			}
		case inClass && strings.HasPrefix(t, "[:") && strings.Contains(t[2:], ":]"):
			take(2 + strings.Index(t[2:], ":]") + 2)
		case inClass && t[0] == ']':
			inClass = false
			take(1)
		default:
			take(1)
		}
	}
	return b.String(), false
}

// re2Group reads the `\pN` or `\p{Name}` that starts t and returns its length
// and whether RE2 knows the name. A malformed group counts as known: Go
// refuses it as RE2 does.
func re2Group(t string) (n int, known bool) {
	rest := t[2:]
	if rest == "" {
		return len(t), true
	}
	if rest[0] != '{' {
		_, size := utf8.DecodeRuneInString(rest)
		return 2 + size, re2Groups[rest[:size]]
	}
	end := strings.IndexByte(rest, '}')
	if end < 0 {
		return len(t), true
	}
	return 2 + end + 1, re2Groups[strings.TrimPrefix(rest[1:end], "^")]
}

// re2RepeatsOK is the check RE2's parser makes when it builds a repetition
// with a count of 2 or more (RepetitionWalker, parse.cc): on no path under it
// may 1000, divided in turn by the count of each repetition met, reach 0.
// Go's parser has the same check but skips what is under `{0}`.
func re2RepeatsOK(re *syntax.Regexp) bool {
	if re.Op == syntax.OpRepeat && (re.Min >= 2 || re.Max >= 2) && !re2RepeatBudget(re, 1000) {
		return false
	}
	for _, sub := range re.Sub {
		if !re2RepeatsOK(sub) {
			return false
		}
	}
	return true
}

func re2RepeatBudget(re *syntax.Regexp, n int) bool {
	if re.Op == syntax.OpRepeat {
		m := re.Max
		if m < 0 {
			m = re.Min
		}
		if m > 0 {
			n /= m
		}
		if n == 0 {
			return false
		}
	}
	for _, sub := range re.Sub {
		if !re2RepeatBudget(sub, n) {
			return false
		}
	}
	return true
}

// re2Cost is an upper bound of the instructions RE2's compiler allocates for
// re (compile.cc), repetitions expanded as its simplifier expands them.
func re2Cost(re *syntax.Regexp) int {
	return 16 + re2NodeCost(re)
}

func re2NodeCost(re *syntax.Regexp) int {
	sub := 0
	for _, s := range re.Sub {
		sub += re2NodeCost(s)
	}
	switch re.Op {
	case syntax.OpLiteral:
		n := 0
		for _, r := range re.Rune {
			n += re2RuneCost(r, r)
			if re.Flags&syntax.FoldCase != 0 {
				for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
					n += re2RuneCost(f, f)
				}
			}
		}
		return n
	case syntax.OpCharClass:
		n := 1
		for i := 0; i+1 < len(re.Rune); i += 2 {
			n += re2RuneCost(re.Rune[i], re.Rune[i+1])
		}
		return n
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return 1 + re2RuneCost(0, unicode.MaxRune)
	case syntax.OpRepeat:
		// x{n,m} is n copies of x and m-n nested (x...)?; x{n,} ends in x+.
		if re.Max < 0 {
			return max(re.Min, 1)*sub + 1
		}
		return max(re.Min*sub+(re.Max-re.Min)*(sub+1), 1)
	case syntax.OpAlternate:
		return sub + len(re.Sub)
	case syntax.OpConcat:
		return sub
	default: // an empty-width operator, a capture, a star, plus or quest
		return sub + 2
	}
}

// re2RuneCost bounds Compiler::AddRuneRangeUTF8(lo, hi): the range is split
// as RE2 splits it, and each piece of n bytes allocates at most n byte ranges
// and n more instructions when it joins the trie (AddSuffixRecursive).
func re2RuneCost(lo, hi rune) int {
	if lo > hi {
		return 0
	}
	for _, m := range [...]rune{0x7F, 0x7FF, 0xFFFF} { // same-length pieces
		if lo <= m && m < hi {
			return re2RuneCost(lo, m) + re2RuneCost(m+1, hi)
		}
	}
	if hi < utf8.RuneSelf {
		return 1
	}
	for i := 1; i < utf8.UTFMax; i++ { // pieces that agree on leading bytes
		m := rune(1)<<(6*i) - 1
		if lo&^m != hi&^m {
			if lo&m != 0 {
				return re2RuneCost(lo, lo|m) + re2RuneCost((lo|m)+1, hi)
			}
			if hi&m != m {
				return re2RuneCost(lo, hi&^m-1) + re2RuneCost(hi&^m, hi)
			}
		}
	}
	switch { // not utf8.RuneLen: a surrogate has a length here
	case hi <= 0x7FF:
		return 4
	case hi <= 0xFFFF:
		return 6
	}
	return 8
}

// RE2Verdict says whether RE2 compiles pattern, as RE2::Regexp.new(pattern,
// log_errors: false).ok? does with the re2 gem GitLab bundles; certain is
// false when the tool does not decide it (see re2Verdict).
func RE2Verdict(pattern string) (valid, certain bool) { return re2Verdict(pattern) }
