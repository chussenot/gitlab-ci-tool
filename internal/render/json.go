package render

import (
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// MergedJSON renders root as the oracle's ordered JSON value
// (docs/reference/fixture-format.md): what tools/oracle/lib/encode.rb makes of
// Config#to_hash. Object keys are stringified as deep_stringify_keys does and
// keep their order; Ruby values JSON cannot carry are single-key tagged
// objects: {"$sym": "x"}, {"$float": "inf"|"-inf"|"nan"}, {"$bytes":
// "<base64>"} (a binary string that is not valid UTF-8, as the oracle does;
// a valid one is a plain string), {"$bigint": "<digits>"} (beyond int64).
//
// The output is indented by two spaces with a trailing newline, like
// JSON.pretty_generate, and parses with compat.ParseValue. A user map whose
// only key is "$sym", "$float", "$bytes" or "$bigint" is indistinguishable
// from a tag; the oracle has the same ambiguity. A non-ASCII binary key is
// "$bytes:<base64>": the text would be another key's. A !reference left in
// include metadata is what the API prints, {"data": {"tag": "!reference", …}}.
// A collection key is written as the profile's Ruby inspects it.
func MergedJSON(root *tree.Node, prof gitlabversion.Profile) ([]byte, error) {
	if root == nil {
		return nil, ErrUnrepresentable
	}
	var sb strings.Builder
	if err := writeJSON(&sb, root, 0, prof.RubyAtLeast("3.4")); err != nil {
		return nil, err
	}
	sb.WriteByte('\n')
	return []byte(sb.String()), nil
}

func indentTo(sb *strings.Builder, depth int) {
	sb.WriteByte('\n')
	for range depth {
		sb.WriteString("  ")
	}
}

func writeJSON(sb *strings.Builder, n *tree.Node, depth int, ruby34 bool) error {
	n = n.Resolve()
	switch n.Kind() {
	case tree.KindNull:
		sb.WriteString("null")
	case tree.KindBool:
		b, _ := n.Bool()
		sb.WriteString(strconv.FormatBool(b))
	case tree.KindInt:
		if n.IsBig() {
			b, _ := n.BigInt()
			if b.IsInt64() {
				sb.WriteString(b.String())
			} else {
				sb.WriteString(`{"$bigint": "` + b.String() + `"}`)
			}
		} else {
			i, _ := n.Int()
			sb.WriteString(strconv.FormatInt(i, 10))
		}
	case tree.KindFloat:
		f, _ := n.Float()
		switch {
		case math.IsNaN(f):
			sb.WriteString(`{"$float": "nan"}`)
		case math.IsInf(f, 1):
			sb.WriteString(`{"$float": "inf"}`)
		case math.IsInf(f, -1):
			sb.WriteString(`{"$float": "-inf"}`)
		default:
			sb.WriteString(rstr.Float(f))
		}
	case tree.KindSym:
		s, _ := n.Sym()
		if !utf8.ValidString(s) {
			return fmt.Errorf("%w: a symbol that is not valid UTF-8", errUnrepresentable)
		}
		sb.WriteString(`{"$sym": `)
		jsonString(sb, s)
		sb.WriteByte('}')
	case tree.KindStr:
		s, _ := n.Str()
		if !utf8.ValidString(s) {
			return fmt.Errorf("%w: a string that is not valid UTF-8", errUnrepresentable)
		}
		jsonString(sb, s)
	case tree.KindBytes:
		b, _ := n.Bytes()
		if utf8.Valid(b) {
			jsonString(sb, string(b))
		} else {
			sb.WriteString(`{"$bytes": "` + base64.StdEncoding.EncodeToString(b) + `"}`)
		}
	case tree.KindTmpl: // inside a !reference, which nothing interpolates
		s, _ := n.Tmpl()
		jsonString(sb, s)
	case tree.KindRef:
		return writeJSON(sb, referenceObject(n), depth, ruby34)
	case tree.KindSeq:
		if n.Len() == 0 {
			sb.WriteString("[]")
			break
		}
		sb.WriteByte('[')
		for i, it := range n.Items() {
			if i > 0 {
				sb.WriteByte(',')
			}
			indentTo(sb, depth+1)
			if err := writeJSON(sb, it, depth+1, ruby34); err != nil {
				return err
			}
		}
		indentTo(sb, depth)
		sb.WriteByte(']')
	case tree.KindMap:
		type member struct {
			key string
			val *tree.Node
		}
		var members []member
		index := map[string]int{} // lookup only; never ranged over
		for k, v := range n.Map().All() {
			text, binary, err := stringKey(k, ruby34)
			if err != nil {
				return err
			}
			if binary && !asciiOnly(text) {
				text = "$bytes:" + base64.StdEncoding.EncodeToString([]byte(text))
			}
			id := keyIdentity(text, binary)
			if i, ok := index[id]; ok {
				members[i].val = v
				continue
			}
			index[id] = len(members)
			members = append(members, member{text, v})
		}
		if len(members) == 0 {
			sb.WriteString("{}")
			break
		}
		sb.WriteByte('{')
		for i, m := range members {
			if i > 0 {
				sb.WriteByte(',')
			}
			indentTo(sb, depth+1)
			jsonString(sb, m.key)
			sb.WriteString(": ")
			if err := writeJSON(sb, m.val, depth+1, ruby34); err != nil {
				return err
			}
		}
		indentTo(sb, depth)
		sb.WriteByte('}')
	default:
		return fmt.Errorf("%w: a %s node", errUnrepresentable, n.Kind())
	}
	return nil
}

// referenceObject is Reference#as_json, the object's instance variables: @data
// as Base#init_with fills it from Psych's Coder (seq, scalar or map by the
// form written, the others at the Coder's defaults, style always its BLOCK).
func referenceObject(n *tree.Node) *tree.Node {
	m := tree.Meta{Deriv: n.Derivation()}
	seq, scalar, mp := tree.NewSeq(nil, m), tree.NewNull(m), tree.NewMap(nil, m)
	p, _ := n.RefPayload()
	switch p.Kind() {
	case tree.KindSeq:
		seq = p
	case tree.KindMap:
		mp = p
	default:
		scalar = p
	}
	hash := func(kv ...any) *tree.Node {
		b := tree.NewMapBuilder(len(kv) / 2)
		for i := 0; i < len(kv); i += 2 {
			b.Set(tree.NewStr(kv[i].(string), m), kv[i+1].(*tree.Node))
		}
		return b.Node(m)
	}
	return hash("data", hash("tag", tree.NewStr("!reference", m), "style", tree.NewInt(1, m), "seq", seq, "scalar", scalar, "map", mp))
}

// jsonString writes s as Ruby's JSON generator does: only the quote, the
// backslash and control characters are escaped.
func jsonString(sb *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	sb.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			sb.WriteString(`\"`)
		case c == '\\':
			sb.WriteString(`\\`)
		case c == '\n':
			sb.WriteString(`\n`)
		case c == '\r':
			sb.WriteString(`\r`)
		case c == '\t':
			sb.WriteString(`\t`)
		case c == '\b':
			sb.WriteString(`\b`)
		case c == '\f':
			sb.WriteString(`\f`)
		case c < 0x20:
			sb.WriteString(`\u00`)
			sb.WriteByte(hex[c>>4])
			sb.WriteByte(hex[c&0xF])
		default:
			sb.WriteByte(c)
		}
	}
	sb.WriteByte('"')
}
