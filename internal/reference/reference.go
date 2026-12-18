// Upstream: lib/gitlab/ci/config/yaml/tags/resolver.rb
// Upstream: lib/gitlab/ci/config/yaml/tags/reference.rb
// Upstream: lib/gitlab/ci/config/yaml/tags/base.rb

// Package reference is stage 4 (docs/explanation/architecture.md §3): it
// replaces every !reference value of the configuration after includes and
// extends, as GitLab's Config::Yaml::Tags::Resolver does (called from
// lib/gitlab/ci/config.rb right after Config::Extendable).
//
// It is layer L2: it imports prov, tree, diag, gitlabversion and
// rubycompat/inspect.
//
// # Semantics (GitLab 19.7)
//
//   - The tree is walked like Resolver#deep_resolve: sequence items in order,
//     map values in order (Hash#transform_values); map keys are never resolved,
//     so a Ref used as a key stays.
//   - A reference is valid when its payload is a non-empty sequence of
//     Strings (Reference#valid?). Its path is looked up from the root of the
//     unresolved tree with Hash#dig and Symbol keys: each segment matches a Sym
//     key only (tree.Map.Get). Passing through anything but a map — a
//     sequence (there are no indexes), a scalar, null or another reference —
//     means the path is not found, as is a path that ends at null. false is a
//     value.
//   - The value found is resolved first (deep_resolve), so references to
//     references and to maps holding references work; nothing is flattened.
//   - Each reference site (a position in the tree) resolves once and keeps
//     its value; re-entering a site still in progress is a circular chain,
//     reported with the re-entered site's own path. GitLab's deep_dup makes
//     every position its own Reference object, even under YAML aliases, so
//     sites are positions, not nodes.
//   - Errors use GitLab's exact messages: REF002 `!reference <inspect> is not
//     valid` (the scalar, else the map, else the sequence, Ruby's presence
//     rules: a blank scalar or empty map falls through to the empty
//     sequence), REF003 `… is part of a circular chain`, REF001 `… could not
//     be found`. GitLab raises on the first; the tool records it, replaces the
//     failed reference with null and continues, so that later diagnostics
//     reach the extended view (diag.List clears Reported after the first
//     fatal one). A reference that fails only because the reference it points
//     at failed becomes null silently.
//   - A chain of nested resolutions deeper than MaxChain stops with REF004
//     (GitLab has no limit; Ruby overflows its stack somewhere between 5,000
//     and 10,000 levels with a 1 MiB VM stack). A path or payload the tool
//     cannot render exactly (a !reference inside a !reference payload, whose
//     Ruby inspect holds an object address; a non-ASCII !!binary segment,
//     whose Symbol encoding the tree does not keep) yields TOOL001.
//
// # Provenance
//
// A resolved value is the referenced value (after its own resolution) with a
// prov.OpReference derivation: its inputs are the referenced value's
// derivation and the Ref node's own derivation (so the extends or << route by
// which the tag reached its position is kept), its position the !reference
// site, its detail the target path and the tag span. Children keep their own derivations. A failed reference
// becomes a null whose OpReference derivation has the Ref node's derivation
// as input.
package reference

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/inspect"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// MaxChain is the deepest chain of nested reference resolutions the tool
// follows before reporting REF004.
const MaxChain = 1000

// tag is data[:tag], the resolved tag of the node: always "!reference".
const tag = "!reference"

// Resolve returns a copy of root with every Ref value replaced, and the
// diagnostics in GitLab's order (the first is the one GitLab raises).
// root is first passed through tree.DeepDup, as Resolver#initialize deep_dups
// it (keys that are neither Strings nor Symbols move to the end of their
// hash). Unchanged subtrees are shared with root. Resolve does not modify root.
// prof gives the Ruby whose Hash#inspect the messages use.
func Resolve(root *tree.Node, prof gitlabversion.Profile) (*tree.Node, []diag.Diagnostic) {
	if root == nil {
		return nil, nil
	}
	// Resolver#initialize: @config = config.deep_dup.
	root = tree.DeepDup(root)
	r := &resolver{root: root, sites: map[string]*site{}, ruby34: prof.RubyAtLeast("3.4")}
	out, _ := r.deep(root, loc{})
	return out, r.diags
}

