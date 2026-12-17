// Upstream: gems/gitlab-utils/lib/gitlab/utils.rb:53-55
// Upstream: lib/gitlab/url_sanitizer.rb:67-79
// Upstream: lib/expand_variables.rb:6-6

package include

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The Ruby behaviours the include stage observes, reproduced on tree nodes.

// removeLeadingSlashes is Gitlab::Utils.remove_leading_slashes:
// str.to_s.sub(%r{^/+}, ”). Ruby's ^ anchors at every line start and sub
// replaces the first match only, so the first run of slashes that starts a
// line is removed: the leading one for any ordinary path.
func removeLeadingSlashes(n *tree.Node) string { return removeLeadingSlashesString(rubyToS(n)) }

// removeLeadingSlashesString is removeLeadingSlashes of a String.
func removeLeadingSlashesString(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '/' && (i == 0 || s[i-1] == '\n') {
			j := i
			for j < len(s) && s[j] == '/' {
				j++
			}
			return s[:i] + s[j:]
		}
	}
	return s
}

// rubyToS is Ruby's to_s of a value: a String's content, "" for nil, the
// literal of a number or boolean, a Symbol's name, and the inspect form of an
// Array or a Hash (Ruby 3.4 syntax).
func rubyToS(n *tree.Node) string {
	if n == nil {
		return ""
	}
	switch n.Kind() {
	case tree.KindNull:
		return ""
	case tree.KindSeq, tree.KindMap, tree.KindRef:
		return rubyInspect(n)
	}
	return tree.KeyString(n)
}

