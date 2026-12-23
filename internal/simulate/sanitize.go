// Upstream: lib/gitlab/ci/pipeline/chain/helpers.rb

package simulate

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// markup is what Rails' sanitizer would change besides escaping: a tag, a
// comment, a character reference, and a control character.
var markup = regexp.MustCompile(`<[a-zA-Z/!?]|&(?:#|[a-zA-Z][a-zA-Z0-9]*;)|[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// sanitize is ActionController's sanitize(message, tags: []), which every
// error passes through on its way to the pipeline: tags go, and what is left is
// HTML text. ok is false for a message with markup the tool does not reproduce;
// Psych's `(<unknown>)` is the one tag GitLab's own messages hold.
func sanitize(message string) (text string, ok bool) {
	message = strings.ReplaceAll(message, "<unknown>", "")
	if markup.MatchString(message) || !utf8.ValidString(message) {
		return "", false
	}
	return escaper.Replace(message), true
}
