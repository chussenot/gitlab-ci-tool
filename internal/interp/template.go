// Upstream: lib/gitlab/ci/config/interpolation/template.rb
// Upstream: lib/gitlab/ci/config/interpolation/config.rb
// Upstream: lib/gitlab/ci/config/interpolation/block.rb
// Upstream: lib/gitlab/ci/config/interpolation/access.rb
// Upstream: lib/gitlab/ci/config/interpolation/context.rb

package interp

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/inputs"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/inspect"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// blockRE is Template::BLOCK_REGEXP. GitLab runs it through RE2
// (UntrustedRegexp); Go's regexp has RE2's syntax and semantics, \s included.
var blockRE = regexp.MustCompile(`\$\[\[\s*(\S{1}.*?\S{1})\s*\]\]`)

const (
	blockPrefix = "$[["
	// maxNodes is Interpolation::Config::MAX_NODES.
	maxNodes = 500_000
	// maxNodeSize is Interpolation::Config::MAX_NODE_SIZE.
	maxNodeSize = 1024 * 1024
	// maxFunctions is Block::MAX_FUNCTIONS.
	maxFunctions = 3
	// maxAccessObjects, maxAccessBytes and maxAccessDepth are Access's limits.
	maxAccessObjects = 5
	maxAccessBytes   = 1024
	maxAccessDepth   = 5
)

// block is one Interpolation::Block: a distinct `$[[ ]]` text of the file.
type block struct {
	text  string
	errs  []failure
	skip  bool       // a matrix block, left as written
	value *tree.Node // the value, never nil when valid and not skipped
	// inputs, derivs and funcs are what the value comes from: the inputs
	// read, their values' derivations, the functions applied.
	inputs []string
	derivs []*prov.Derivation
	funcs  []string
}

// template is Interpolation::Template over the content document, with its
// Config (the walk) and Context (the inputs) folded in.
type template struct {
	inputs *tree.Node // the context's inputs Hash
	// indifferent reports a Hash a Symbol finds String keys in.
	indifferent func(*tree.Node) bool
	component   *tree.Node // the context's component data, sliced
	vars        vars.Collection
	unset       func(name string)
	ruby34      bool
	limit       int // MAX_BLOCKS

	blocks  map[string]*block
	order   []*block
	errs    []failure // Template's own
	cfgErrs []failure // Config's
	visited int
	inKey   bool    // the walk is in a Hash key
	stop    bool    // the walk was abandoned (break, or a raised limit)
	tool    *unsure // a point the tool cannot decide
}

// errors is Template#errors.
func (t *template) errors() []failure {
	out := append(append([]failure(nil), t.errs...), t.cfgErrs...)
	for _, b := range t.order {
		out = append(out, b.errs...)
	}
	return out
}

// replace is Config#recursive_replace with Template#interpolate!'s block. It
// returns nil once the walk stops.
func (t *template) replace(n *tree.Node) *tree.Node {
	if t.stop {
		return nil
	}
	t.visited++
	if t.visited > maxNodes {
		t.cfgErrs = append(t.cfgErrs, failure{Code: diag.INPConfigTooLarge, Text: tree.Text("config too large"), Span: spanOf(n)})
		t.stop = true
		return nil
	}
	switch n.Kind() {
	case tree.KindMap:
		return t.replaceMap(n)
	case tree.KindSeq:
		changed := false
		var items []*tree.Node
		for _, it := range n.ItemSlice() {
			ni := t.replace(it)
			if t.stop {
				return nil
			}
			if ni != it {
				changed = true
			}
			if ni != it && isString(it) && isKind(ni, tree.KindSeq) {
				// An array value spliced: each item is the interpolation's.
				for _, x := range ni.ItemSlice() {
					items = append(items, inputs.Retarget(x, tree.Meta{Span: ni.Span(), Tag: x.Tag(), Style: x.Style(), Deriv: ni.Derivation()}))
				}
			} else {
				items = append(items, ni)
			}
		}
		if !changed {
			return n
		}
		return n.WithItems(items)
	case tree.KindSym:
		// Symbol#to_s, then the String: a Symbol counts twice, and comes
		// out a String.
		t.visited++
		if t.visited > maxNodes {
			t.cfgErrs = append(t.cfgErrs, failure{Code: diag.INPConfigTooLarge, Text: tree.Text("config too large"), Span: spanOf(n)})
			t.stop = true
			return nil
		}
		s, _ := n.Sym()
		out := t.str(n, s)
		if out == n {
			return tree.ToStr(n, tree.Meta{Span: n.Span(), Tag: n.Tag(), Style: n.Style(), Deriv: n.Derivation()})
		}
		return out
	case tree.KindStr, tree.KindTmpl, tree.KindBytes:
		s, _ := n.Text()
		return t.str(n, s)
	}
	return n
}

