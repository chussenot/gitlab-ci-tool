// Upstream: lib/ci/inputs/base_input.rb
// Upstream: gems/gitlab-utils/lib/gitlab/json.rb

package inputs

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/inspect"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// errUnsure is a coercion the tool cannot decide: what Oj (in :rails mode)
// returns differs from strict JSON in ways not reproduced (leading zeros,
// NaN, comments, BigDecimal for long decimals).
var errUnsure = errors.New("inputs: JSON coercion not reproduced")

// maxCertainDigits is the most significant digits of a decimal Oj is known
// to load as a Float; it loads longer ones as BigDecimal (bigdecimal_load:
// :auto), whose exact rule is not reproduced.
const maxCertainDigits = 15

// coerceJSON is BaseInput#coerced_value for a non-nil value: Gitlab::Json.parse
// of value.to_s, or the value itself when that is not JSON. A binary String
// that is JSON is decided when it is ASCII only. For a value that
// is not a String the result is the value itself: its to_s is Ruby's inspect,
// which parses back to an equal value or not at all, except for decimals Oj
// would load as BigDecimal and binary Strings (errUnsure).
func coerceJSON(v *tree.Node) (*tree.Node, error) {
	if v.Kind() != tree.KindStr && v.Kind() != tree.KindBytes {
		if unsureInspect(v) {
			return nil, errUnsure
		}
		return v, nil
	}
	text := tree.TextOf(v, false) // the bytes of a binary String too
	s := text.String()
	out, err := ojLoad(s, tree.Meta{Span: v.Span(), Deriv: v.Derivation()})
	if errors.Is(err, errNotJSON) {
		return v, nil // rescue JSON::ParserError
	}
	if text.IsBinary() {
		return nil, errUnsure // non-ASCII bytes that parse: not recorded
	}
	return out, err
}

// unsureInspect reports a value whose to_s, parsed as JSON, may give a
// different value: a long decimal or a binary String, anywhere in it.
func unsureInspect(v *tree.Node) bool {
	switch v.Kind() {
	case tree.KindFloat:
		f, _ := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
		s, _ := inspect.ToS(v, false)
		m, _, _ := strings.Cut(s, "e")
		return sigDigits(m) > maxCertainDigits
	case tree.KindBytes:
		return true
	case tree.KindSeq:
		for _, it := range v.ItemSlice() {
			if unsureInspect(it) {
				return true
			}
		}
	case tree.KindMap:
		for k, x := range v.Map().All() {
			if unsureInspect(k) || unsureInspect(x) {
				return true
			}
		}
	}
	return false
}

// sigDigits counts the digits of a decimal mantissa ("-0.0120" has 4), sign,
// point and leading zeros left out.
func sigDigits(m string) int {
	d := strings.TrimLeft(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, m), "0")
	return len(d)
}

// errNotJSON is a string Oj rejects: Gitlab::Json.parse raises
// JSON::ParserError.
var errNotJSON = errors.New("inputs: not JSON")

// lenientWords start the words Oj reads as a literal (true, false, null, and
// NaN and Infinity, in any case): a text starting with one is not decided.
var lenientWords = []string{"true", "false", "null", "nan", "inf"}

// surrogate is a \u escape of a UTF-16 surrogate, which Go and Oj decode
// differently.
var surrogate = regexp.MustCompile(`(?i)\\ud[89a-f]`)

// ojLoad is Oj.load(s, mode: :rails) as Gitlab::Json.parse calls it: the
// value of a strict JSON text, errNotJSON for a text Oj certainly rejects, or
// errUnsure. Objects keep their key order, with String keys.
func ojLoad(s string, m tree.Meta) (*tree.Node, error) {
	t := strings.Trim(s, " \t\n\r")
	if t == "" {
		return nil, errNotJSON
	}
	if !json.Valid([]byte(t)) {
		// Oj certainly rejects a text whose first character starts no JSON
		// value and none of its extensions (numbers with a sign, a point or
		// leading zeros, NaN, Infinity, comments).
		c := t[0]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if !letter && c < 0x80 && !strings.ContainsRune("#$%&'()*:;<=>?@\\^_`|~!,", rune(c)) {
			return nil, errUnsure
		}
		lower := strings.ToLower(t)
		for _, w := range lenientWords {
			if strings.HasPrefix(lower, w) {
				return nil, errUnsure
			}
		}
		return nil, errNotJSON
	}
	if surrogate.MatchString(t) {
		return nil, errUnsure
	}
	dec := json.NewDecoder(strings.NewReader(t))
	dec.UseNumber()
	return jsonValue(dec, m)
}

// jsonValue reads one value of a valid JSON text from dec.
func jsonValue(dec *json.Decoder, m tree.Meta) (*tree.Node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, errUnsure
	}
	switch x := tok.(type) {
	case nil:
		return tree.NewNull(m), nil
	case bool:
		return tree.NewBool(x, m), nil
	case string:
		return tree.NewStr(x, m), nil
	case json.Number:
		return jsonNumber(string(x), m)
	case json.Delim:
		if x == '[' {
			var items []*tree.Node
			for dec.More() {
				it, err := jsonValue(dec, m)
				if err != nil {
					return nil, err
				}
				items = append(items, it)
			}
			if _, err := dec.Token(); err != nil && !errors.Is(err, io.EOF) {
				return nil, errUnsure
			}
			return tree.NewSeq(items, m), nil
		}
		b := tree.NewMapBuilder(0)
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, errUnsure
			}
			ks, _ := k.(string)
			v, err := jsonValue(dec, m)
			if err != nil {
				return nil, err
			}
			b.Set(tree.NewStr(ks, m), v)
		}
		if _, err := dec.Token(); err != nil && !errors.Is(err, io.EOF) {
			return nil, errUnsure
		}
		return b.Node(m), nil
	}
	return nil, errUnsure
}

// jsonNumber is a JSON number as Oj loads it: an Integer, or a Float when
// it has a fraction or an exponent. A decimal past maxCertainDigits, or one
// that overflows or underflows a Float, is not decided.
func jsonNumber(s string, m tree.Meta) (*tree.Node, error) {
	if !strings.ContainsAny(s, ".eE") {
		i, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return nil, errUnsure
		}
		if i.IsInt64() {
			return tree.NewInt(i.Int64(), m), nil
		}
		return tree.NewBigInt(i, m), nil
	}
	mant, _, _ := strings.Cut(strings.ToLower(s), "e")
	if sigDigits(mant) > maxCertainDigits {
		return nil, errUnsure
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || f == 0 && sigDigits(mant) > 0 {
		return nil, errUnsure
	}
	return tree.NewFloat(f, m), nil
}
