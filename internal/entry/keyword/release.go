// Upstream: lib/gitlab/ci/config/entry/release.rb
// Upstream: lib/gitlab/ci/config/entry/release/assets.rb
// Upstream: lib/gitlab/ci/config/entry/release/assets/links.rb
// Upstream: lib/gitlab/ci/config/entry/release/assets/link.rb
// Upstream: app/models/commit.rb
// Upstream: lib/gitlab/git_ref_validator.rb

package keyword

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// releaseAllowedKeys is Release::ALLOWED_KEYS.
var releaseAllowedKeys = []string{"tag_name", "tag_message", "name", "description", "ref", "released_at", "milestones", "assets"}

// notHash is the shape on which GitLab's Release raises a TypeError or a
// NoMethodError (config[:description] on what is not a Hash) instead of
// reporting an error. GitLab crashes there, and on a released_at or a ref that
// is not a String.
// shortcut: these crashes stay not checked in pipeline mode too: the recorder
// takes the two errors for gaps of its own (ESCAPING_ERRORS in
// tools/oracle/lib/runner.rb), so no case records one. Once it does, report them
// as diag.Crash with a code of their own.
func notHash(n *entry.Node) bool { return !isKind(n.Config(), tree.KindMap) }

func isHash(n *entry.Node) bool { return !notHash(n) }

// Release is Entry::Release, a job's `release:`. Its #value assigns
// @config[:assets] and returns @config, so what it composes is its config.
var Release = &entry.Def{
	Name:     "Release",
	Upstream: "lib/gitlab/ci/config/entry/release.rb",
	Kind:     entry.Configurable,
	// A non-hash release is a TOOL diagnostic (design D7): the implicit
	// `type: Hash` message GitLab never reaches is not reported.
	SkipConfigHashValidation: notHash,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Skip("keyword.release", "a `release` that is not a hash, on which GitLab crashes")).If(notHash),
		entry.Validates("config", entry.AllowedKeys(releaseAllowedKeys...)).If(isHash),
		entry.Validates("tag_name", entry.Type(entry.ClassString), entry.Presence()).If(isHash),
		entry.Validates("tag_message", entry.Type(entry.ClassString)).AllowBlank().If(isHash),
		entry.Validates("description", entry.Type(entry.ClassString), entry.Presence()).If(isHash),
		entry.Validates("milestones", entry.ArrayOfStringsOrString()).AllowBlank().If(isHash),
		entry.Validate(releasedAt).If(isHash),
		entry.Validate(releaseRef).If(isHash),
	},
	Children: []entry.Child{{Key: "assets", Def: ReleaseAssets}},
	Value:    func(n *entry.Node) *tree.Node { return n.Config() },
}

// ReleaseAssets is Entry::Release::Assets: {links}.
var ReleaseAssets = &entry.Def{
	Name:     "Assets",
	Upstream: "lib/gitlab/ci/config/entry/release/assets.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("links")),
		entry.Validates("links", entry.ArrayOfHashes(), entry.Presence()),
	},
	Children: []entry.Child{{Key: "links", Def: ReleaseLinks}},
	Value:    func(n *entry.Node) *tree.Node { return n.Config() },
}

// ReleaseLinks is Entry::Release::Assets::Links: an array, so it composes
// no Link (Configurable#compose! only builds entries for a Hash).
var ReleaseLinks = &entry.Def{
	Name:                     "Links",
	Upstream:                 "lib/gitlab/ci/config/entry/release/assets/links.rb",
	Kind:                     entry.Configurable,
	SkipConfigHashValidation: func(*entry.Node) bool { return true },
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassArray), entry.Presence()),
	},
	Children: []entry.Child{{Key: "link", Def: ReleaseLink}},
}

// ReleaseLink is Entry::Release::Assets::Link: {name, url}. It is declared
// by Links and never built.
var ReleaseLink = &entry.Def{
	Name:     "Link",
	Upstream: "lib/gitlab/ci/config/entry/release/assets/link.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("name", "url")),
		entry.Validates("name", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("url", entry.Presence()),
	},
}

// releasedAt is the `validate` block on config[:released_at]:
// DateTime.iso8601 must accept it.
func releasedAt(v *entry.V) {
	x := v.Attr("released_at")
	if !truthy(x) {
		return
	}
	s, ok := x.Text()
	if !ok || isKind(x, tree.KindSym) { // the date gem GitLab pins refuses a Symbol; the one of Ruby 3.3 does not
		v.Check("released_at", entry.Skip("keyword.release", "`released_at` that is not a string, on which GitLab crashes (TypeError)"))
		return
	}
	switch iso8601(s) {
	case isoInvalid:
		v.Add("released_at", "must be a valid datetime")
	case isoUnknown:
		v.Check("released_at", entry.Skip("keyword.release", "`released_at` in an ISO 8601 form the tool does not parse"))
	}
}

