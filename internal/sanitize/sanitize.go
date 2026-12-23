// Upstream: lib/gitlab/ci/pipeline/chain/helpers.rb

// Package sanitize is GitLab's HTML sanitizer, as far as the tool reproduces it,
// for the errors it puts on a pipeline. It imports the standard library only, so
// that engine and simulate quote the same text.
package sanitize

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// control is a character the sanitizer's parser drops or reads in a way of its own.
var control = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)

// tag is a tag without attributes, or one the end of the message leaves
// unclosed: the parser removes it, and keeps what it holds.
var tag = regexp.MustCompile(`\A</?([a-zA-Z][a-zA-Z0-9_-]*)[ \t\n]*(?:/?>|\z)`)

// structural are the tags that change how the parser reads what follows: it may
// drop it, or take it as raw text.
var structural = regexp.MustCompile(`\A(?i:html|head|body|title|script|style|textarea|xmp|plaintext|iframe|noembed|noframes|noscript)\z`)

// reference is a character reference that ends in `;`. Any other `&` is text.
var reference = regexp.MustCompile(`\A&(?:#([0-9]+)|#[xX]([0-9a-fA-F]+)|([a-zA-Z][a-zA-Z0-9]*));`)

// escaper writes a text as HTML, without the U+FFFE and U+FFFF GitLab drops.
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\ufffe", "", "\uffff", "")

// maxTags is the most tags a message may hold: past 253 open ones the parser
// gives up on the rest of the text.
const maxTags = 200

// Sanitize is ActionController's sanitize(message, tags: []), which every
// error passes through on its way to the pipeline: tags go, and what is left is
// HTML text. ok is false for a message with markup the tool does not reproduce.
func Sanitize(message string) (text string, ok bool) {
	if control.MatchString(message) || !utf8.ValidString(message) {
		return "", false
	}
	var out strings.Builder
	tags := 0
	for message != "" {
		n := strings.IndexAny(message[1:], "<&") + 1
		if n == 0 {
			n = len(message)
		}
		piece := message[:n]
		switch rest := message[1:]; {
		case message[0] == '<' && rest != "" && (isLetter(rest[0]) || strings.IndexByte("/!?", rest[0]) >= 0):
			m := tag.FindStringSubmatch(message)
			if tags++; m == nil || structural.MatchString(m[1]) || tags > maxTags {
				return "", false
			}
			n, piece = len(m[0]), ""
		case message[0] == '&':
			m := reference.FindStringSubmatch(message)
			if m == nil {
				if strings.HasPrefix(rest, "#") {
					return "", false
				}
				break
			}
			c, known := character(m)
			if !known {
				return "", false
			}
			n, piece = len(m[0]), c
		}
		out.WriteString(escaper.Replace(piece))
		message = message[n:]
	}
	return out.String(), true
}

// character is the text a match of reference stands for: a printable ASCII
// character by its number, one of the four HTML escapes by name, or, for a
// name that is no entity, the reference itself. known is false for any other,
// such as &copy;.
func character(m []string) (text string, known bool) {
	digits, base := m[1], 10
	if m[2] != "" {
		digits, base = m[2], 16
	}
	switch m[3] {
	case "":
		c, err := strconv.ParseUint(digits, base, 7)
		return string(rune(c)), err == nil && c >= ' ' && c <= '~'
	case "amp", "lt", "gt", "quot":
		return html.UnescapeString(m[0]), true
	}
	return m[0], html.UnescapeString(m[0]) == m[0] // HTML 5 has every entity of HTML 4
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
