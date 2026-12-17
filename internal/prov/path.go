package prov

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Segment is one step of a Path: a map key (by its string form) or a
// sequence index. The zero Segment is the key "".
type Segment struct {
	key     string
	index   int
	isIndex bool
}

// KeySegment returns the segment for map key k. k is the key's string form:
// GitLab symbolises keys, so a YAML key 1 or true is addressed as "1" or
// "true".
func KeySegment(k string) Segment { return Segment{key: k} }

// IndexSegment returns the segment for sequence index i (0-based). It panics
// if i is negative.
func IndexSegment(i int) Segment {
	if i < 0 {
		panic(fmt.Sprintf("prov: negative path index %d", i))
	}
	return Segment{index: i, isIndex: true}
}

// IsIndex reports whether the segment is a sequence index.
func (s Segment) IsIndex() bool { return s.isIndex }

// Key returns the map key, or "" for an index segment.
func (s Segment) Key() string { return s.key }

// Index returns the sequence index, or -1 for a key segment.
func (s Segment) Index() int {
	if !s.isIndex {
		return -1
	}
	return s.index
}

// String returns the key as is, or the index in decimal.
func (s Segment) String() string {
	if s.isIndex {
		return strconv.Itoa(s.index)
	}
	return s.key
}

// Path addresses a value in a configuration tree as a list of segments from
// the root. The zero Path is the root (no segments).
//
// A Path is immutable: builders return a new Path and never share writable
// storage with the receiver, so paths can be extended from a common prefix
// concurrently. Compare paths with Equal, not ==.
//
// Paths are names, not identities: a job's path changes under parallel:matrix
// expansion. Identity lives in tree nodes and derivations.
//
// A Path renders in three forms:
//
//   - GitLab: keys joined by ":" with indexes dropped, as GitLab builds error
//     locations: build.rules[0].if → "build:rules:if". This is the literal
//     join of the path; entry-specific location names that GitLab adds
//     ("jobs:" before a job name, "rules:rule") are the entry layer's job.
//   - JSON Pointer (RFC 6901): "/build/rules/0/if", with "~" escaped as "~0"
//     and "/" as "~1". The root is "".
//   - dotted, for CLI arguments and our own messages: "build.rules[0].if".
//     See Dotted for the quoting rules; ParsePath parses it back.
type Path struct {
	segs []Segment
}

// NewPath returns the path made of segs (copied).
func NewPath(segs ...Segment) Path { return Path{}.Append(segs...) }

// KeyPath returns the path made of the given map keys, a convenience for
// NewPath(KeySegment(k0), KeySegment(k1), …).
func KeyPath(keys ...string) Path {
	segs := make([]Segment, len(keys))
	for i, k := range keys {
		segs[i] = KeySegment(k)
	}
	return Path{segs: segs}
}

// Len returns the number of segments.
func (p Path) Len() int { return len(p.segs) }

// IsRoot reports whether p has no segments.
func (p Path) IsRoot() bool { return len(p.segs) == 0 }

// At returns segment i. It panics if i is out of range.
func (p Path) At(i int) Segment { return p.segs[i] }

// Segments returns a copy of the segments.
func (p Path) Segments() []Segment { return append([]Segment(nil), p.segs...) }

// Last returns the final segment and true, or the zero Segment and false for
// the root.
func (p Path) Last() (Segment, bool) {
	if len(p.segs) == 0 {
		return Segment{}, false
	}
	return p.segs[len(p.segs)-1], true
}

// Append returns p followed by segs. p is not modified.
func (p Path) Append(segs ...Segment) Path {
	if len(segs) == 0 {
		return p
	}
	out := make([]Segment, len(p.segs), len(p.segs)+len(segs))
	copy(out, p.segs)
	return Path{segs: append(out, segs...)}
}

// Join returns p followed by the segments of q.
func (p Path) Join(q Path) Path { return p.Append(q.segs...) }

// Key returns p followed by the map key k.
func (p Path) Key(k string) Path { return p.Append(KeySegment(k)) }

// Index returns p followed by sequence index i. It panics if i is negative.
func (p Path) Index(i int) Path { return p.Append(IndexSegment(i)) }

// Parent returns p without its last segment. The parent of the root is the
// root.
func (p Path) Parent() Path {
	if len(p.segs) == 0 {
		return p
	}
	return Path{segs: p.segs[: len(p.segs)-1 : len(p.segs)-1]}
}

// Equal reports whether p and q have the same segments.
func (p Path) Equal(q Path) bool {
	if len(p.segs) != len(q.segs) {
		return false
	}
	for i := range p.segs {
		if p.segs[i] != q.segs[i] {
			return false
		}
	}
	return true
}

// HasPrefix reports whether q is a prefix of p (every path has the root as
// prefix, and p is a prefix of itself).
func (p Path) HasPrefix(q Path) bool {
	return len(q.segs) <= len(p.segs) && Path{segs: p.segs[:len(q.segs)]}.Equal(q)
}

// GitLab returns the GitLab form: keys joined by ":", indexes dropped
// ("build:rules:if"). Keys are not escaped; GitLab's form is ambiguous when
// a key contains ":". The root renders as "".
func (p Path) GitLab() string {
	var b strings.Builder
	for _, s := range p.segs {
		if s.isIndex {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(':')
		}
		b.WriteString(s.key)
	}
	return b.String()
}

