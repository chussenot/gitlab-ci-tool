package entry

import (
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The Ruby and ActiveSupport string and object semantics GitLab's messages
// depend on.

// isNil reports whether n is Ruby nil: no node, or a null.
func isNil(n *tree.Node) bool { return n == nil || n.Kind() == tree.KindNull }

// isString reports whether n is a Ruby String (binary strings included).
func isString(n *tree.Node) bool {
	if n == nil {
		return false
	}
	k := n.Kind()
	return k == tree.KindStr || k == tree.KindBytes || k == tree.KindTmpl
}

func isKind(n *tree.Node, k tree.Kind) bool { return n != nil && n.Kind() == k }

// Blank is ActiveSupport's Object#blank? (see blank), for entry classes.
func Blank(n *tree.Node) bool { return blank(n) }

// blank is ActiveSupport's Object#blank?: nil, false, a String of only
// whitespace ([[:space:]]), an empty Symbol, Array or Hash.
func blank(n *tree.Node) bool {
	if isNil(n) {
		return true
	}
	switch n.Kind() {
	case tree.KindBool:
		v, _ := n.Bool()
		return !v
	case tree.KindStr, tree.KindTmpl, tree.KindBytes:
		s, _ := n.Text()
		return strings.TrimFunc(s, unicode.IsSpace) == ""
	case tree.KindSym:
		s, _ := n.Sym()
		return s == ""
	case tree.KindSeq, tree.KindMap:
		return n.Len() == 0
	}
	return false
}

// toS is Ruby's to_s, as string interpolation calls it.
func toS(n *tree.Node) string {
	if isNil(n) {
		return ""
	}
	return tree.KeyString(n)
}

// join is Ruby's Array#join(sep): nested arrays are joined recursively with
// the same separator, nil is "", everything else is to_s.
func join(items []*tree.Node, sep string) string {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		if isKind(it, tree.KindSeq) {
			parts = append(parts, join(it.ItemSlice(), sep))
			continue
		}
		parts = append(parts, toS(it))
	}
	return strings.Join(parts, sep)
}

// keysOf is `value.try(:keys).to_a`: the keys of a Hash, none otherwise.
func keysOf(n *tree.Node) []*tree.Node {
	if !isKind(n, tree.KindMap) {
		return nil
	}
	var keys []*tree.Node
	for k := range n.Map().Keys() {
		keys = append(keys, k)
	}
	return keys
}

// symIn reports whether key is the Symbol of one of names (Array#include?
// of symbols, which compares with ==).
func symIn(key *tree.Node, names []string) bool {
	s, ok := key.Sym()
	if !ok {
		return false
	}
	for _, n := range names {
		if n == s {
			return true
		}
	}
	return false
}

// downcase is Ruby's String#downcase on UTF-8 text: full Unicode case
// mapping without the final-sigma rule, İ becoming "i̇". Invalid bytes are
// kept (Ruby would raise; GitLab never sees them, the loader rejects them).
func downcase(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteByte(s[i])
		case r == 'İ':
			b.WriteString("i\u0307")
		default:
			b.WriteRune(unicode.ToLower(r))
		}
		i += size
	}
	return b.String()
}

// humanize is ActiveSupport's humanize as ActiveModel's full_message uses it
// on an attribute name, up to case (every message is downcased afterwards):
// "." and "_" become spaces, leading whitespace goes, a trailing " id" of a
// name ending in "_id" goes.
func humanize(attr string) string {
	s := strings.ReplaceAll(strings.ReplaceAll(attr, ".", "_"), "_", " ")
	s = strings.TrimLeft(s, " \t\n\v\f\r\x00")
	if strings.HasSuffix(attr, "_id") {
		s = strings.TrimSuffix(s, " id")
	}
	return s
}

var (
	underscoreAcronym = regexp.MustCompile(`([A-Z\d]+)([A-Z][a-z])`)
	underscoreWord    = regexp.MustCompile(`([a-z\d])([A-Z])`)
)

// className is `self.class.name.demodulize.underscore.humanize.downcase`, the
// location of a node without a key.
func className(name string) string {
	s := underscoreAcronym.ReplaceAllString(name, "${1}_${2}")
	s = underscoreWord.ReplaceAllString(s, "${1}_${2}")
	return downcase(humanize(strings.ReplaceAll(s, "-", "_")))
}

// underscore is ActiveSupport's underscore of a demodulized class name, the
// key ComposableArray gives its items ("Cache" → "cache").
func underscore(name string) string {
	s := underscoreAcronym.ReplaceAllString(name, "${1}_${2}")
	s = underscoreWord.ReplaceAllString(s, "${1}_${2}")
	return strings.ToLower(strings.ReplaceAll(s, "-", "_"))
}

// rubyClass is a Ruby class a type check names.
type rubyClass struct {
	name string
	is   func(*tree.Node) bool
}

// The classes GitLab's entries check with `type:`.
var (
	ClassHash    = rubyClass{"Hash", func(n *tree.Node) bool { return isKind(n, tree.KindMap) }}
	ClassArray   = rubyClass{"Array", func(n *tree.Node) bool { return isKind(n, tree.KindSeq) }}
	ClassString  = rubyClass{"String", isString}
	ClassInteger = rubyClass{"Integer", func(n *tree.Node) bool { return isKind(n, tree.KindInt) }}
	ClassSymbol  = rubyClass{"Symbol", func(n *tree.Node) bool { return isKind(n, tree.KindSym) }}
)

// asciiCaseEqual is Ruby's String#casecmp == 0: ASCII letters fold, nothing
// else does.
func asciiCaseEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// number is a parsed numeric value: an integer or a float.
type number struct {
	isInt bool
	i     *big.Int
	f     float64
}

func (x number) cmp(y int64) int {
	if x.isInt {
		return x.i.Cmp(big.NewInt(y))
	}
	return new(big.Float).SetFloat64(x.f).Cmp(new(big.Float).SetInt64(y))
}

// kernelFloat is Ruby 3.4's Kernel#Float on a String: decimal or scientific
// notation (".5", "1." and "1.e5" included), surrounding whitespace, and
// underscores each between two digits; out of range is ±Infinity. Hexadecimal
// is handled by the caller; Ruby rejects the other prefixes, Inf and NaN.
func kernelFloat(s string) (float64, bool) {
	s = strings.Trim(s, " \t\n\v\f\r")
	for i := 0; i < len(s); i++ {
		if s[i] == '_' && (i == 0 || i == len(s)-1 || !isDigit(s[i-1]) || !isDigit(s[i+1])) {
			return 0, false
		}
	}
	t := strings.ReplaceAll(s, "_", "")
	for _, r := range t {
		if !strings.ContainsRune("0123456789+-.eE", r) {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	return f, err == nil || errors.Is(err, strconv.ErrRange)
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }
