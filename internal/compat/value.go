package compat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Kind is the type of a [Value]. The zero Kind is JSON null.
type Kind int

// The kinds of Value. The last four are the oracle's tagged encodings of what
// JSON cannot carry: {"$sym": "x"}, {"$float": "inf"}, {"$bytes": "<base64>"},
// {"$bigint": "<digits>"}.
const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
	Sym
	Float
	Bytes
	BigInt
)

// Member is one key of an object, in source order.
type Member struct {
	Key   string
	Value Value
}

// Value is a JSON value that keeps object key order, which GitLab's output
// makes observable. Build one with the constructors below or [ParseValue].
type Value struct {
	Kind    Kind
	Bool    bool
	Str     string // Number: the literal; String, Sym, Bytes (base64), BigInt (digits): the text; Float: inf, -inf or nan
	Items   []Value
	Members []Member
}

// NewBool returns a boolean Value.
func NewBool(b bool) Value { return Value{Kind: Bool, Bool: b} }

// NewNumber returns a number Value from its decimal literal, e.g. "42" or "1.5".
func NewNumber(lit string) Value { return Value{Kind: Number, Str: lit} }

// NewString returns a string Value.
func NewString(s string) Value { return Value{Kind: String, Str: s} }

// NewSym returns a Ruby Symbol Value.
func NewSym(name string) Value { return Value{Kind: Sym, Str: name} }

// NewFloat returns a non-finite float Value; kind is "inf", "-inf" or "nan".
func NewFloat(kind string) Value { return Value{Kind: Float, Str: kind} }

// NewBytes returns a binary string Value.
func NewBytes(b []byte) Value { return Value{Kind: Bytes, Str: base64.StdEncoding.EncodeToString(b)} }

// NewBigInt returns an integer Value beyond 64 bits from its decimal digits.
func NewBigInt(digits string) Value { return Value{Kind: BigInt, Str: digits} }

// NewArray returns an array Value.
func NewArray(items ...Value) Value { return Value{Kind: Array, Items: items} }

// NewObject returns an object Value with the members in the given order.
func NewObject(members ...Member) Value { return Value{Kind: Object, Members: members} }

// Get returns the member with the given key.
func (v Value) Get(key string) (Value, bool) {
	for _, m := range v.Members {
		if m.Key == key {
			return m.Value, true
		}
	}
	return Value{}, false
}

var bigintRE = regexp.MustCompile(`^-?[0-9]+$`)

// ParseValue decodes one JSON value, keeping object key order and resolving
// the tagged encodings. Duplicate object keys, malformed tags and trailing
// data are errors, and so is nesting beyond encoding/json's 10000 levels, far
// deeper than any recording (the oracle's Psych cannot parse 1500).
func ParseValue(data []byte) (Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return Value{}, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Value{}, errors.New("json: trailing data after the value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return Value{}, fmt.Errorf("json: %w", err)
	}
	switch t := tok.(type) {
	case nil:
		return Value{}, nil
	case bool:
		return NewBool(t), nil
	case json.Number:
		return NewNumber(t.String()), nil
	case string:
		return NewString(t), nil
	case json.Delim:
		if t == '[' {
			arr := Value{Kind: Array, Items: []Value{}}
			for dec.More() {
				item, err := decodeValue(dec)
				if err != nil {
					return Value{}, err
				}
				arr.Items = append(arr.Items, item)
			}
			_, err := dec.Token()
			return arr, err
		}
		obj := Value{Kind: Object, Members: []Member{}}
		seen := map[string]bool{}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return Value{}, err
			}
			key := kt.(string)
			if seen[key] {
				return Value{}, fmt.Errorf("json: duplicate object key %q", key)
			}
			seen[key] = true
			val, err := decodeValue(dec)
			if err != nil {
				return Value{}, err
			}
			obj.Members = append(obj.Members, Member{key, val})
		}
		if _, err := dec.Token(); err != nil {
			return Value{}, err
		}
		return untag(obj)
	}
	return Value{}, fmt.Errorf("json: unexpected token %v", tok)
}

// BinaryKey returns the bytes of a non-ASCII binary object key, written
// "$bytes:<base64>" (docs/reference/fixture-format.md), and whether key is one.
func BinaryKey(key string) ([]byte, bool) {
	s, ok := strings.CutPrefix(key, "$bytes:")
	if !ok {
		return nil, false
	}
	b, err := base64.StdEncoding.DecodeString(s)
	return b, err == nil
}

// untag turns a one-key object with a reserved key into its tagged kind.
func untag(obj Value) (Value, error) {
	if len(obj.Members) != 1 {
		return obj, nil
	}
	m := obj.Members[0]
	switch m.Key {
	case "$sym", "$float", "$bytes", "$bigint":
	default:
		return obj, nil
	}
	if m.Value.Kind != String {
		return Value{}, fmt.Errorf("json: %s must carry a string", m.Key)
	}
	s := m.Value.Str
	switch m.Key {
	case "$sym":
		return NewSym(s), nil
	case "$float":
		if s != "inf" && s != "-inf" && s != "nan" {
			return Value{}, fmt.Errorf("json: $float must be inf, -inf or nan, got %q", s)
		}
		return NewFloat(s), nil
	case "$bytes":
		if _, err := base64.StdEncoding.DecodeString(s); err != nil {
			return Value{}, fmt.Errorf("json: $bytes is not base64: %w", err)
		}
		return Value{Kind: Bytes, Str: s}, nil
	}
	if !bigintRE.MatchString(s) {
		return Value{}, fmt.Errorf("json: $bigint must be decimal digits, got %q", s)
	}
	return NewBigInt(s), nil
}

