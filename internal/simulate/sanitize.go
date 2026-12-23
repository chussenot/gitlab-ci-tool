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

// bareTag is a tag the sanitizer only removes, keeping what it holds: Psych's
// `(<unknown>)`, the one tag GitLab's own messages hold, and <b> and <i>.
//
// shortcut: only these, without attributes, as recorded in
// simulate/variables-repeated-key-{html,element}; add a tag when a case records it.
var bareTag = regexp.MustCompile(`<unknown>|</?[bi]>`)

// escaper writes a text as HTML; U+FFFE and U+FFFF go once the tags are found, so
// they can part what would be one.
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\ufffe", "", "\uffff", "")

// latin1 is what the sanitizer's parser reads in a binary message: it has no
// encoding to go by, so each byte is a character, and é becomes Ã©
// (yaml/binary-include-masked-ascii-value).
func latin1(message string) string {
	var b strings.Builder
	for _, c := range []byte(message) {
		b.WriteRune(rune(c))
	}
	return b.String()
}

// Sanitize is ActionController's sanitize(message, tags: []), which every
// error passes through on its way to the pipeline: tags go, and what is left is
// HTML text. ok is false for a message with markup the tool does not reproduce.
func Sanitize(message string) (text string, ok bool) {
	// In one pass: what two removals leave side by side, as `<<unknown>b>` does, is
	// not a tag for GitLab's parser, and markup refuses it.
	message = bareTag.ReplaceAllString(message, "")
	if markup.MatchString(message) || !utf8.ValidString(message) {
		return "", false
	}
	return escaper.Replace(message), true
}
