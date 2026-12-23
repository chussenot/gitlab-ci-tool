package explain

import (
	"strconv"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Position is a source span with the name of its document.
type Position struct {
	Doc       prov.DocID `json:"doc"`
	File      string     `json:"file"`
	Line      int32      `json:"line"`
	Col       int32      `json:"col"`
	Offset    int32      `json:"offset"`
	EndLine   int32      `json:"end_line"`
	EndCol    int32      `json:"end_col"`
	EndOffset int32      `json:"end_offset"`
}

// String returns "file:line:col".
func (p Position) String() string {
	return p.File + ":" + strconv.Itoa(int(p.Line)) + ":" + strconv.Itoa(int(p.Col))
}

// Position converts a span, or returns nil for an invalid one.
func (g *Graph) Position(s prov.Span) *Position {
	if !s.IsValid() {
		return nil
	}
	return &Position{
		Doc: s.Start.Doc, File: g.Name(s.Start.Doc),
		Line: s.Start.Line, Col: s.Start.Col, Offset: s.Start.Offset,
		EndLine: s.End.Line, EndCol: s.End.Col, EndOffset: s.End.Offset,
	}
}

func (g *Graph) derivPos(d *prov.Derivation) *Position {
	if sp, ok := d.Pos(); ok {
		return g.Position(sp)
	}
	return nil
}

// Origin is a leaf of a value's derivation: where it was written (parse), or
// that GitLab synthesises it (inject, policy-inject).
type Origin struct {
	// Op is "parse", "inject" or "policy-inject".
	Op string `json:"op"`
	// Pos is where the value was written; nil for a synthesised value.
	Pos *Position `json:"pos"`
	// Lexeme, Tag and Style describe how a parsed value was written (Lexeme
	// is empty for collections).
	Lexeme string `json:"lexeme"`
	Tag    string `json:"tag"`
	Style  string `json:"style"`
	// Reason says why a value was synthesised (inject), or names the
	// recorded fixture it came from (policy-inject).
	Reason string `json:"reason"`
	// Upstream is the GitLab source that synthesises an injected value.
	Upstream string `json:"upstream"`
	// Includes is the include chain of Pos's document, from it up to the
	// root; empty without a position or a graph.
	Includes []ChainLink `json:"includes"`
}

// ExtendsLink is one job of an extends chain.
type ExtendsLink struct {
	Name string `json:"name"`
	// Pos is the position of the name in the extends: entry that named it;
	// nil for the first link, the inheriting job.
	Pos *Position `json:"pos"`
}

// Step is one non-terminal derivation on the way from a value's origins to
// the value.
type Step struct {
	// Depth is 0 for the value's own derivation and grows by one along each
	// input edge (the depth at which the step is first reached).
	Depth int    `json:"depth"`
	Op    string `json:"op"`
	Stage string `json:"stage"`
	// Pos is the syntactic site of the step, nil when it has none.
	Pos *Position `json:"pos"`
	// Detail is the step's prov.Detail summary ("" when none). Documents
	// appear there as doc<N>; the typed fields below use names.
	Detail string `json:"detail"`
	// Cause is, for an override, the operation that caused it.
	Cause string `json:"cause"`
	// Chain is, for extends, the chain from the inheriting job to the base
	// that supplied the value.
	Chain []ExtendsLink `json:"chain"`
	// Target is, for reference, the referenced path (dotted).
	Target string `json:"target"`
	// Tag is, for reference, the position of the !reference tag; for alias,
	// the position of the *alias.
	Tag *Position `json:"tag"`
	// Anchor is, for alias, the anchor name.
	Anchor string `json:"anchor"`
	// Docs are, for include-merge, the documents merged, in merge order.
	Docs []string `json:"docs"`
}

// Override is one value a merge-like step replaced.
type Override struct {
	// Op is the shadowing step's op: "override", "duplicate-key",
	// "yaml-merge" or "inherit-variables".
	Op string `json:"op"`
	// Cause is, for an override, the operation that caused it ("extends",
	// "include-merge", "yaml-merge", …).
	Cause string `json:"cause"`
	// At is the site of the winning definition, nil when unknown.
	At *Position `json:"at"`
	// Value is the losing value as written (its lexeme) when it is a single
	// parsed scalar, "" otherwise.
	Value string `json:"value"`
	// Lost is the losing value's own history.
	Lost Derived `json:"lost"`
}

// Derived is the history of one value: where it was written, the steps that
// brought it to where it is, and what it replaced on the way.
type Derived struct {
	// Origins are the leaves reachable through inputs (prov Origins), in
	// walk order.
	Origins []Origin `json:"origins"`
	// Steps are the non-terminal derivations reachable through inputs, joins
	// (prov.Derivation.IsJoin) excepted, in
	// depth-first pre-order (a step, then its inputs in order).
	Steps []Step `json:"steps"`
	// Overrides are the values shadowed by the steps, in step order then
	// shadowed order.
	Overrides []Override `json:"overrides"`
}

// describe builds the Derived of d.
func (g *Graph) describe(d *prov.Derivation) Derived {
	out := Derived{Origins: []Origin{}, Steps: []Step{}, Overrides: []Override{}}
	if d == nil {
		return out
	}
	origins := map[*prov.Derivation]bool{}
	for _, o := range d.Origins() {
		origins[o] = true
	}
	seen := map[*prov.Derivation]bool{}
	var visit func(x *prov.Derivation, depth int)
	visit = func(x *prov.Derivation, depth int) {
		if seen[x] {
			return
		}
		seen[x] = true
		if x.IsLeaf() {
			if origins[x] { // not the parse of a !reference tag on its route
				out.Origins = append(out.Origins, g.origin(x))
			}
			return
		}
		if !x.IsJoin() {
			out.Steps = append(out.Steps, g.step(x, depth))
		}
		for _, s := range x.Shadowed() {
			ov := Override{Op: x.Op().String(), At: g.derivPos(x), Value: lexemeOf(s), Lost: g.describe(s)}
			if det, ok := x.Detail().(prov.OverrideDetail); ok {
				ov.Cause = det.Cause.String()
			}
			out.Overrides = append(out.Overrides, ov)
		}
		for _, in := range x.Inputs() {
			visit(in, depth+1)
		}
	}
	visit(d, 0)
	return out
}

func (g *Graph) origin(d *prov.Derivation) Origin {
	o := Origin{Op: d.Op().String(), Pos: g.derivPos(d), Includes: []ChainLink{}}
	switch det := d.Detail().(type) {
	case prov.ParseDetail:
		o.Lexeme, o.Tag, o.Style = det.Lexeme, det.Tag, det.Style.String()
	case prov.InjectDetail:
		o.Reason, o.Upstream = det.Reason, det.Upstream
	case prov.PolicyInjectDetail:
		o.Reason = det.Fixture
	}
	if o.Pos != nil {
		o.Includes = g.IncludeChain(o.Pos.Doc)
	}
	return o
}

func (g *Graph) step(d *prov.Derivation, depth int) Step {
	s := Step{Depth: depth, Op: d.Op().String(), Stage: d.Stage().String(), Pos: g.derivPos(d), Chain: []ExtendsLink{}, Docs: []string{}}
	det := d.Detail()
	if det != nil {
		s.Detail = det.String()
	}
	switch det := det.(type) {
	case prov.OverrideDetail:
		s.Cause = det.Cause.String()
	case prov.ExtendsDetail:
		for _, l := range det.Chain {
			s.Chain = append(s.Chain, ExtendsLink{Name: l.Name, Pos: g.Position(l.Pos)})
		}
	case prov.ReferenceDetail:
		s.Target = det.Target.Dotted()
		s.Tag = g.Position(det.Tag)
	case prov.AliasDetail:
		s.Anchor = det.Anchor
		s.Tag = g.Position(det.Alias)
	case prov.IncludeMergeDetail:
		for _, id := range det.Docs {
			s.Docs = append(s.Docs, g.Name(id))
		}
	}
	return s
}

// lexemeOf returns the lexeme of d's single origin when that origin is a
// parsed scalar, else "".
func lexemeOf(d *prov.Derivation) string {
	o := d.Origins()
	if len(o) != 1 {
		return ""
	}
	if det, ok := o[0].Detail().(prov.ParseDetail); ok && det.Tag != "!!map" && det.Tag != "!!seq" {
		return det.Lexeme
	}
	return ""
}

// valueText renders a value for output: Ruby's inspect form (tree.Node.String).
func valueText(n *tree.Node) string {
	if n == nil {
		return "nil"
	}
	return n.String()
}

// Enclosing is a step applied to a collection that encloses a value and
// carried it along without deriving it again: a !reference or an alias whose
// result holds the value, or an entry's in-place rewrite (normalize) that
// wrapped it, such as retry:when. The value's own derivation does not show it.
type Enclosing struct {
	// Of is the path of the enclosing collection.
	Of prov.Path `json:"of"`
	Step
}

// enclosing returns the transport steps of the ancestors of the value at p
// under root, nearest ancestor first.
func (g *Graph) enclosing(root *tree.Node, p prov.Path) []Enclosing {
	out := []Enclosing{}
	if root == nil {
		return out
	}
	segs := p.Segments()
	for i := len(segs) - 1; i >= 0; i-- {
		ap := prov.NewPath(segs[:i]...)
		n, ok := tree.Lookup(root, ap)
		if !ok {
			continue
		}
		for _, d := range transports(n.Derivation()) {
			out = append(out, Enclosing{Of: ap, Step: g.step(d, 0)})
		}
	}
	return out
}

// transports returns the reference, alias and normalize derivations on the
// main line of d (d, then its first input, and so on), outermost first. A
// reference is followed by the steps (extends, <<) that carried its tag to
// its position.
func transports(d *prov.Derivation) []*prov.Derivation {
	var out []*prov.Derivation
	for d != nil && !d.IsLeaf() {
		if op := d.Op(); op == prov.OpReference || op == prov.OpAlias || op == prov.OpNormalize {
			out = append(out, d)
		}
		if in := d.Inputs(); d.Op() == prov.OpReference && len(in) > 1 {
			for r := in[1]; !r.IsLeaf(); r = r.Inputs()[0] {
				out = append(out, r)
			}
		}
		d = d.Inputs()[0]
	}
	return out
}