// replaceMap is recursive_replace_hash, then deep_symbolize_keys on the keys
// it touched: a String key (a Symbol turned String) is a Symbol again.
func (t *template) replaceMap(n *tree.Node) *tree.Node {
	changed := false
	b := tree.NewMapBuilder(n.Len())
	for k, v := range n.Map().All() {
		outer := t.inKey
		t.inKey = true
		nk := t.replace(k)
		t.inKey = outer
		if t.stop {
			return nil
		}
		if nk != k {
			nk = symbolize(k, nk)
		}
		nv := t.replace(v)
		if t.stop {
			return nil
		}
		if nk != k || nv != v {
			changed = true
		}
		b.Set(nk, nv)
	}
	if !changed {
		return n
	}
	return n.WithMap(b.Freeze())
}

// symbolize is deep_symbolize_keys on a key replace returned for old: a
// String is a Symbol, and a Symbol key left as it was is the old key.
func symbolize(old, k *tree.Node) *tree.Node {
	if !isKind(k, tree.KindStr) && !isKind(k, tree.KindBytes) {
		return k
	}
	s, _ := k.Text()
	if o, ok := old.Sym(); ok && o == s && k.Derivation() == old.Derivation() {
		return old
	}
	return tree.ToSym(k, tree.Meta{Span: k.Span(), Deriv: k.Derivation()})
}

func isString(n *tree.Node) bool {
	k := n.Kind()
	return k == tree.KindStr || k == tree.KindBytes || k == tree.KindTmpl
}

// str is the String case of recursive_replace and Template's block on it.
func (t *template) str(n *tree.Node, s string) *tree.Node {
	if len(s) > maxNodeSize {
		t.cfgErrs = append(t.cfgErrs, failure{Code: diag.INPNodeTooLarge, Text: tree.Text("config node too large"), Span: spanOf(n)})
		t.stop = true
		return nil
	}
	if !strings.Contains(s, blockPrefix) {
		return n
	}
	matches := blockRE.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return n
	}
	if n.IsBinary() {
		t.unsure("interp.blocks", "a `$[[ ]]` block in a binary String", n)
		return nil
	}
	blocks := make([]*block, 0, len(matches))
	for _, m := range matches {
		b, ok := t.blocks[m[0]]
		if !ok {
			b = t.newBlock(m[0], m[1], n)
			if t.stop {
				return nil
			}
			t.blocks[m[0]] = b
			t.order = append(t.order, b)
		}
		if len(t.blocks) > t.limit {
			t.errs = append(t.errs, failure{Code: diag.INPTooManyBlocks, Text: tree.Text("too many interpolation blocks"), Span: spanOf(n)})
			t.stop = true
			return nil
		}
		if len(b.errs) > 0 {
			t.stop = true
			return nil
		}
		blocks = append(blocks, b)
	}
	all := true
	for _, b := range blocks {
		all = all && b.skip
	}
	if all {
		return n // matrix blocks only: the same text
	}
	if len(blocks) == 1 && len(s) == len(blocks[0].text) {
		v := blocks[0].value
		return t.whole(v, tree.Meta{Span: n.Span(), Tag: v.Tag(), Style: v.Style(), Deriv: interpolated(n, blocks)})
	}
	var parts []tree.RubyString
	pos := 0
	for _, b := range blocks {
		start := pos + strings.Index(s[pos:], b.text)
		parts = append(parts, tree.Text(s[pos:start]))
		if b.skip {
			parts = append(parts, tree.Text(b.text))
		} else {
			v, ok := inspect.ToS(b.value, t.ruby34)
			if !ok {
				t.unsure("interp.blocks", "the to_s of a !reference inserted in a String", n)
				return nil
			}
			parts = append(parts, tree.TextIn(v, b.value.IsBinary()))
		}
		pos = start + len(b.text)
	}
	joined, ok := tree.Join(append(parts, tree.Text(s[pos:])), "")
	if !ok {
		t.unsure("yaml.tags", "a `$[[ ]]` block inserts a non-ASCII !!binary string among other non-ASCII text", n)
		t.tool.Crash = true
		return nil
	}
	return joined.Str(tree.Meta{Span: n.Span(), Style: n.Style(), Deriv: interpolated(n, blocks)})
}

