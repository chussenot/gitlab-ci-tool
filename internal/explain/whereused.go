package explain

import (
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Target selects source positions for WhereUsed: a whole document, one line
// of it, or a span.
type Target struct {
	Doc prov.DocID
	// Line, when not 0, selects the positions that start on that line. A
	// block mapping or sequence is not selected by the line of its first
	// entry: it has no token of its own there.
	Line int32
	// Span, when valid, selects the positions overlapping it (Doc and Line
	// are then ignored).
	Span prov.Span
}

func (t Target) match(s prov.Span) bool {
	if !s.IsValid() {
		return false
	}
	if t.Span.IsValid() {
		if s.Doc() != t.Span.Doc() {
			return false
		}
		if s.IsEmpty() || t.Span.IsEmpty() {
			return t.Span.Contains(s.Start) || s.Contains(t.Span.Start) || s.Start == t.Span.Start
		}
		return s.Start.Offset < t.Span.End.Offset && t.Span.Start.Offset < s.End.Offset
	}
	return s.Doc() == t.Doc && (t.Line == 0 || s.Start.Line == t.Line)
}

// The roles a source position plays in a value's history.
const (
	// RoleOrigin: the value (or part of it) was written there.
	RoleOrigin = "origin"
	// RoleVia: an operation on the value's way was written there (an
	// extends name, a !reference tag, an alias, an overriding definition…).
	RoleVia = "via"
	// RoleShadowed: a definition written there lost to the value.
	RoleShadowed = "shadowed"
)

// Use is one final value a target position contributes to.
type Use struct {
	Path prov.Path `json:"path"`
	Kind string    `json:"kind"`
	// Value is the value in Ruby's inspect form.
	Value string `json:"value"`
	// Role is RoleOrigin, RoleVia or RoleShadowed: the strongest role any
	// matching position plays (origin, then via, then shadowed).
	Role string `json:"role"`
	// Op is the operation of the first derivation found in that role.
	Op string `json:"op"`
	// Pos is that derivation's position.
	Pos Position `json:"pos"`
}

// Uses is the answer of WhereUsed.
type Uses struct {
	Uses []Use `json:"uses"`
}

// JSON returns the uses as indented JSON with a trailing newline.
func (u *Uses) JSON() ([]byte, error) { return marshal(u) }

// WhereUsed answers "what does this line affect?": every value under root
// (in tree.Walk order, collections included) whose derivation has a
// position matching t — as an origin (through inputs), as the site of a step
// (through inputs, or a !reference or alias of an enclosing collection), or
// anywhere in what the value shadowed.
func WhereUsed(root *tree.Node, g *Graph, t Target) *Uses {
	out := &Uses{Uses: []Use{}}
	if root == nil {
		return out
	}
	// carried[p] holds the transport steps (!reference, alias) of p and its
	// ancestors: a value inside a referenced collection came through them.
	carried := map[string][]*prov.Derivation{}
	tree.Walk(root, func(p prov.Path, n *tree.Node) bool {
		var outer []*prov.Derivation
		if !p.IsRoot() {
			outer = carried[p.Parent().Dotted()]
		}
		if n.Kind().IsCollection() {
			carried[p.Dotted()] = append(append([]*prov.Derivation(nil), outer...), transports(n.Derivation())...)
		}
		if u, ok := use(g, n.Derivation(), outer, t); ok {
			u.Path, u.Kind, u.Value = p, n.Kind().String(), valueText(n)
			out.Uses = append(out.Uses, u)
		}
		return true
	})
	return out
}

func use(g *Graph, d *prov.Derivation, outer []*prov.Derivation, t Target) (Use, bool) {
	rank := map[string]int{RoleOrigin: 0, RoleVia: 1, RoleShadowed: 2}
	var best Use
	found := false
	consider := func(x *prov.Derivation, role string) {
		sp, ok := x.Pos()
		if !ok || !t.match(sp) || (t.Line != 0 && !t.Span.IsValid() && blockCollection(x)) {
			return
		}
		if !found || rank[role] < rank[best.Role] {
			best = Use{Role: role, Op: x.Op().String(), Pos: *g.position(sp)}
			found = true
		}
	}
	// Inputs-reachable derivations: origins and via steps.
	var lost []*prov.Derivation
	origins := map[*prov.Derivation]bool{}
	for _, o := range d.Origins() {
		origins[o] = true
	}
	d.Walk(prov.InputEdges, func(x *prov.Derivation) bool {
		if origins[x] {
			consider(x, RoleOrigin)
		} else {
			consider(x, RoleVia)
		}
		lost = append(lost, x.Shadowed()...)
		return true
	})
	for _, x := range outer {
		consider(x, RoleVia)
	}
	// Everything reachable from a shadowed value.
	seen := map[*prov.Derivation]bool{}
	for _, l := range lost {
		l.Walk(prov.AllEdges, func(x *prov.Derivation) bool {
			if seen[x] {
				return false
			}
			seen[x] = true
			consider(x, RoleShadowed)
			return true
		})
	}
	return best, found
}

// blockCollection reports whether d parses a block mapping or sequence.
func blockCollection(d *prov.Derivation) bool {
	det, ok := d.Detail().(prov.ParseDetail)
	return ok && det.Style == prov.StyleBlock
}
