// Upstream: lib/gitlab/ci/config/extendable.rb
// Upstream: lib/gitlab/ci/config/extendable/entry.rb

package extends

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// FeatureNonScalarName is the compatibility feature id of a TOOLUnsupported
// diagnostic for an extends name GitLab renders with Ruby's inspect in a form
// the tool does not reproduce exactly (a hash inside, a !reference, a string
// needing escapes).
const FeatureNonScalarName = "extends.non-scalar-name"

// Resolve runs the extends stage on root, the configuration after the
// include stage (a Map with symbolised keys), with the limits of prof. It
// returns the extended configuration and the diagnostics found, in GitLab's
// evaluation order. A diagnostic GitLab reports has its GitLab message set
// and Reported true; record them in a diag.List, which keeps only the first
// one in the GitLab view because GitLab raises on it.
//
// root is not modified. It is first passed through tree.DeepDup, as
// Extendable#initialize deep_dups it: keys that are neither Strings nor
// Symbols move to the end of their hash. Entries that do not extend anything
// are otherwise shared by pointer. A root that is not a Map is returned
// unchanged.
func Resolve(root *tree.Node, prof gitlabversion.Profile) (*tree.Node, []diag.Diagnostic) {
	if root == nil || root.Kind() != tree.KindMap {
		return root, nil
	}
	// Extendable#initialize: @hash = hash.to_h.deep_dup.
	root = tree.DeepDup(root)
	r := &resolver{
		ctx:  root.Map(),
		max:  prof.MaxExtendsNesting,
		memo: map[tree.KeyID]memoEntry{},
		seen: map[string]bool{},
	}
	b := r.ctx.Builder()
	changed := false
	// Extendable#initialize: each { |entry| entry.extend! if entry.extensible? }
	for key, value := range r.ctx.All() {
		if !extensible(value) {
			continue
		}
		out, _, ok := r.resolve(key, nil)
		if ok && out != value {
			b.Set(key, out)
			changed = true
		}
	}
	if !changed {
		return root, r.diags
	}
	return root.WithMap(b.Freeze()), r.diags
}

// extensible is Entry#extensible?: a Hash with an :extends key.
func extensible(v *tree.Node) bool {
	if v == nil || v.Kind() != tree.KindMap {
		return false
	}
	_, ok := v.Get("extends")
	return ok
}

// memoEntry is a resolved entry whose whole walk found no error. height is
// the depth, relative to the entry, of the deepest extensible entry in its
// walk (0 for an entry whose bases extend nothing).
type memoEntry struct {
	node   *tree.Node
	height int
}

// link is one ancestor on the walk: an entry, and the span of the name in
// its extends list that leads to the next entry of the walk.
type link struct {
	key  *tree.Node
	name string
	via  prov.Span
}

type resolver struct {
	ctx   *tree.Map
	max   int
	memo  map[tree.KeyID]memoEntry
	diags []diag.Diagnostic
	seen  map[string]bool
	errs  int
}

// baseName is one item of an extends list, converted as GitLab does
// (Array(value).map(&:to_s).map(&:to_sym)).
type baseName struct {
	name string
	// text is name with its encoding.
	text tree.RubyString
	key  *tree.Node // the Symbol
	node *tree.Node
}

