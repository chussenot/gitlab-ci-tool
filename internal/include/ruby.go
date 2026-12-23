// Upstream: gems/gitlab-utils/lib/gitlab/utils.rb:53-55
// Upstream: lib/expand_variables.rb:6-6

package include

import (
	"fmt"
	"math"
	"strconv"
	"strings"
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
	return tree.TextOf(n, ruby34).String()
}

// rubyInspect is Ruby's inspect (tree.Inspect); "nil" for a nil n.
func rubyInspect(n *tree.Node, ruby34 bool) string {
	if n == nil {
		return "nil"
	}
	s, _ := tree.Inspect(n, ruby34)
	return s
}

// rubyToJSON is ActiveSupport's to_json of a value, as the Matcher prints an
// include location: Symbols are strings, Hash keys are strings (their to_s, a
// collection inspected as Ruby 3.4 does when ruby34 is set).
func rubyToJSON(n *tree.Node, ruby34 bool) string {
	var b strings.Builder
	writeJSON(&b, n, ruby34)
	return escapeHTML.Replace(b.String())
}

func writeJSON(b *strings.Builder, n *tree.Node, ruby34 bool) {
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
			writeJSON(b, it, ruby34)
		}
		b.WriteByte(']')
	case tree.KindMap:
		writeJSONMap(b, n.Map().Entries(), ruby34)
	case tree.KindRef:
		writeJSON(b, tree.ReferenceObject(n), ruby34)
	default:
		writeJSONString(b, tree.KeyString(n))
	}
}

// escapeHTML turns the JSON of a value into ActiveSupport's: GitLab sets
// escape_html_entities_in_json (config/application.rb:317), and these characters
// occur in JSON inside strings only.
var escapeHTML = strings.NewReplacer("<", `\u003c`, ">", `\u003e`, "&", `\u0026`, "\u2028", `\u2028`, "\u2029", `\u2029`)

func writeJSONMap(b *strings.Builder, entries []tree.Entry, ruby34 bool) {
	b.WriteByte('{')
	for i, e := range entries {
		if i > 0 {
			b.WriteByte(',')
		}
		writeJSONString(b, tree.KeyStringRuby(e.Key, ruby34))
		b.WriteByte(':')
		writeJSON(b, e.Value, ruby34)
	}
	b.WriteByte('}')
}

// writeJSONString writes s as Oj generates it: ", \ and control
// characters escaped, everything else as is.
func writeJSONString(b *strings.Builder, s string) {
	b.WriteByte('"')
	if !utf8.ValidString(s) { // to_json raises: left invalid for matchClasses
		b.WriteString(s + `"`)
		return
	}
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
	case tree.KindStr, tree.KindTmpl, tree.KindBytes:
		s, _ := n.Text()
		return rubyBlankString(s)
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