// JSONPointer returns the RFC 6901 form: "/" before each segment, "~"
// escaped as "~0" and "/" as "~1", indexes in decimal ("/build/rules/0/if").
// The root renders as "".
func (p Path) JSONPointer() string {
	var b strings.Builder
	for _, s := range p.segs {
		b.WriteByte('/')
		if s.isIndex {
			b.WriteString(strconv.Itoa(s.index))
			continue
		}
		for i := 0; i < len(s.key); i++ {
			switch c := s.key[i]; c {
			case '~':
				b.WriteString("~0")
			case '/':
				b.WriteString("~1")
			default:
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

// Dotted returns the dotted form: keys separated by ".", indexes as "[N]"
// directly after the preceding segment ("build.rules[0].if", "[2].local" for
// a path starting with an index). The root renders as "".
//
// A key is written bare when it is non-empty, valid UTF-8, and made only of
// printable characters (strconv.IsPrint) other than space, ".", "[", "]",
// '"' and "\". Any other key is written as a Go double-quoted string
// (strconv.Quote): "" for the empty key, "a.b" for a key containing a dot,
// "my job" for a key with a space, and \" and \\ escaped inside. A key that
// looks like a number ("0") is still a key, written bare; only "[0]" is an
// index. ParsePath(p.Dotted()) returns a path Equal to p for every p.
func (p Path) Dotted() string {
	var b strings.Builder
	for i, s := range p.segs {
		if s.isIndex {
			b.WriteByte('[')
			b.WriteString(strconv.Itoa(s.index))
			b.WriteByte(']')
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		if isBareKey(s.key) {
			b.WriteString(s.key)
		} else {
			b.WriteString(strconv.Quote(s.key))
		}
	}
	return b.String()
}

// String returns the dotted form (see Dotted).
func (p Path) String() string { return p.Dotted() }

// MarshalText implements encoding.TextMarshaler with the dotted form.
func (p Path) MarshalText() ([]byte, error) { return []byte(p.Dotted()), nil }

// UnmarshalText implements encoding.TextUnmarshaler with ParsePath.
func (p *Path) UnmarshalText(b []byte) error {
	v, err := ParsePath(string(b))
	if err != nil {
		return err
	}
	*p = v
	return nil
}

func isBareKey(k string) bool {
	if k == "" || !utf8.ValidString(k) {
		return false
	}
	for _, r := range k {
		if !isBareRune(r) {
			return false
		}
	}
	return true
}

func isBareRune(r rune) bool {
	switch r {
	case ' ', '.', '[', ']', '"', '\\':
		return false
	}
	return strconv.IsPrint(r)
}

// PathError is the error ParsePath returns.
type PathError struct {
	// Input is the text being parsed.
	Input string
	// Offset is the byte offset in Input where parsing failed.
	Offset int
	// Reason describes the problem.
	Reason string
}

// Error returns "prov: invalid path <input> at offset N: <reason>".
func (e *PathError) Error() string {
	return fmt.Sprintf("prov: invalid path %q at offset %d: %s", e.Input, e.Offset, e.Reason)
}

// ParsePath parses the dotted form produced by Path.Dotted:
//
//	path    = "" | first { "." key | index }
//	first   = key | index
//	key     = bare | quoted
//	bare    = 1*( printable character except space . [ ] " \ )
//	quoted  = Go double-quoted string literal (strconv.Unquote)
//	index   = "[" ( "0" | nonzero-digit *digit ) "]"
//
// An index has no sign and no leading zeros. The empty string is the root.
// Errors are *PathError.
func ParsePath(s string) (Path, error) {
	var segs []Segment
	i := 0
	fail := func(at int, format string, args ...any) (Path, error) {
		return Path{}, &PathError{Input: s, Offset: at, Reason: fmt.Sprintf(format, args...)}
	}
	for i < len(s) {
		switch {
		case s[i] == '[':
			j := strings.IndexByte(s[i:], ']')
			if j < 0 {
				return fail(i, "unterminated index")
			}
			digits := s[i+1 : i+j]
			if digits == "" || (len(digits) > 1 && digits[0] == '0') || strings.TrimLeft(digits, "0123456789") != "" {
				return fail(i+1, "index must be a non-negative decimal integer without leading zeros")
			}
			n, err := strconv.Atoi(digits)
			if err != nil {
				return fail(i+1, "index out of range")
			}
			segs = append(segs, IndexSegment(n))
			i += j + 1
			continue
		case len(segs) > 0:
			if s[i] != '.' {
				return fail(i, "expected \".\" or \"[\" after a segment")
			}
			i++
		}
		// A key starts at i.
		if i >= len(s) {
			return fail(i, "missing key after \".\"")
		}
		if s[i] == '"' {
			end, ok := quotedEnd(s, i)
			if !ok {
				return fail(i, "unterminated quoted key")
			}
			k, err := strconv.Unquote(s[i:end])
			if err != nil {
				return fail(i, "invalid quoted key: %v", err)
			}
			segs = append(segs, KeySegment(k))
			i = end
			continue
		}
		start := i
		for i < len(s) {
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == '.' || r == '[' {
				break
			}
			if (r == utf8.RuneError && size == 1) || !isBareRune(r) {
				return fail(i, "character %q must be quoted", s[i:i+size])
			}
			i += size
		}
		if i == start {
			return fail(i, "empty key must be quoted as \"\"")
		}
		segs = append(segs, KeySegment(s[start:i]))
	}
	return Path{segs: segs}, nil
}

// quotedEnd returns the offset just past the closing quote of the
// double-quoted string starting at s[i].
func quotedEnd(s string, i int) (int, bool) {
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case '"':
			return j + 1, true
		}
	}
	return 0, false
}
