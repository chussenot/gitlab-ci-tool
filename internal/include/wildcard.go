// Upstream: app/models/repository.rb:1256-1269

package include

import (
	"regexp"
	"strings"
)

// re2Escape is RE2::Regexp.escape (RE2::QuoteMeta): every byte other than
// [A-Za-z0-9_] and bytes of multi-byte UTF-8 sequences is backslash-escaped,
// NUL as \x00.
func re2Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c >= 0x80:
			b.WriteByte(c)
		case c == 0:
			b.WriteString(`\x00`)
		default:
			b.WriteByte('\\')
			b.WriteByte(c)
		}
	}
	return b.String()
}

// wildcardRegexp is the pattern Repository#search_files_by_wildcard_path
// builds from a local include path: "**/" matches any directories or none,
// "**" any characters, "*" any characters but "/"; everything else is
// literal. The replacements run in GitLab's order on the escaped string, so
// "***/" splits as GitLab splits it. Gitaly matches it with RE2; Go's regexp
// has the same syntax and semantics.
func wildcardRegexp(path string) (*regexp.Regexp, error) {
	s := re2Escape(path)
	s = strings.ReplaceAll(s, `\*\*\/`, `(.*?\/)?`)
	s = strings.ReplaceAll(s, `\*\*`, `.*?`)
	s = strings.ReplaceAll(s, `\*`, `([^\/])*?`)
	return regexp.Compile("^" + s + "$")
}

// matchWildcard returns the paths of files, in their (byte) order, that
// pattern matches.
func matchWildcard(pattern string, files []string) ([]string, error) {
	re, err := wildcardRegexp(pattern)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		if re.MatchString(f) {
			out = append(out, f)
		}
	}
	return out, nil
}