// rubyInspect is Ruby 3.4's inspect: `{a: 1, "b c": 2, "k" => nil}` for a
// Hash, `[1, "x", :s]` for an Array.
func rubyInspect(n *tree.Node) string {
	if n == nil {
		return "nil"
	}
	switch n.Kind() {
	case tree.KindNull:
		return "nil"
	case tree.KindStr, tree.KindTmpl:
		s, _ := n.Text()
		return rubyInspectString(s)
	case tree.KindBytes:
		b, _ := n.Bytes()
		return rubyInspectString(string(b))
	case tree.KindSym:
		s, _ := n.Sym()
		if rubySimpleSymbol(s) {
			return ":" + s
		}
		return ":" + rubyInspectString(s)
	case tree.KindSeq:
		parts := make([]string, 0, n.Len())
		for _, it := range n.Items() {
			parts = append(parts, rubyInspect(it))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case tree.KindMap:
		parts := make([]string, 0, n.Len())
		for k, v := range n.Map().All() {
			if s, ok := k.Sym(); ok {
				if rubySimpleSymbol(s) {
					parts = append(parts, s+": "+rubyInspect(v))
				} else {
					parts = append(parts, rubyInspectString(s)+": "+rubyInspect(v))
				}
				continue
			}
			parts = append(parts, rubyInspect(k)+" => "+rubyInspect(v))
		}
		if len(parts) == 0 {
			return "{}"
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case tree.KindRef:
		return n.String()
	}
	return tree.KeyString(n)
}

// rubySimpleSymbol reports whether a Symbol inspects without quotes: an
// identifier, optionally ending in ? or !.
func rubySimpleSymbol(s string) bool {
	if s == "" {
		return false
	}
	body := strings.TrimRight(s, "?!")
	if len(s)-len(body) > 1 || body == "" {
		return false
	}
	for i, r := range body {
		if r == '_' || unicode.IsLetter(r) || r >= utf8.RuneSelf || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

// rubyInspectString is String#inspect for a UTF-8 string.
func rubyInspectString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&b, "\\x%02X", s[i])
			i++
			continue
		}
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\f':
			b.WriteString(`\f`)
		case '\v':
			b.WriteString(`\v`)
		case '\a':
			b.WriteString(`\a`)
		case '\b':
			b.WriteString(`\b`)
		case 0x1b:
			b.WriteString(`\e`)
		case '#':
			// "#{", "#$" and "#@" are escaped so the result reads back.
			if i+1 < len(s) && (s[i+1] == '{' || s[i+1] == '$' || s[i+1] == '@') {
				b.WriteString(`\#`)
			} else {
				b.WriteByte('#')
			}
		default:
			switch {
			case r < 0x20 || r == 0x7f:
				fmt.Fprintf(&b, "\\x%02X", r)
			case unicode.IsPrint(r):
				b.WriteRune(r)
			default:
				fmt.Fprintf(&b, "\\u%04X", r)
			}
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

// rubyToJSON is ActiveSupport's to_json of a value, as the Matcher prints an
// include location: Symbols are strings, Hash keys are strings, nothing is
// escaped beyond what JSON requires.
func rubyToJSON(n *tree.Node) string {
	var b strings.Builder
	writeJSON(&b, n)
	return b.String()
}

func writeJSON(b *strings.Builder, n *tree.Node) {
	if n == nil {
		b.WriteString("null")
		return
	}
	switch n.Kind() {
	case tree.KindNull:
		b.WriteString("null")
	case tree.KindBool:
		v, _ := n.Bool()
		b.WriteString(strconv.FormatBool(v))
	case tree.KindInt, tree.KindFloat:
		b.WriteString(tree.KeyString(n))
	case tree.KindStr, tree.KindSym, tree.KindTmpl, tree.KindBytes:
		s, _ := n.Text()
		writeJSONString(b, s)
	case tree.KindSeq:
		b.WriteByte('[')
		for i, it := range n.Items() {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, it)
		}
		b.WriteByte(']')
	case tree.KindMap:
		writeJSONMap(b, n.Map().Entries())
	default:
		writeJSONString(b, tree.KeyString(n))
	}
}

func writeJSONMap(b *strings.Builder, entries []tree.Entry) {
	b.WriteByte('{')
	for i, e := range entries {
		if i > 0 {
			b.WriteByte(',')
		}
		writeJSONString(b, tree.KeyString(e.Key))
		b.WriteByte(':')
		writeJSON(b, e.Value)
	}
	b.WriteByte('}')
}

// writeJSONString writes s as the json gem generates it: ", \ and control
// characters escaped, everything else as is.
func writeJSONString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// rubyBlank is ActiveSupport's blank?: nil, false, an empty or whitespace
// String, an empty Array or Hash.
func rubyBlank(n *tree.Node) bool {
	if n == nil {
		return true
	}
	switch n.Kind() {
	case tree.KindNull:
		return true
	case tree.KindBool:
		v, _ := n.Bool()
		return !v
	case tree.KindStr, tree.KindTmpl:
		s, _ := n.Text()
		return rubyBlankString(s)
	case tree.KindBytes:
		b, _ := n.Bytes()
		return len(b) == 0
	case tree.KindSym:
		s, _ := n.Sym()
		return s == ""
	case tree.KindSeq, tree.KindMap:
		return n.Len() == 0
	}
	return false
}

// rubyPresent is ActiveSupport's present?: not blank.
func rubyPresent(n *tree.Node) bool { return !rubyBlank(n) }

// rubyString returns the content of a value that is a Ruby String (is_a?(String)):
// a Str, or a binary Bytes string.
func rubyString(n *tree.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind() {
	case tree.KindStr:
		return n.Str()
	case tree.KindBytes:
		b, _ := n.Bytes()
		return string(b), true
	}
	return "", false
}

// urlSchemes are UrlSanitizer::ALLOWED_SCHEMES.
var urlSchemes = map[string]bool{"http": true, "https": true, "ssh": true, "git": true}

// validURL is Gitlab::UrlSanitizer.valid?: a present string whose scheme, as
// Addressable parses it after stripping white space, is http, https, ssh or
// git. Addressable's scheme is the text before the first ":" when no "/", "?"
// or "#" precedes it; it is case-sensitive here because ALLOWED_SCHEMES is.
func validURL(s string) bool {
	s = strings.TrimFunc(s, func(r rune) bool { return r == 0 || unicode.IsSpace(r) })
	if s == "" {
		return false
	}
	i := strings.IndexAny(s, ":/?#")
	if i <= 0 || s[i] != ':' {
		return false
	}
	return urlSchemes[s[:i]]
}

// variablesRE is ExpandVariables::VARIABLES_REGEXP: $VAR, ${VAR} and %VAR%.
var variablesRE = regexp.MustCompile(`\$[a-zA-Z_][a-zA-Z0-9_]*|\$\{[a-zA-Z_][a-zA-Z0-9_]*\}|%[a-zA-Z_][a-zA-Z0-9_]*%`)

// hasVariables reports whether ExpandVariables.expand would change s.
func hasVariables(s string) bool { return variablesRE.MatchString(s) }

// rubyStringMemsize approximates ObjectSpace.memsize_of for a String of n
// bytes on Ruby 3.4 (64-bit, variable-width allocation): a string that fits
// an embedded slot (24 bytes of header, the content and a terminator, up to
// the largest 640-byte pool) costs the smallest pool slot that holds it;
// a longer one costs a 40-byte slot plus its heap buffer. GitLab sums this for
// ci_max_total_yaml_size_bytes. The real value depends on how the String was
// built (its capacity), so this is an approximation, documented as such in
// the package documentation.
func rubyStringMemsize(n int) int64 {
	need := 24 + n + 1
	for _, slot := range []int{40, 80, 160, 320, 640} {
		if need <= slot {
			return int64(slot)
		}
	}
	return int64(40 + n + 1)
}