type status uint8

const (
	pending status = iota
	inProgress
	done
)

// site is the state of one Reference object (Tags::Base#resolved_status).
type site struct {
	status   status
	value    *tree.Node
	failed   bool // replaced with null
	reported bool // a diagnostic names this site
}

// loc is a position in the tree: a display path and a unique key (map keys
// by tree.KeyOf, so 1, "1" and :"1" differ).
type loc struct {
	path prov.Path
	id   string
}

func (l loc) key(k *tree.Node) loc {
	id := string(tree.KeyOf(k))
	return loc{l.path.Key(tree.KeyString(k)), l.id + "k" + strconv.Itoa(len(id)) + ":" + id}
}

func (l loc) index(i int) loc {
	return loc{l.path.Index(i), l.id + "i" + strconv.Itoa(i) + ";"}
}

// frame is a site being resolved.
type frame struct {
	loc  loc
	span prov.Span
}

type resolver struct {
	root  *tree.Node
	sites map[string]*site
	stack []frame
	diags []diag.Diagnostic
	// ruby34: messages inspect a Hash as Ruby 3.4 does ({"b" => "c"}).
	ruby34 bool
}

// deep is Resolver#deep_resolve. failed reports that n is itself a Ref whose
// resolution failed (its value is a null placeholder).
func (r *resolver) deep(n *tree.Node, l loc) (out *tree.Node, failed bool) {
	switch n.Kind() {
	case tree.KindSeq:
		var items []*tree.Node
		for i, it := range n.Items() {
			v, _ := r.deep(it, l.index(i))
			if v != it && items == nil {
				items = n.ItemSlice()
			}
			if items != nil {
				items[i] = v
			}
		}
		if items == nil {
			return n, false
		}
		return n.WithItems(items).WithDerivation(n.Derivation()), false
	case tree.KindMap:
		m := n.Map()
		var b *tree.MapBuilder
		for i := range m.Len() {
			e := m.At(i)
			v, _ := r.deep(e.Value, l.key(e.Key))
			if v != e.Value {
				if b == nil {
					b = m.Builder()
				}
				b.Set(e.Key, v)
			}
		}
		if b == nil {
			return n, false
		}
		return n.WithMap(b.Freeze()).WithDerivation(n.Derivation()), false
	case tree.KindRef:
		return r.ref(n, l)
	}
	return n, false
}

// ref is Tags::Base#resolve for the Reference at l.
func (r *resolver) ref(n *tree.Node, l loc) (*tree.Node, bool) {
	s := r.sites[l.id]
	if s == nil {
		s = &site{}
		r.sites[l.id] = s
	}
	if s.status == done {
		return s.value, s.failed
	}
	span := n.Span()
	payload, _ := n.RefPayload()
	segs, valid := validPath(payload)
	if !valid {
		r.invalid(s, n, payload, l)
		return s.value, true
	}
	pathMsg, _ := inspect.Value(payload, r.ruby34) // all Strings: always exact
	target := targetPath(segs)
	if s.status == inProgress {
		if !s.reported {
			s.reported = true
			d := r.newDiag(diag.REFCircular, n, l).
				WithGitLabf("%s %s is part of a circular chain", tag, pathMsg).
				WithMessagef("%s %s is part of a circular chain: resolving it needs its own value", tag, target)
			for i := r.indexOf(l); i >= 0 && i < len(r.stack); i++ {
				f := r.stack[i]
				d = d.WithRelated(diag.Related{Label: "in the chain", Span: f.span, Path: f.loc.path})
			}
			r.diags = append(r.diags, d)
		}
		s.failed = true
		return r.null(n, target), true
	}
	if len(r.stack) >= MaxChain {
		r.fail(s, n, target, r.newDiag(diag.REFTooDeep, n, l).
			WithMessagef("%s %s: the chain of references is deeper than %d; the tool stops here", tag, target, MaxChain))
		return s.value, true
	}

	s.status = inProgress
	r.stack = append(r.stack, frame{l, span})
	value, reason, silent := r.lookup(n, segs)
	r.stack = r.stack[:len(r.stack)-1]
	s.status = done
	switch {
	case s.failed: // re-entered while in progress: already reported
		s.value = r.null(n, target)
	case silent:
		s.failed, s.value = true, r.null(n, target)
	case value == nil:
		r.fail(s, n, target, r.newDiag(diag.REFNotFound, n, l).
			WithGitLabf("%s %s could not be found", tag, pathMsg).
			WithMessagef("%s %s could not be found: %s", tag, target, reason))
	default:
		s.value = r.wrap(value, n, target)
	}
	return s.value, s.failed
}