// whole is the value v with meta m, where a block is all of a String, after
// deep_symbolize_keys: the String keys of its Hashes (from an input's spec or
// from JSON) are Symbols, but in a Hash key, which it does not enter. What v
// holds from a JSON text, whose derivation is the text's, gets m's.
func (t *template) whole(v *tree.Node, m tree.Meta) *tree.Node {
	text := v.Derivation()
	if text.Op() == prov.OpInputDefault {
		text = text.Inputs()[0]
	}
	memo := map[*tree.Node]*tree.Node{}
	var inner func(n *tree.Node) *tree.Node
	content := func(n *tree.Node) *tree.Node { // n with its items or entries placed
		switch n.Kind() {
		case tree.KindSeq:
			items := n.ItemSlice()
			for i, it := range items {
				items[i] = inner(it)
			}
			return n.WithItems(items)
		case tree.KindMap:
			b := tree.NewMapBuilder(n.Len())
			for k, x := range n.Map().All() {
				if _, ok := k.Text(); ok && !t.inKey {
					k = tree.ToSym(k, tree.Meta{Span: k.Span(), Tag: k.Tag(), Style: k.Style(), Deriv: k.Derivation()})
				}
				if k.Derivation() == text {
					k = k.WithDerivation(m.Deriv)
				}
				b.Set(k, inner(x))
			}
			return n.WithMap(b.Freeze())
		}
		return n
	}
	inner = func(n *tree.Node) *tree.Node {
		if out, ok := memo[n]; ok {
			return out
		}
		var out *tree.Node
		if n.IsAlias() {
			out = tree.NewAlias(inner(n.Target()), n.Span(), "").WithDerivation(n.Derivation())
		} else if out = content(n); n.Derivation() == text {
			out = out.WithDerivation(m.Deriv)
		}
		memo[n] = out
		return out
	}
	return inputs.Retarget(content(v), m)
}

