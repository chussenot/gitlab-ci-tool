// Upstream: lib/gitlab/ci/build/rules/rule/clause/exists.rb:158-160

// Package fnmatch reproduces Ruby's File.fnmatch? as GitLab calls it for
// `rules:exists`, `rules:changes` and the changes policy
// (lib/gitlab/ci/build/rules/rule/clause/exists.rb:159, changes.rb:68):
//
//	File.fnmatch?(glob, path, File::FNM_PATHNAME | File::FNM_DOTMATCH | File::FNM_EXTGLOB)
//
// and only with those flags. It is a port of dir.c's fnmatch, fnmatch_helper,
// bracket and ruby_brace_expand, checked against a table recorded from
// Ruby 3.3.14 and 3.4.13 (testdata/regen.rb, testdata/cases-*.json).
//
// Not reproduced, reported as an error rather than approximated: a NUL byte
// in either string (Ruby raises ArgumentError) and a string that is not valid
// UTF-8 (Ruby compares bytes, but GitLab's paths are UTF-8).
//
// It is layer L0 (rubycompat/*): standard library only.
package fnmatch

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// ErrNUL is Ruby's ArgumentError "string contains null byte".
var ErrNUL = errors.New("fnmatch: string contains null byte")

// ErrEncoding is returned for a pattern or path that is not valid UTF-8.
var ErrEncoding = errors.New("fnmatch: string is not valid UTF-8")

// Match reports whether path matches the glob pattern as
// File.fnmatch?(pattern, path, FNM_PATHNAME|FNM_DOTMATCH|FNM_EXTGLOB) does:
// `*` and `?` and brackets never match `/`, a leading `.` is matched by every
// wildcard, `**/` matches any number of directories, `{a,b}` alternates and
// `\` escapes. A pattern with an unbalanced `{` matches nothing, as in Ruby.
func Match(pattern, path string) (bool, error) {
	for _, s := range []string{pattern, path} {
		if strings.IndexByte(s, 0) >= 0 {
			return false, ErrNUL
		}
		if !utf8.ValidString(s) {
			return false, ErrEncoding
		}
	}
	return brace(pattern, path), nil
}

// at is C's s[i] on a NUL-terminated string: 0 at and past the end.
func at(s string, i int) byte {
	if i >= 0 && i < len(s) {
		return s[i]
	}
	return 0
}

// clen is the length of the character at the start of s (Inc / mbclen).
func clen(s string) int {
	if s == "" {
		return 1
	}
	_, n := utf8.DecodeRuneInString(s)
	return n
}

// hasAt is memcmp(c, s+i, len(c)) == 0 with the length check.
func hasAt(s string, i int, c string) bool { return strings.HasPrefix(s[i:], c) }

func ccode(s string, i int) rune {
	r, _ := utf8.DecodeRuneInString(s[min(i, len(s)):])
	return r
}

// brace is ruby_brace_expand: expand the first balanced {...} group and try
// every alternative; a pattern with `{` but no matching `}` is never tried.
func brace(pat, path string) bool {
	lb, rb, nest := -1, -1, 0
	p := 0
scan:
	for p < len(pat) {
		switch {
		case pat[p] == '{':
			if nest == 0 {
				lb = p
			}
			nest++
		case pat[p] == '}' && lb >= 0:
			nest--
			if nest == 0 {
				rb = p
				break scan
			}
		}
		if pat[p] == '\\' {
			p++
			if p >= len(pat) {
				break
			}
		}
		p += clen(pat[p:])
	}
	switch {
	case lb >= 0 && rb >= 0:
		p = lb
		for p < rb {
			p++
			t := p
			nest = 0
			for p < rb && (pat[p] != ',' || nest != 0) {
				if pat[p] == '{' {
					nest++
				}
				if pat[p] == '}' {
					nest--
				}
				if pat[p] == '\\' {
					p++
					if p == rb {
						break
					}
				}
				p += clen(pat[p:])
			}
			if brace(pat[:lb]+pat[t:p]+pat[rb+1:], path) {
				return true
			}
		}
		return false
	case lb < 0 && rb < 0:
		return fnmatch(pat, path)
	}
	return false
}

// endOf is ISEND with FNM_PATHNAME: the end of the string or of a segment.
func endOf(s string, i int) bool { c := at(s, i); return c == 0 || c == '/' }

