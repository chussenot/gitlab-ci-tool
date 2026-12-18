// Upstream: gems/gitlab-utils/lib/gitlab/utils/deep_size.rb

package yamlx

// Gitlab::Utils::DeepSize over the loaded value, with an estimate of
// ObjectSpace.memsize_of for each Ruby object (Ruby 3.4.13, 64-bit,
// variable-width allocation), measured against the oracle
// (testdata/golden/*.jsonl, field memsize). shortcut: Ruby 3.3.14 differs by
// 2-5% on the same goldens, inside the limit's margin, and is not modelled;
// model it if a case near max_yaml_size_bytes differs between the Rubies.
//
// DeepSize adds memsize_of(object) for every value and every hash key it
// meets, aliases at every occurrence, and raises as soon as the sum exceeds
// max_yaml_size_bytes or the container nesting (the root counting as 1)
// exceeds max_yaml_depth. It does not look inside a !reference object.

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// infSize stands for "more than any limit": a container that contains
// itself, which DeepSize walks until a limit stops it.
const infSize = math.MaxInt64 / 4

// sizeVerdict is DeepSize's answer.
type sizeVerdict int

const (
	sizeOK sizeVerdict = iota
	sizeTooBig
	sizeTooDeep
)

// deepSizer walks a value as DeepSize does.
type deepSizer struct {
	maxSize  int64
	maxDepth int
	// placeholders maps an alias to a collection still being built to that
	// collection: in Ruby, the collection itself.
	placeholders map[*tree.Node]*progress
	bytesCap     map[*tree.Node]int
	// staticSyms counts every Symbol as one the interpreter knew (tests
	// bracket the estimate with it).
	staticSyms bool
	memo       map[*tree.Node]subtotal
	onStack    map[*tree.Node]bool
	size       int64
}

// subtotal is what walking a value adds: its memsize sum and its container
// depth (0 for a scalar).
type subtotal struct {
	size  int64
	depth int
}

func satAdd(a, b int64) int64 {
	if a >= infSize-b {
		return infSize
	}
	return a + b
}

// resolve returns the Ruby object n stands for.
func (s *deepSizer) resolve(n *tree.Node) *tree.Node {
	if p, ok := s.placeholders[n]; ok && p.final != nil {
		return p.final
	}
	return n.Resolve()
}

// children lists what DeepSize walks inside v: array items, or hash keys
// and values in order.
func children(v *tree.Node) []*tree.Node {
	switch v.Kind() {
	case tree.KindSeq:
		return v.ItemSlice()
	case tree.KindMap:
		m := v.Map()
		out := make([]*tree.Node, 0, 2*m.Len())
		for i := range m.Len() {
			e := m.At(i)
			out = append(out, e.Key, e.Value)
		}
		return out
	}
	return nil
}

// total computes the subtotal of v, memoised; a value inside itself is
// infinite.
func (s *deepSizer) total(v *tree.Node) subtotal {
	if t, ok := s.memo[v]; ok {
		return t
	}
	if s.onStack[v] {
		return subtotal{infSize, infSize}
	}
	t := subtotal{size: s.memsize(v, false)}
	if k := v.Kind(); k == tree.KindSeq || k == tree.KindMap {
		s.onStack[v] = true
		t.depth = 1
		for i, c := range children(v) {
			ct := s.child(c, k == tree.KindMap && i%2 == 0)
			t.size = satAdd(t.size, ct.size)
			if ct.depth >= infSize {
				t.depth = infSize
			} else {
				t.depth = max(t.depth, 1+ct.depth)
			}
		}
		delete(s.onStack, v)
	}
	s.memo[v] = t
	return t
}

// child is the subtotal of c, a hash key when key is set.
func (s *deepSizer) child(c *tree.Node, key bool) subtotal {
	c = s.resolve(c)
	switch c.Kind() {
	case tree.KindSeq, tree.KindMap:
		return s.total(c)
	}
	return subtotal{size: s.memsize(c, key)}
}

// walk is DeepSize#add_object at nesting depth (containers entered so
// far). It returns the first limit exceeded, in DeepSize's order.
func (s *deepSizer) walk(v *tree.Node, key bool, depth int) sizeVerdict {
	s.size = satAdd(s.size, s.memsize(v, key))
	if s.size > s.maxSize {
		return sizeTooBig
	}
	k := v.Kind()
	if k != tree.KindSeq && k != tree.KindMap {
		return sizeOK
	}
	depth++
	if depth > s.maxDepth {
		return sizeTooDeep
	}
	for i, c := range children(v) {
		isKey := k == tree.KindMap && i%2 == 0
		t := s.child(c, isKey)
		if satAdd(s.size, t.size) <= s.maxSize && t.depth < infSize && depth+t.depth <= s.maxDepth {
			s.size += t.size
			continue
		}
		if r := s.walk(s.resolve(c), isKey, depth); r != sizeOK {
			return r
		}
	}
	return sizeOK
}