const (
	isoValid = iota
	isoInvalid
	isoUnknown
)

// isoExtended is the extended calendar form Date._iso8601 reads:
// YYYY-MM-DD with an optional time and zone.
var isoExtended = regexp.MustCompile(`(?i)^\s*(\d{4})-(\d{2})-(\d{2})(?:t(\d{2}):(\d{2})(?::(\d{2})(?:[.,]\d+)?)?(z|[-+]\d{2}(?::?\d{2})?)?)?\s*$`)

// isoSpaced is a date, a space and more: only t separates date from time
// (testdata/compat/keywords/kw-release-released-at-space-invalid.txtar).
var isoSpaced = regexp.MustCompile(`^\s*\d{4}-\d{2}-\d{2} +\S`)

// iso8601 says whether DateTime.iso8601 accepts s.
// shortcut: only the extended calendar form is decided; a string that cannot
// start any ISO 8601 form is invalid and any other form is isoUnknown (TOOL),
// upgrade with a recorded case of the week and ordinal forms.
func iso8601(s string) int {
	if len(s) > 128 { // over its limit, in bytes, DateTime.iso8601 raises before it parses
		return isoInvalid
	}
	t := strings.TrimLeft(s, " \t\n\v\f\r")
	if t == "" {
		return isoInvalid
	}
	if c := t[0]; (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') && c != 't' && c != 'T' {
		return isoInvalid
	}
	m := isoExtended.FindStringSubmatch(s)
	if m == nil && isoSpaced.MatchString(s) {
		return isoInvalid
	}
	if m == nil {
		return isoUnknown
	}
	num := func(i int) int { n, _ := strconv.Atoi(m[i]); return n }
	y, mo, d := num(1), num(2), num(3)
	if mo < 1 || mo > 12 || d < 1 || d > daysIn(y, mo) {
		return isoInvalid
	}
	if m[4] != "" {
		h, mi := num(4), num(5)
		sec := 0
		if m[6] != "" {
			sec = num(6)
		}
		if sec == 60 {
			return isoUnknown
		}
		if h > 24 || mi > 59 || sec > 59 || (h == 24 && (mi > 0 || sec > 0)) {
			return isoInvalid
		}
		if z := m[7]; z != "" && strings.ToLower(z) != "z" {
			if hh, _ := strconv.Atoi(z[1:3]); hh > 23 {
				return isoUnknown
			}
		}
	}
	return isoValid
}

func daysIn(y, m int) int {
	switch m {
	case 2:
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}

// commitSHARE is Commit::EXACT_COMMIT_SHA_PATTERN: 7 to 64 hex digits.
var commitSHARE = regexp.MustCompile(`\A[0-9a-fA-F]{7,64}\z`)

// releaseRef is the `validate` block on config[:ref]: a commit SHA or a
// valid Git ref name.
func releaseRef(v *entry.V) {
	x := v.Attr("ref")
	if !truthy(x) {
		return
	}
	s, ok := x.Text()
	if !ok {
		v.Check("ref", entry.Skip("keyword.release", "`ref` that is not a string, on which GitLab crashes (NoMethodError)"))
		return
	}
	if commitSHARE.MatchString(s) {
		return
	}
	if isKind(x, tree.KindSym) && s != "" && !strings.HasPrefix(s, "refs/heads/") && !strings.HasPrefix(s, "refs/remotes/") {
		v.Check("ref", entry.Skip("keyword.release", "`ref` that is a symbol, on which GitLab crashes (NoMethodError)"))
		return
	}
	if validGitRef(s) {
		return
	}
	v.Add("ref", "must be a valid ref")
}

// forbiddenRefBytes is GitRefValidator::FORBIDDEN_BYTES_REGEX.
var forbiddenRefBytes = regexp.MustCompile("[\x00-\x1f\x7f ~^:?*\\[\\\\]")

// validGitRef is Gitlab::GitRefValidator.validate.
func validGitRef(s string) bool {
	switch {
	case s == "", s == "HEAD",
		strings.HasPrefix(s, "refs/heads/"), strings.HasPrefix(s, "refs/remotes/"),
		strings.HasPrefix(s, "-"), strings.HasSuffix(s, "/"), strings.HasSuffix(s, "."),
		forbiddenRefBytes.MatchString(s),
		strings.Contains(s, ".."), strings.Contains(s, "//"), strings.Contains(s, "@{"):
		return false
	}
	for _, c := range strings.Split(s, "/") {
		if strings.HasPrefix(c, ".") || strings.HasSuffix(c, ".lock") {
			return false
		}
	}
	return true
}