// Equal reports whether two values are identical, object key order included.
func (v Value) Equal(o Value) bool { return Diff(v, o) == "" }

// Diff returns "" when want and got are identical, else a one-line description
// of the first difference, with its path from the root ("$") in jq style:
// $.build.script[1]. Objects are compared key by key in want's order; a
// different order of the same keys is a difference too.
func Diff(want, got Value) string { return diff("$", want, got) }

func diff(path string, want, got Value) string {
	if want.Kind != got.Kind {
		return fmt.Sprintf("%s: want %s, got %s", path, want.describe(), got.describe())
	}
	switch want.Kind {
	case Null:
	case Bool:
		if want.Bool != got.Bool {
			return fmt.Sprintf("%s: want %s, got %s", path, want.describe(), got.describe())
		}
	case Number:
		if !sameNumber(want.Str, got.Str) {
			return fmt.Sprintf("%s: want %s, got %s", path, want.describe(), got.describe())
		}
	case Array:
		for i := 0; i < len(want.Items) && i < len(got.Items); i++ {
			if d := diff(fmt.Sprintf("%s[%d]", path, i), want.Items[i], got.Items[i]); d != "" {
				return d
			}
		}
		if len(want.Items) != len(got.Items) {
			return fmt.Sprintf("%s: want %d elements, got %d", path, len(want.Items), len(got.Items))
		}
	case Object:
		for _, m := range want.Members {
			g, ok := got.Get(m.Key)
			if !ok {
				return fmt.Sprintf("%s: missing key %q", path, m.Key)
			}
			if d := diff(path+keyPath(m.Key), m.Value, g); d != "" {
				return d
			}
		}
		for _, m := range got.Members {
			if _, ok := want.Get(m.Key); !ok {
				return fmt.Sprintf("%s: unexpected key %q", path, m.Key)
			}
		}
		for i := range want.Members {
			if want.Members[i].Key != got.Members[i].Key {
				return fmt.Sprintf("%s: key order differs at position %d: want %q, got %q", path, i, want.Members[i].Key, got.Members[i].Key)
			}
		}
	default: // String, Sym, Float, Bytes, BigInt: the text decides
		if want.Str != got.Str {
			return fmt.Sprintf("%s: want %s, got %s", path, want.describe(), got.describe())
		}
	}
	return ""
}

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

func keyPath(k string) string {
	if plainKey.MatchString(k) {
		return "." + k
	}
	return fmt.Sprintf("[%q]", k)
}

// sameNumber compares two JSON number literals the way the oracle's types
// distinguish them: a literal with a fraction or an exponent is a Ruby Float
// (Ruby always writes one, 1.0 or 1.0e+20), any other an Integer. An Integer
// never equals a Float, so 1 and 1.0 differ; two Integers compare by value,
// and so do two Floats, as IEEE doubles.
func sameNumber(a, b string) bool {
	if a == b {
		return true
	}
	fa, fb := isFloatLiteral(a), isFloatLiteral(b)
	if fa != fb {
		return false
	}
	if fa {
		x, err1 := strconv.ParseFloat(a, 64)
		y, err2 := strconv.ParseFloat(b, 64)
		return err1 == nil && err2 == nil && x == y
	}
	x, ok1 := new(big.Int).SetString(a, 10)
	y, ok2 := new(big.Int).SetString(b, 10)
	return ok1 && ok2 && x.Cmp(y) == 0
}

func isFloatLiteral(lit string) bool { return strings.ContainsAny(lit, ".eE") }

// describe renders a value for a failure message: compact, truncated.
func (v Value) describe() string {
	s := v.render()
	if r := []rune(s); len(r) > 80 {
		s = string(r[:77]) + "..."
	}
	return s
}

func (v Value) render() string {
	switch v.Kind {
	case Null:
		return "null"
	case Bool:
		return fmt.Sprint(v.Bool)
	case Number:
		return v.Str
	case String:
		return fmt.Sprintf("%q", v.Str)
	case Sym:
		return ":" + v.Str
	case Float:
		return "float(" + v.Str + ")"
	case Bytes:
		return "bytes(" + v.Str + ")"
	case BigInt:
		return "bigint(" + v.Str + ")"
	case Array:
		parts := make([]string, len(v.Items))
		for i, it := range v.Items {
			parts[i] = it.render()
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	parts := make([]string, len(v.Members))
	for i, m := range v.Members {
		parts[i] = fmt.Sprintf("%q: %s", m.Key, m.Value.render())
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