// memsize estimates ObjectSpace.memsize_of for the object v, a hash key
// when key is set.
func (s *deepSizer) memsize(v *tree.Node, key bool) int64 {
	switch v.Kind() {
	case tree.KindInt:
		if i, ok := v.Int(); ok {
			return bignumSize(big.NewInt(i))
		}
		b, _ := v.BigInt()
		return bignumSize(b)
	case tree.KindFloat:
		f, _ := v.Float()
		if isFlonum(f) {
			return 0
		}
		return 40
	case tree.KindStr, tree.KindTmpl:
		// Psych's strings share their buffer with the parser's: one too
		// long to embed owns nothing. Hash#[]= stores a String key as a
		// frozen copy of its own.
		t, _ := v.Text()
		if !key && len(t) > maxEmbed {
			return 40
		}
		return stringSize(len(t))
	case tree.KindBytes:
		b, _ := v.Bytes()
		if c, ok := s.bytesCap[v]; ok && !key {
			return stringSize(c)
		}
		return stringSize(len(b))
	case tree.KindSym:
		// A Symbol the interpreter did not know is a heap object (40);
		// one it knew is immediate (0). Unknown here: assumed new.
		if s.staticSyms {
			return 0
		}
		return 40
	case tree.KindSeq:
		return arraySize(v.Len())
	case tree.KindMap:
		return hashSize(v.Map().Len())

	case tree.KindRef:
		return 40
	}
	return 0
}

// maxEmbed is the longest String embedded in the largest (640-byte) slot.
const maxEmbed = 640 - 24 - 1

// stringSize is memsize_of a String of n bytes (or capacity n): embedded
// in a 40/80/160/320/640-byte slot when n+1 fits after the 24-byte header,
// otherwise a 40-byte slot plus a heap buffer of n+1 bytes.
func stringSize(n int) int64 {
	for _, slot := range []int{40, 80, 160, 320, 640} {
		if n+1 <= slot-24 {
			return int64(slot)
		}
	}
	return int64(41 + n)
}

// arraySize is memsize_of an Array of n items built by push: embedded up
// to 3 items, then a heap buffer whose capacity grows from 3 by
// max(capa/2, 16) + the new length at each overflow (rb_ary_push).
func arraySize(n int) int64 {
	if n <= 3 {
		return 40
	}
	capa := 3
	for l := 4; l <= n; l++ {
		if l > capa {
			capa = max(capa/2, 16) + l
		}
	}
	return int64(40 + 8*capa)
}

// hashSize is memsize_of a Hash of n entries: an embedded array table up to
// 8 entries, then an st_table with a power-of-two entry capacity (at least
// 16) of 24-byte entries and, past 16 entries, twice as many bins of 1, 2
// or 4 bytes.
func hashSize(n int) int64 {
	if n <= 8 {
		return 160
	}
	capa := 16
	for capa < n {
		capa *= 2
	}
	size := 160 + 24*capa
	if capa > 16 {
		nbins := 2 * capa
		binPower := bits.Len(uint(nbins)) - 1
		w := 4
		switch {
		case binPower <= 8:
			w = 1
		case binPower <= 16:
			w = 2
		}
		size += nbins * w
	}
	return int64(size)
}

// bignumSize is memsize_of an Integer outside the fixnum range: embedded up
// to six 32-bit digits, otherwise 40 plus the digits.
func bignumSize(b *big.Int) int64 {
	if b.IsInt64() {
		i := b.Int64()
		if i >= -(1<<62) && i < 1<<62 {
			return 0
		}
	}
	d := (b.BitLen() + 31) / 32
	if d <= 6 {
		return 40
	}
	return int64(40 + 4*d)
}

// isFlonum reports whether Ruby stores f as an immediate (flonum): +0.0, or
// an exponent in flonum range. Others (-0.0, infinities, NaN, very large or
// small magnitudes) are heap objects.
func isFlonum(f float64) bool {
	b := math.Float64bits(f)
	if b == 0 {
		return true
	}
	e := (b >> 60) & 7
	return (e == 3 || e == 4) && b != 0x3000000000000000
}