// resolve is Entry#extend! for the entry stored under key, reached through
// anc (its ancestors, outermost first). It returns the entry's value with its
// bases merged, the height of its walk, and false when the edge into this
// entry is broken (too deep, or closing a cycle) and must be dropped.
func (r *resolver) resolve(key *tree.Node, anc []link) (*tree.Node, int, bool) {
	value, _ := r.ctx.Lookup(key)
	// return value unless extensible?
	if !extensible(value) {
		return value, -1, true
	}
	id := tree.KeyOf(key)
	// A memoised entry had no error in its walk. Unknown and invalid bases do
	// not depend on the path, and a cycle through an ancestor would have been
	// found in that walk, so only the depth can differ.
	if m, ok := r.memo[id]; ok && len(anc)+m.height <= r.max {
		return m.node, m.height, true
	}
	errsBefore := r.errs
	self := tree.KeyString(key)
	// raised reports where show_keys, or the message around it, raises
	// Encoding::CompatibilityError.
	raised := func(ns []baseName) bool {
		texts := []tree.RubyString{tree.TextOf(key, false)}
		for _, n := range ns {
			texts = append(texts, n.text)
		}
		if _, ok := tree.Join(texts, ""); ok {
			return false
		}
		r.report(diag.Crash(diag.YAMLBinaryJoin, prov.StageExtended, prov.KeyPath(self, "extends"), spanPtr(ns[0].node.Span()), "Encoding::CompatibilityError",
			fmt.Sprintf("%s extends %s: the error about it joins a non-ASCII !!binary string and other non-ASCII text", self, showKeys(ns))).
			WithDeriv(ns[0].node.Derivation()))
		return true
	}
	extNode, _ := value.Get("extends")
	names := r.extendsNames(key, extNode)

	// unknown_extensions
	var unknown, known []baseName
	for _, n := range names {
		if _, ok := r.ctx.Lookup(n.key); ok {
			known = append(known, n)
		} else {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 && !raised(unknown) {
		r.report(diag.New(diag.EXTUnknownBase, prov.KeyPath(self), spanPtr(unknown[0].node.Span())).
			WithGitLab(fmt.Sprintf("%s: unknown keys in `extends` (%s)", self, showKeys(unknown))).
			WithMessagef("%s extends %s, which %s not defined", self, showKeys(unknown), isAre(len(unknown))).
			WithDeriv(extNode.Derivation()))
	}
	// invalid_bases
	var invalid, valid []baseName
	for _, n := range known {
		if v, _ := r.ctx.Lookup(n.key); v.Kind() == tree.KindMap {
			valid = append(valid, n)
		} else {
			invalid = append(invalid, n)
		}
	}
	if len(invalid) > 0 && !raised(invalid) {
		v, _ := r.ctx.Lookup(invalid[0].key)
		r.report(diag.New(diag.EXTInvalidBase, prov.KeyPath(self), spanPtr(invalid[0].node.Span())).
			WithGitLab(fmt.Sprintf("%s: invalid base hashes in `extends` (%s)", self, showKeys(invalid))).
			WithMessagef("%s extends %s, which must be a mapping (%s is a %s)", self, showKeys(invalid), invalid[0].name, kindName(v)).
			WithDeriv(extNode.Derivation()))
	}
	// nesting_too_deep?
	if len(anc) > r.max {
		r.report(diag.New(diag.EXTTooDeep, prov.KeyPath(self), viaSpan(anc)).
			WithGitLab(fmt.Sprintf("%s: nesting too deep in `extends`", self)).
			WithMessagef("%s is reached through %d levels of extends (%s), more than the limit of %d",
				self, len(anc), chainString(anc, self), r.max).
			WithRelated(related(anc)...).
			WithDeriv(extNode.Derivation()))
		return nil, 0, false
	}
	// circular_dependency?
	for _, a := range anc {
		if tree.KeyOf(a.key) != id {
			continue
		}
		code, msg := diag.EXTCircular, fmt.Sprintf("%s extends itself through %s", self, chainString(anc, self))
		if parent := anc[len(anc)-1]; tree.KeyOf(parent.key) == id {
			code, msg = diag.EXTSelf, self+" lists itself in extends"
		}
		r.report(diag.New(code, prov.KeyPath(self), viaSpan(anc)).
			WithGitLab(fmt.Sprintf("%s: circular dependency detected in `extends`", self)).
			WithMessage(msg).
			WithRelated(related(anc)...).
			WithDeriv(extNode.Derivation()))
		return nil, 0, false
	}

	// base_hashes!, then merged.deep_merge!(h) for each, then
	// merged.deep_merge!(value).
	opts := tree.MergeOptions{Stage: prov.StageExtended, Cause: prov.OpExtends, Edge: -1}
	height := 0
	var merged *tree.Node
	for _, n := range valid {
		baseKey, _ := r.ctx.Entry(n.key)
		child := append(append([]link(nil), anc...), link{key: key, name: self, via: n.node.Span()})
		base, h, ok := r.resolve(baseKey.Key, child)
		if !ok {
			continue
		}
		if h+1 > height {
			height = h + 1
		}
		merged = tree.DeepMerge(merged, inherit(base, self, n.name, n.node.Span()), opts)
	}
	out := tree.DeepMerge(merged, value, opts)
	if r.errs == errsBefore {
		r.memo[id] = memoEntry{node: out, height: height}
	}
	return out, height, true
}

// extendsNames is extends_keys: Array(value.fetch(:extends)).map(&:to_s).
// A Hash becomes its [key, value] pairs (Hash#to_a); a collection item is
// named by Ruby's inspect. Names the tool cannot render exactly get a
// TOOLUnsupported diagnostic and are dropped.
func (r *resolver) extendsNames(key, ext *tree.Node) []baseName {
	type item struct {
		node *tree.Node    // the item, or the extends map for a pair
		pair [2]*tree.Node // a Hash entry, when node is the map
	}
	var items []item
	switch ext.Kind() {
	case tree.KindNull: // Array(nil) is []
	case tree.KindSeq:
		for _, it := range ext.Items() {
			items = append(items, item{node: it})
		}
	case tree.KindMap:
		for k, v := range ext.Map().All() {
			items = append(items, item{node: ext, pair: [2]*tree.Node{k, v}})
		}
	default:
		items = []item{{node: ext}}
	}
	out := make([]baseName, 0, len(items))
	for _, it := range items {
		var name string
		var sym *tree.Node
		ok := true
		m := tree.Meta{Deriv: ext.Derivation()}
		switch {
		case it.pair[0] != nil:
			var k, v string
			k, ok = rubyInspect(it.pair[0])
			if ok {
				v, ok = rubyInspect(it.pair[1])
			}
			name = "[" + k + ", " + v + "]"
		case it.node.Kind().IsScalar():
			name, sym = tree.KeyString(it.node), tree.ToSym(it.node, m)
		default:
			name, ok = rubyInspect(it.node)
		}
		if !ok {
			r.report(diag.Unsupported(FeatureNonScalarName, prov.StageExtended,
				prov.KeyPath(tree.KeyString(key), "extends"), spanPtr(it.node.Span())).
				WithDeriv(it.node.Derivation()))
			continue
		}
		if sym == nil {
			sym = tree.NewSym(name, m)
		}
		out = append(out, baseName{name: name, text: tree.TextOf(sym, false), key: sym, node: it.node})
	}
	return out
}

var identRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*[?!]?$`)

// rubyInspect renders n as Ruby 3.4's inspect does, for the values whose
// rendering is certain: nil, booleans, integers, floats, strings and symbols
// of printable ASCII, and arrays of those. It returns false for anything else
// (hashes, whose inspect format changed in Ruby 3.4; references; strings
// needing escapes; symbols that are not plain identifiers).
func rubyInspect(n *tree.Node) (string, bool) {
	switch n.Kind() {
	case tree.KindNull:
		return "nil", true
	case tree.KindBool, tree.KindInt, tree.KindFloat:
		return tree.KeyString(n), true
	case tree.KindStr:
		s, _ := n.Str()
		for _, c := range s {
			if c < 0x20 || c > 0x7e || c == '"' || c == '\\' || c == '#' {
				return "", false
			}
		}
		return `"` + s + `"`, true
	case tree.KindSym:
		s, _ := n.Sym()
		if !identRE.MatchString(s) {
			return "", false
		}
		return ":" + s, true
	case tree.KindSeq:
		parts := make([]string, 0, n.Len())
		for _, it := range n.Items() {
			p, ok := rubyInspect(it)
			if !ok {
				return "", false
			}
			parts = append(parts, p)
		}
		return "[" + strings.Join(parts, ", ") + "]", true
	}
	return "", false
}

// report records d once: a walk that reaches the same broken entry again
// (another job extending it) does not repeat the finding.
func (r *resolver) report(d diag.Diagnostic) {
	k := string(d.Code) + "\x00" + d.Path.Dotted() + "\x00" + d.GitLab
	if d.GitLab == "" {
		k += "\x00" + d.Message
	}
	if d.IsError() {
		r.errs++
	}
	if r.seen[k] {
		return
	}
	r.seen[k] = true
	r.diags = append(r.diags, d)
}

// inherit returns a copy of the base value v, inherited by job from the base
// named base (written at via in job's extends list), in which v and every
// value below it carry an OpExtends derivation.
func inherit(v *tree.Node, job, base string, via prov.Span) *tree.Node {
	head := []prov.ExtendsLink{{Name: job}, {Name: base, Pos: via}}
	var pos *prov.Span
	if via != (prov.Span{}) {
		pos = &via
	}
	var wrap func(n *tree.Node) *tree.Node
	wrap = func(n *tree.Node) *tree.Node {
		d := n.Derivation()
		chain := append(append([]prov.ExtendsLink(nil), head...), chainRest(d)...)
		out := n
		switch n.Kind() {
		case tree.KindMap:
			b := tree.NewMapBuilder(n.Len())
			for k, x := range n.Map().All() {
				b.Set(k, wrap(x))
			}
			out = n.WithMap(b.Freeze())
		case tree.KindSeq:
			items := n.ItemSlice()
			for i, x := range items {
				items[i] = wrap(x)
			}
			out = n.WithItems(items)
		}
		return out.WithDerivation(prov.New(prov.Spec{
			Op: prov.OpExtends, Stage: prov.StageExtended, Pos: pos,
			Inputs: []*prov.Derivation{d},
			Detail: prov.ExtendsDetail{Chain: chain},
		}))
	}
	return wrap(v)
}

// chainRest returns the links after the first of the extends chain d's value
// already came through, looking through overrides and joins at the winning value: for a
// value base inherited from .common, [.common]; nil for base's own value.
func chainRest(d *prov.Derivation) []prov.ExtendsLink {
	for d != nil {
		switch {
		case d.IsJoin():
			d = d.Inputs()[0]
		case d.Op() == prov.OpExtends:
			if det, ok := d.Detail().(prov.ExtendsDetail); ok && len(det.Chain) > 1 {
				return det.Chain[1:]
			}
			return nil
		case d.Op() == prov.OpOverride:
			if len(d.Inputs()) == 0 {
				return nil
			}
			d = d.Inputs()[0]
		default:
			return nil
		}
	}
	return nil
}

// showKeys is Entry#show_keys: the names joined with ", ".
func showKeys(ns []baseName) string {
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = n.name
	}
	return strings.Join(s, ", ")
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func kindName(v *tree.Node) string {
	switch v.Kind() {
	case tree.KindNull:
		return "null"
	case tree.KindSeq:
		return "sequence"
	case tree.KindRef:
		return "!reference"
	default:
		return "scalar"
	}
}

// chainString renders the walk to name: "job → .a → .b".
func chainString(anc []link, name string) string {
	s := make([]string, 0, len(anc)+1)
	for _, a := range anc {
		s = append(s, a.name)
	}
	return strings.Join(append(s, name), " → ")
}

// related lists the extends names along the walk, outermost first.
func related(anc []link) []diag.Related {
	var out []diag.Related
	for _, a := range anc {
		if a.via == (prov.Span{}) {
			continue
		}
		out = append(out, diag.Related{Label: "extends from " + a.name, Span: a.via, Path: prov.KeyPath(a.name, "extends")})
	}
	return out
}

// viaSpan is the span of the name that led to the current entry.
func viaSpan(anc []link) *prov.Span {
	if len(anc) == 0 {
		return nil
	}
	return spanPtr(anc[len(anc)-1].via)
}

func spanPtr(s prov.Span) *prov.Span {
	if s == (prov.Span{}) {
		return nil
	}
	return &s
}
