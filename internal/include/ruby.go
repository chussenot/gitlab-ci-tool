// Upstream: gems/gitlab-utils/lib/gitlab/utils.rb:53-55
// Upstream: lib/gitlab/url_sanitizer.rb:67-79
// Upstream: lib/expand_variables.rb:6-6

package include

import (
	"fmt"
	"math"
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
func removeLeadingSlashes(n *tree.Node, ruby34 bool) string {
	return removeLeadingSlashesString(rubyToS(n, ruby34))
}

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
// Array or a Hash (Ruby 3.4's when ruby34 is set, else Ruby 3.3's).
func rubyToS(n *tree.Node, ruby34 bool) string {
	if n == nil {
		return ""
	}
	switch n.Kind() {
	case tree.KindNull:
		return ""
	case tree.KindSeq, tree.KindMap, tree.KindRef:
		return rubyInspect(n, ruby34)
	}
	return tree.KeyString(n)
}

// rubyInspect is Ruby's inspect: `[1, "x", :s]` for an Array, and for a Hash
// Ruby 3.4's `{a: 1, "b c": 2, "k" => nil}` when ruby34 is set, else Ruby
// 3.3's `{:a=>1, :"b c"=>2, "k"=>nil}`.
func rubyInspect(n *tree.Node, ruby34 bool) string {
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
			parts = append(parts, rubyInspect(it, ruby34))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case tree.KindMap:
		parts := make([]string, 0, n.Len())
		for k, v := range n.Map().All() {
			if s, ok := k.Sym(); ok && ruby34 {
				if rubySimpleSymbol(s) {
					parts = append(parts, s+": "+rubyInspect(v, ruby34))
				} else {
					parts = append(parts, rubyInspectString(s)+": "+rubyInspect(v, ruby34))
				}
				continue
			}
			sep := "=>"
			if ruby34 {
				sep = " => "
			}
			parts = append(parts, rubyInspect(k, ruby34)+sep+rubyInspect(v, ruby34))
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
	case tree.KindInt:
		b.WriteString(tree.KeyString(n))
	case tree.KindFloat:
		// Oj in rails mode: NaN and the infinities are null, a whole number that
		// fits a C long long is written out, the rest is Float#to_s.
		switch f, _ := n.Float(); {
		case math.IsNaN(f) || math.IsInf(f, 0):
			b.WriteString("null")
		case f == math.Trunc(f) && f >= -1<<63 && f < 1<<63:
			b.WriteString(strconv.FormatFloat(f, 'f', 1, 64))
		default:
			b.WriteString(tree.KeyString(n))
		}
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

// writeJSONString writes s as Oj generates it: ", \ and control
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

// rubyStringMemsize is ObjectSpace.memsize_of of the String GitLab builds
// for a file of n bytes on Ruby 3.4.13 (64-bit, variable-width allocation),
// as recorded: an embedded string costs its slot (0-15 bytes: 40, 16-55: 80,
// 56-135: 160, 136-295: 320, 296-614: 640); a longer one shares its buffer
// and costs the 40-byte object alone. GitLab sums this, per include list, for
// ci_max_total_yaml_size_bytes.
func rubyStringMemsize(n int) int64 {
	switch {
	case n <= 15:
		return 40
	case n <= 55:
		return 80
	case n <= 135:
		return 160
	case n <= 295:
		return 320
	case n <= 614:
		return 640
	}
	return 40
}