// unesc is UNESCAPE: skip a backslash.
func unesc(s string, i int) int {
	if at(s, i) == '\\' {
		return i + 1
	}
	return i
}

// fnmatch is dir.c's fnmatch with FNM_PATHNAME: segment by segment, `**/`
// retrying on each following directory.
func fnmatch(pat, str string) bool {
	p, s := 0, 0
	ptmp, stmp := -1, -1
	for {
		if at(pat, p) == '*' && at(pat, p+1) == '*' && at(pat, p+2) == '/' {
			for at(pat, p) == '*' && at(pat, p+1) == '*' && at(pat, p+2) == '/' {
				p += 3
			}
			ptmp, stmp = p, s
		}
		if p2, s2, ok := helper(pat, str, p, s); ok {
			p, s = p2, s2
			for at(str, s) != 0 && at(str, s) != '/' {
				s += clen(str[s:])
			}
			if at(pat, p) != 0 && at(str, s) != 0 {
				p++
				s++
				continue
			}
			if at(pat, p) == 0 && at(str, s) == 0 {
				return true
			}
		}
		// failed: try the next directory for a preceding `**/`.
		if ptmp >= 0 {
			for at(str, stmp) != 0 && at(str, stmp) != '/' {
				stmp += clen(str[stmp:])
			}
			if at(str, stmp) != 0 {
				p = ptmp
				stmp++
				s = stmp
				continue
			}
		}
		return false
	}
}

// helper is fnmatch_helper: match one segment, `*` backtracking to the
// latest star. On a match it returns where the pattern and string stopped.
func helper(pat, str string, p, s int) (int, int, bool) {
	ptmp, stmp := -1, -1
	for {
		switch at(pat, p) {
		case '*':
			for at(pat, p) == '*' {
				p++
			}
			if endOf(pat, unesc(pat, p)) {
				return unesc(pat, p), s, true
			}
			if endOf(str, s) {
				return p, s, false
			}
			ptmp, stmp = p, s
			continue
		case '?':
			if endOf(str, s) {
				return p, s, false
			}
			p++
			s += clen(str[s:])
			continue
		case '[':
			if endOf(str, s) {
				return p, s, false
			}
			if t, ok := bracket(pat, p+1, str, s); ok {
				p = t
				s += clen(str[s:])
				continue
			}
		default:
			p = unesc(pat, p)
			if endOf(str, s) {
				return p, s, endOf(pat, p)
			}
			if !endOf(pat, p) {
				r := clen(pat[p:])
				if hasAt(str, s, pat[p:p+r]) {
					p += r
					s += r
					continue
				}
			}
		}
		// failed: retry from the latest `*`, one character further.
		if ptmp < 0 {
			return p, s, false
		}
		p = ptmp
		stmp += clen(str[stmp:])
		s = stmp
	}
}

// bracket is dir.c's bracket: p is just past `[`; it returns the index after
// the closing `]` when the character at str[s] is in the set.
func bracket(pat string, p int, str string, s int) (int, bool) {
	if p >= len(pat) {
		return 0, false
	}
	ok, not := false, false
	if pat[p] == '!' || pat[p] == '^' {
		not = true
		p++
	}
	for p < len(pat) && pat[p] != ']' {
		t1 := p
		if pat[t1] == '\\' {
			t1++
		}
		if at(pat, t1) == 0 {
			return 0, false
		}
		r := clen(pat[t1:])
		p = t1 + r
		if p >= len(pat) {
			return 0, false
		}
		if pat[p] == '-' && at(pat, p+1) != ']' {
			t2 := p + 1
			if at(pat, t2) == '\\' {
				t2++
			}
			if at(pat, t2) == 0 {
				return 0, false
			}
			r2 := clen(pat[t2:])
			p = t2 + r2
			if ok {
				continue
			}
			if !hasAt(str, s, pat[t1:t1+r]) && !hasAt(str, s, pat[t2:t2+r2]) {
				if c := ccode(str, s); c < ccode(pat, t1) || c > ccode(pat, t2) {
					continue
				}
			}
		} else {
			if ok {
				continue
			}
			if !hasAt(str, s, pat[t1:t1+r]) {
				continue
			}
		}
		ok = true
	}
	// Without a closing `]` C reads past the terminating NUL; Ruby answers no match.
	if ok == not || p >= len(pat) {
		return 0, false
	}
	return p + 1, true
}