// lookup is Reference#_resolve: dig the path in the unresolved tree, then
// resolve what it finds. value is nil when the path is not found (reason
// says why). silent is true when the value is a reference that failed, or
// when lookup itself reported a TOOL diagnostic.
func (r *resolver) lookup(n *tree.Node, segs []*tree.Node) (value *tree.Node, reason string, silent bool) {
	cur, l := r.root, loc{}
	for i, seg := range segs {
		name, ok := segName(seg)
		if !ok {
			r.diags = append(r.diags, diag.Unsupported("reference", prov.StageReferenced, l.path, spanPtr(n.Span())).
				WithMessagef("%s path segment %d is a non-ASCII !!binary string; its Symbol encoding is not modelled", tag, i+1))
			return nil, "", true
		}
		where := "the root"
		if i > 0 {
			where = l.path.String()
		}
		switch cur.Kind() {
		case tree.KindMap:
		case tree.KindNull:
			return nil, where + " is null", false
		case tree.KindSeq:
			return nil, where + " is a sequence, and !reference cannot index sequences", false
		case tree.KindRef:
			return nil, where + " is itself a !reference, which a path cannot pass through", false
		default:
			return nil, fmt.Sprintf("%s is a %s, not a mapping", where, cur.Kind()), false
		}
		e, found := cur.Map().Entry(r.probe(name, n))
		if !found {
			return nil, fmt.Sprintf("%s has no key %s", where, prov.KeyPath(name)), false
		}
		cur, l = e.Value, l.key(e.Key)
	}
	if cur.Kind() == tree.KindNull {
		return nil, l.path.String() + " is null", false
	}
	v, failed := r.deep(cur, l)
	if failed {
		return nil, "", true
	}
	if v.Kind() == tree.KindNull { // cannot happen: a resolved Ref is never null
		return nil, l.path.String() + " is null", false
	}
	return v, "", false
}

// probe returns a Sym key node named name, for Map.Entry.
func (r *resolver) probe(name string, n *tree.Node) *tree.Node {
	return tree.NewSym(name, tree.Meta{Deriv: n.Derivation()})
}

// invalid reports REF002 (or TOOL001 when GitLab's message holds an object
// address) and fails the site.
func (r *resolver) invalid(s *site, n, payload *tree.Node, l loc) {
	text, exact := inspect.Value(invalidShown(payload), r.ruby34)
	var d diag.Diagnostic
	if exact {
		d = r.newDiag(diag.REFInvalid, n, l).
			WithGitLabf("%s %s is not valid", tag, text).
			WithMessagef("%s %s is not valid: it needs a non-empty sequence of strings", tag, text)
	} else {
		d = diag.Unsupported("reference", prov.StageReferenced, l.path, spanPtr(n.Span())).
			WithMessage("!reference inside a !reference: GitLab rejects it with a message that holds a Ruby object address, which the tool cannot reproduce")
	}
	r.fail(s, n, prov.Path{}, d)
}