// interpolated is the derivation of a value interpolated at template n.
func interpolated(n *tree.Node, blocks []*block) *prov.Derivation {
	var d prov.InterpolateDetail
	ins := []*prov.Derivation{n.Derivation()}
	for _, b := range blocks {
		if b.skip {
			continue
		}
		for _, name := range b.inputs {
			if !containsString(d.Inputs, name) {
				d.Inputs = append(d.Inputs, name)
			}
		}
		d.Functions = append(d.Functions, b.funcs...)
		ins = append(ins, b.derivs...)
	}
	sp := prov.Spec{Op: prov.OpInterpolate, Stage: prov.StageLoaded, Inputs: ins}
	if s := n.Span(); s.IsValid() {
		sp.Pos, d.Template = &s, s
	}
	sp.Detail = d
	return prov.New(sp)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (t *template) unsure(feature, what string, at *tree.Node) {
	if t.tool == nil {
		t.tool = &unsure{Feature: feature, What: what, Span: spanOf(at)}
	}
	t.stop = true
}

// newBlock is Block.new(text, data, ctx): evaluate!. at is the template.
func (t *template) newBlock(text, data string, at *tree.Node) *block {
	b := &block{text: text}
	fail := func(code diag.Code, msg string) {
		b.errs = append(b.errs, failure{Code: code, Text: tree.Text(msg), Span: spanOf(at)})
	}
	parts := splitPipes(data)
	if len(parts) == 0 {
		t.unsure("interp.blocks", "a block made of `|` only", at) // NoMethodError in GitLab
		return b
	}
	access, functions := parts[0], parts[1:]
	if ctx, _, _ := strings.Cut(access, "."); ctx == "matrix" {
		b.skip = true
		return b
	}
	acc := t.access(access)
	if len(acc.errs) > 0 {
		for _, e := range acc.errs {
			fail(diag.INPAccess, e)
		}
		return b
	}
	if len(functions) > maxFunctions {
		fail(diag.INPFunction, "too many functions in interpolation block")
		return b
	}
	b.inputs, b.derivs = acc.inputs, []*prov.Derivation{acc.value.Derivation()}
	stack, errs := buildStack(functions)
	if len(errs) > 0 {
		for _, e := range errs {
			fail(diag.INPFunction, e)
		}
		return b
	}
	v := acc.value
	for _, f := range stack {
		if isKind(v, tree.KindBytes) {
			text := tree.TextOf(v, t.ruby34)
			if text.IsBinary() {
				t.unsure("interp.functions", "an interpolation function on a non-ASCII binary String", at)
				return b
			}
			v = derived(text.String(), v)
		}
		out, errs := f.run(t, v, b, at, f)
		if t.stop {
			return b
		}
		if len(errs) > 0 {
			for _, e := range errs {
				fail(diag.INPFunction, fmt.Sprintf("error in `%s` function: %s", f.name, e))
			}
			return b
		}
		b.funcs = append(b.funcs, f.name)
		v = out
	}
	b.value = v
	return b
}

// splitPipes is `data.split('|').map(&:strip)`: Ruby drops the trailing empty
// fields before the strip.
func splitPipes(data string) []string {
	parts := strings.Split(data, "|")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i, p := range parts {
		parts[i] = rubyStrip(p)
	}
	return parts
}

// rubyStrip is String#strip: NUL and ASCII white space at both ends.
func rubyStrip(s string) string { return strings.Trim(s, "\x00\t\n\v\f\r ") }

// accessed is an Access's outcome.
type accessed struct {
	value  *tree.Node
	inputs []string
	errs   []string
}

var (
	validIndexedRE = regexp.MustCompile(`^([A-Za-z0-9_-]*)(\[[0-9]+\])+$`)
	arrayIndexRE   = regexp.MustCompile(`\[([0-9]+)\]`)
	bracketRE      = regexp.MustCompile(`\[([^\]]*)\]`)
	digitsRE       = regexp.MustCompile(`^[0-9]+$`)
)

// access is Interpolation::Access.new(content, ctx).
func (t *template) access(content string) accessed {
	var a accessed
	objects := strings.SplitN(content, ".", maxAccessObjects)
	if len(objects) <= 1 {
		a.errs = append(a.errs, "invalid pattern used for interpolation. valid pattern is $[[ inputs.input ]]")
	}
	if len(content) > maxAccessBytes {
		a.errs = append(a.errs, "maximum interpolation expression size exceeded")
	}
	if len(a.errs) > 0 {
		return a
	}
	var memo *tree.Node // nil: the context itself
	for i, seg := range objects {
		var next *tree.Node
		base := seg
		if strings.Contains(seg, "[") {
			next = t.indexed(memo, seg, content, &a, &base)
		} else {
			next = t.key(memo, seg, content, &a)
		}
		if len(a.errs) > 0 {
			return a
		}
		if i == 1 && objects[0] == "inputs" {
			a.inputs = append(a.inputs, base)
		}
		memo = next
	}
	a.value = memo
	return a
}

// key is Access#evaluate_key_segment: memo must respond to key? and have
// the Symbol key.
func (t *template) key(memo *tree.Node, seg, content string, a *accessed) *tree.Node {
	if memo == nil {
		switch seg {
		case "inputs":
			return t.inputs
		case "component":
			return t.component
		}
	} else if isKind(memo, tree.KindMap) {
		v, ok := memo.Map().Get(seg)
		if !ok && t.indifferent(memo) {
			v, ok = memo.Map().GetStr(seg)
		}
		if ok {
			return v
		}
	}
	a.errs = append(a.errs, fmt.Sprintf("unknown interpolation provided: `%s` in `%s`", seg, content))
	return nil
}

var emptyComponent = tree.NewMap(nil, tree.Meta{Deriv: prov.Parse(prov.Span{}, prov.ParseDetail{Tag: "!!map"})})

// indexed is Access#evaluate_indexed_segment; base receives the key part.
func (t *template) indexed(memo *tree.Node, seg, content string, a *accessed, base *string) *tree.Node {
	m := validIndexedRE.FindStringSubmatch(seg)
	if m == nil {
		switch {
		case strings.Count(seg, "[") != strings.Count(seg, "]"):
			a.errs = append(a.errs, fmt.Sprintf("invalid array index in `%s`: missing closing bracket", content))
		default:
			for _, c := range bracketRE.FindAllStringSubmatch(seg, -1) {
				if !digitsRE.MatchString(c[1]) {
					a.errs = append(a.errs, fmt.Sprintf("invalid array index in `%s`: `%s` is not a valid index", content, c[1]))
					return nil
				}
			}
			a.errs = append(a.errs, fmt.Sprintf("invalid array index syntax in `%s`", content))
		}
		return nil
	}
	if m[1] == "" {
		a.errs = append(a.errs, fmt.Sprintf("invalid indexed access without a key in `%s`", content))
		return nil
	}
	indices := arrayIndexRE.FindAllStringSubmatch(seg, -1)
	if len(indices) > maxAccessDepth {
		a.errs = append(a.errs, fmt.Sprintf("too many array indices in `%s` (maximum depth: %d)", content, maxAccessDepth))
		return nil
	}
	*base = m[1]
	cur := t.key(memo, m[1], content, a)
	if len(a.errs) > 0 {
		return nil
	}
	for _, ix := range indices {
		i, _ := new(big.Int).SetString(ix[1], 10) // to_i: leading zeros dropped
		if !isKind(cur, tree.KindSeq) {
			a.errs = append(a.errs, fmt.Sprintf("cannot index into non-array value at [%s] in `%s`", i, content))
			return nil
		}
		if !i.IsInt64() || i.Int64() >= int64(cur.Len()) {
			a.errs = append(a.errs, fmt.Sprintf("array index %s out of bounds (size: %d) in `%s`", i, cur.Len(), content))
			return nil
		}
		cur = cur.Item(int(i.Int64()))
	}
	return cur
}

// defaultInputNames is Template.input_names: the inputs the blocks of a
// String read, an indexed access reading its array.
func defaultInputNames(v *tree.Node) []string {
	s, ok := v.Str()
	if !ok || !strings.Contains(s, "$[[") {
		return nil
	}
	var out []string
	for _, m := range blockRE.FindAllStringSubmatch(s, -1) {
		data, _, _ := strings.Cut(m[1], "|")
		parts := strings.SplitN(strings.TrimSpace(data), ".", 3)
		if len(parts) < 2 || parts[0] != "inputs" {
			continue
		}
		name, _, _ := strings.Cut(parts[1], "[")
		out = append(out, name)
	}
	return out
}
