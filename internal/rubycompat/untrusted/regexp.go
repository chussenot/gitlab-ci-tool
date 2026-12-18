// Upstream: gems/gitlab-utils/lib/gitlab/untrusted_regexp.rb
// Upstream: gems/gitlab-utils/lib/gitlab/untrusted_regexp/ruby_syntax.rb

// Package untrusted reproduces Gitlab::UntrustedRegexp, GitLab's wrapper of
// the re2 gem, and its RubySyntax form `/pattern/flags`, with Go's regexp
// (an RE2 dialect) where the two agree and a "not decided" answer where they
// may not (Verdict). It is layer L0 and imports only the standard library.
package untrusted

import (
	"errors"
	"regexp"
	"regexp/syntax"
)

// ErrInvalid is RegexpError: RE2 refuses the pattern, or a RubySyntax string
// is not of the form /pattern/flags.
var ErrInvalid = errors.New("invalid regular expression")

// ErrUndecided means the tool cannot tell what RE2 does with the pattern (see
// Verdict), or cannot match the way RE2 matches (`\C`, any byte): the caller
// reports the value as not checked.
var ErrUndecided = errors.New("regular expression RE2 may treat differently")

// Regexp is an UntrustedRegexp built with multiline: false.
type Regexp struct {
	source string
	scan   *regexp.Regexp // nil: the scan regexp does not compile, so nothing matches
}

// New is UntrustedRegexp.new(pattern): RE2::Regexp.new(pattern) with the
// re2 gem's default options.
func New(pattern string) (*Regexp, error) {
	if err := compiles(pattern); err != nil {
		return nil, err
	}
	re := &Regexp{source: pattern}
	scan := pattern
	if p, err := syntax.Parse(pattern, syntax.Perl); err == nil && p.MaxCap() == 0 {
		// initialize_scan_regexp: RE2 wraps a pattern without capture groups.
		scan = "(" + pattern + ")"
		switch err := compiles(scan); {
		case errors.Is(err, ErrUndecided):
			return nil, err
		case errors.Is(err, ErrInvalid):
			// RE2's match? on a failed regexp is false (an unclosed \Q).
			return re, nil //nolint:nilerr // the pattern is valid; only its scan form is not
		}
	}
	compiled, err := regexp.Compile(scan)
	if err != nil {
		return nil, ErrUndecided
	}
	re.scan = compiled
	return re, nil
}

func compiles(pattern string) error {
	valid, certain := Verdict(pattern)
	switch {
	case !certain:
		return ErrUndecided
	case !valid:
		return ErrInvalid
	}
	if rewritten, _ := re2Rewrite(pattern); rewritten != pattern {
		return ErrUndecided // \C matches one byte in RE2, one code point here
	}
	return nil
}

// rubySyntax is RubySyntax::PATTERN; Ruby's ^ and $ are line anchors.
var rubySyntax = regexp.MustCompile(`(?m)^/(.*)/([ismU]*)$`)

// FromRubySyntax is RubySyntax.fabricate!(s): the first line of s of the form
// /pattern/flags, compiled with "(?flags)" prepended. ErrInvalid when no line
// has that form or RE2 refuses the pattern.
func FromRubySyntax(s string) (*Regexp, error) {
	m := rubySyntax.FindStringSubmatch(s)
	if m == nil {
		return nil, ErrInvalid
	}
	pattern := m[1]
	if m[2] != "" {
		pattern = "(?" + m[2] + ")" + pattern
	}
	return New(pattern)
}

// Source is the pattern as given to RE2 (RE2::Regexp#source).
func (r *Regexp) Source() string { return r.source }

// MatchString is UntrustedRegexp#match?: an unanchored search. text must be
// valid UTF-8; how RE2 matches broken UTF-8 is not reproduced.
func (r *Regexp) MatchString(text string) bool {
	return r.scan != nil && r.scan.MatchString(text)
}