// invalidShown is `scalar.presence || map.presence || seq` of
// Tags::Base#validation_error_message. Psych's Coder starts with seq = []
// and map = {}, so a scalar or map payload falls back to [] when blank.
func invalidShown(p *tree.Node) *tree.Node {
	empty := tree.NewSeq(nil, tree.Meta{Deriv: p.Derivation()})
	switch p.Kind() {
	case tree.KindSeq:
		return p
	case tree.KindMap:
		if p.Len() == 0 {
			return empty
		}
		return p
	case tree.KindNull:
		return empty
	}
	// A scalar: Psych passes the raw text as a String.
	s, ok := p.Text()
	if !ok {
		s = tree.KeyString(p)
	}
	if strings.TrimFunc(s, unicode.IsSpace) == "" { // String#blank?
		return empty
	}
	if p.Kind() == tree.KindBytes {
		return p
	}
	return tree.NewStr(s, tree.Meta{Deriv: p.Derivation()})
}

func (r *resolver) fail(s *site, n *tree.Node, target prov.Path, d diag.Diagnostic) {
	s.status, s.failed, s.reported = done, true, true
	s.value = r.null(n, target)
	r.diags = append(r.diags, d)
}

func (r *resolver) newDiag(c diag.Code, n *tree.Node, l loc) diag.Diagnostic {
	return diag.New(c, l.path, spanPtr(n.Span())).WithDeriv(n.Derivation())
}

func (r *resolver) indexOf(l loc) int {
	for i, f := range r.stack {
		if f.loc.id == l.id {
			return i
		}
	}
	return -1
}

// wrap gives the resolved value v its reference derivation. The tag's own
// derivation is the second input: it keeps the route (extends, <<) by which
// the tag reached this position.
func (r *resolver) wrap(v, ref *tree.Node, target prov.Path) *tree.Node {
	return v.WithDerivation(derivation(ref, target, v.Derivation(), ref.Derivation()))
}

// null is the placeholder of a failed reference.
func (r *resolver) null(ref *tree.Node, target prov.Path) *tree.Node {
	return tree.NewNull(tree.Meta{Span: ref.Span(), Deriv: derivation(ref, target, ref.Derivation())})
}

func derivation(ref *tree.Node, target prov.Path, inputs ...*prov.Derivation) *prov.Derivation {
	sp := ref.Span()
	return prov.New(prov.Spec{
		Op:     prov.OpReference,
		Pos:    spanPtr(sp),
		Inputs: inputs,
		Detail: prov.ReferenceDetail{Target: target, Tag: sp},
	})
}

// validPath is Reference#valid?: a non-empty Array of Strings (Bytes are
// ASCII-8BIT Strings).
func validPath(p *tree.Node) ([]*tree.Node, bool) {
	if p.Kind() != tree.KindSeq || p.Len() == 0 {
		return nil, false
	}
	items := p.ItemSlice()
	for _, it := range items {
		if k := it.Kind(); k != tree.KindStr && k != tree.KindBytes {
			return nil, false
		}
	}
	return items, true
}

// segName is String#to_sym for a path segment. A non-ASCII binary string
// becomes an ASCII-8BIT Symbol that no UTF-8 key matches; ok is false then.
func segName(seg *tree.Node) (string, bool) {
	if b, isBytes := seg.Bytes(); isBytes {
		for _, c := range b {
			if c >= 0x80 {
				return "", false
			}
		}
		return string(b), true
	}
	s, _ := seg.Str()
	return s, true
}

func targetPath(segs []*tree.Node) prov.Path {
	keys := make([]string, len(segs))
	for i, s := range segs {
		keys[i] = tree.KeyString(s)
	}
	return prov.KeyPath(keys...)
}

func spanPtr(s prov.Span) *prov.Span {
	if !s.IsValid() {
		return nil
	}
	return &s
}
