// Port of Psych 5.2.2 lib/psych/visitors/yaml_tree.rb (Ruby stdlib, not GitLab code),
// and of Psych 5.1.2's where it differs (the Ruby 3.3 profile, ADR-0011).

package render

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// stringKey is Object#to_s for a hash key, which is what deep_stringify_keys
// applies to every key. binary is true for a binary String key, or its Symbol,
// which stays binary.
func stringKey(k *tree.Node, ruby34 bool) (text string, binary bool, err error) {
	k = k.Resolve()
	switch k.Kind() {
	case tree.KindStr:
		s, _ := k.Str()
		return s, false, nil
	case tree.KindBytes:
		b, _ := k.Bytes()
		return string(b), true, nil
	case tree.KindSym:
		s, _ := k.Sym()
		return s, k.IsBinary(), nil
	case tree.KindNull:
		return "", false, nil
	case tree.KindBool:
		b, _ := k.Bool()
		return strconv.FormatBool(b), false, nil
	case tree.KindInt:
		return intString(k), false, nil
	case tree.KindFloat:
		f, _ := k.Float()
		return rstr.Float(f), false, nil
	case tree.KindRef:
		// Object#to_s of GitLab's Reference object, address normalised.
		return tree.ReferenceToS, false, nil
	case tree.KindSeq, tree.KindMap:
		// Array#to_s and Hash#to_s are inspect; a Reference inside is
		// written with its instance variables, which cannot be reproduced.
		if s, ok := tree.Inspect(k, ruby34); ok {
			return s, false, nil
		}
	}
	return "", false, fmt.Errorf("%w: a %s holding a !reference used as a hash key", errUnrepresentable, k.Kind())
}

func intString(n *tree.Node) string {
	if b, ok := n.BigInt(); ok && n.IsBig() {
		return b.String()
	}
	i, _ := n.Int()
	return strconv.FormatInt(i, 10)
}

// lower converts a tree to the node model of the emitter, applying what
// Config#merged_yaml does first: deep_stringify_keys. Keys that stringify to
// the same text collapse onto the first one's position with the last value
// (Hash#transform_keys).
func lower(n *tree.Node, ruby34 bool) (*node, error) {
	out, err := lowerValue(n.Resolve(), ruby34)
	if err == nil && isLeaf(out) {
		out.src = n
	}
	return out, err
}

// isLeaf reports whether nd is a scalar or an empty collection.
func isLeaf(nd *node) bool {
	switch nd.kind {
	case nodeSeq:
		return len(nd.items) == 0
	case nodeMap:
		return len(nd.entries) == 0
	}
	return true
}

func lowerValue(n *tree.Node, ruby34 bool) (*node, error) {
	switch n.Kind() {
	case tree.KindNull:
		return &node{scalar: scalarEvent{tag: "tag:yaml.org,2002:null", plain: true, style: styleAny}}, nil
	case tree.KindBool:
		b, _ := n.Bool()
		return plainScalar(strconv.FormatBool(b)), nil
	case tree.KindInt:
		return plainScalar(intString(n)), nil
	case tree.KindFloat:
		f, _ := n.Float()
		switch {
		case f != f:
			return plainScalar(".nan"), nil
		case f > 0 && f*2 == f:
			return plainScalar(".inf"), nil
		case f < 0 && f*2 == f:
			return plainScalar("-.inf"), nil
		}
		return plainScalar(rstr.Float(f)), nil
	case tree.KindSym:
		s, _ := n.Sym()
		if s == "" {
			return &node{scalar: scalarEvent{tag: "!ruby/symbol", style: styleAny}}, nil
		}
		if !utf8.ValidString(s) {
			return nil, fmt.Errorf("%w: a symbol that is not valid UTF-8", errUnrepresentable)
		}
		return plainScalar(":" + s), nil
	case tree.KindStr:
		s, _ := n.Str()
		return stringScalar(s, false, ruby34)
	case tree.KindBytes:
		b, _ := n.Bytes()
		return stringScalar(string(b), true, ruby34)
	case tree.KindSeq:
		out := &node{kind: nodeSeq}
		for _, it := range n.Items() {
			c, err := lower(it, ruby34)
			if err != nil {
				return nil, err
			}
			out.items = append(out.items, c)
		}
		return out, nil
	case tree.KindMap:
		out := &node{kind: nodeMap}
		index := map[string]int{} // lookup only; never ranged over
		for k, v := range n.Map().All() {
			text, binary, err := stringKey(k, ruby34)
			if err != nil {
				return nil, err
			}
			kn, err := stringScalar(text, binary, ruby34)
			if err != nil {
				return nil, err
			}
			vn, err := lower(v, ruby34)
			if err != nil {
				return nil, err
			}
			id := keyIdentity(text, binary)
			if i, ok := index[id]; ok {
				out.entries[i].value = vn
				continue
			}
			index[id] = len(out.entries)
			out.entries = append(out.entries, entry{kn, vn})
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: a %s node", errUnrepresentable, n.Kind())
}

func plainScalar(s string) *node {
	return &node{scalar: scalarEvent{value: s, plain: true, style: styleAny}}
}

// stringScalar is YAMLTree#visit_String, of Psych 5.2.2 (Ruby 3.4) when
// ruby34 is set, else of Psych 5.1.2 (Ruby 3.3), which leaves "Y" and "N"
// plain.
func stringScalar(s string, binaryEncoding, ruby34 bool) (*node, error) {
	if !utf8.ValidString(s) && !binaryEncoding {
		return nil, fmt.Errorf("%w: a string that is not valid UTF-8", errUnrepresentable)
	}
	ev := scalarEvent{value: s, plain: true, quoted: true, style: stylePlain}
	switch {
	case binaryEncoding && !asciiOnly(s):
		ev.value = base64.StdEncoding.EncodeToString([]byte(s))
		ev.tag = "!binary"
		ev.style = styleLiteral
		ev.plain, ev.quoted = false, false
	case !binaryEncoding && !utf8.ValidString(s):
		return nil, fmt.Errorf("%w: a string that is not valid UTF-8", errUnrepresentable)
	case literalStyle(s):
		ev.style = styleLiteral
	case s == "<<":
		ev.style = styleSingle
		ev.tag = "tag:yaml.org,2002:str"
		ev.plain, ev.quoted = false, false
	case s == "y" || s == "n" || ruby34 && (s == "Y" || s == "N"):
		ev.style = styleDouble
	case startsWithNonWordNoQuote(s):
		ev.style = styleDouble
	default:
		isStr, err := tokenizesAsString(s, ruby34)
		if err != nil {
			return nil, err
		}
		if !isStr || octalLike89(s) {
			ev.style = styleSingle
		}
	}
	return &node{scalar: ev}, nil
}

func asciiOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// octalLike89 is /\A0[0-7]*[89]/.
func octalLike89(s string) bool {
	if s == "" || s[0] != '0' {
		return false
	}
	i := 1
	for i < len(s) && s[i] >= '0' && s[i] <= '7' {
		i++
	}
	return i < len(s) && (s[i] == '8' || s[i] == '9')
}

// keyIdentity is the hash identity of a stringified key: Ruby's eql? on
// Strings ignores the encoding of ASCII-only strings, so a binary key differs
// from a UTF-8 one only when it holds non-ASCII bytes.
func keyIdentity(text string, binary bool) string {
	if binary && !asciiOnly(text) {
		return "b" + text
	}
	return "s" + text
}
