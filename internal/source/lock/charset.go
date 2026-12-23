// Upstream: gem:httparty-0.24.3/lib/httparty/text_encoder.rb

package lock

import (
	"regexp"
	"unicode/utf8"
)

// charsetRE is TextEncoder#charset: a bare value first, then a quoted one.
var (
	charsetRE       = regexp.MustCompile(`(?i);[\s\v]*charset[\s\v]*=[\s\v]*([^=,;"\s\v]+)`)
	quotedCharsetRE = regexp.MustCompile(`(?i);[\s\v]*charset[\s\v]*=[\s\v]*"((?:\\.|[^\\"])+)"`)
	escapeRE        = regexp.MustCompile(`\\(.)`)
)

// CharsetOf is the Charset of the entry of a remote file: what HTTParty reads in
// the Content-Type of the response (several headers joined with ", "). With none
// named it is nil for an ASCII body, whose reading it cannot change, and "" for
// another, where nil means a lockfile written before the field existed.
func CharsetOf(contentType string, body []byte) *string {
	name := ""
	if m := charsetRE.FindStringSubmatch(contentType); m != nil {
		name = m[1]
	} else if m := quotedCharsetRE.FindStringSubmatch(contentType); m != nil {
		name = escapeRE.ReplaceAllString(m[1], "$1")
	} else if ASCII(body) {
		return nil
	}
	return &name
}

// ASCII reports whether b holds ASCII bytes only.
func ASCII(b []byte) bool {
	for _, c := range b {
		if c >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// CharsetUnknown reports the found entry of a remote file with content b written
// before lock recorded the charset, when the charset decides how GitLab reads b.
func (e *Entry) CharsetUnknown(b []byte) bool {
	return e.Type == TypeRemote && e.Outcome == Found && e.Charset == nil && !ASCII(b)
}
