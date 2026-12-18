package prov

import (
	"fmt"
	"slices"
)

// Derivation is one step in the history of a value: which operation (Op) in
// which Stage produced it, at which source site (Pos), from which values
// (Inputs), replacing which values (Shadowed), with which op-specific facts
// (Detail). Every tree node points to exactly one Derivation.
//
// Derivations form a DAG. Following Inputs from any derivation reaches the
// original values that contributed to it (its Origins): OpParse derivations
// pointing at source positions, or OpInject / OpPolicyInject derivations for
// values GitLab synthesises. Shadowed edges lead to the definitions that lost
// to this one in a merge.
//
// A Derivation is immutable: build it with New (or a convenience constructor)
// and share the pointer freely. Its zero value is not useful; a nil
// *Derivation is never valid provenance (Check reports it).
type Derivation struct {
	op       Op
	stage    Stage
	hasPos   bool
	pos      Span
	inputs   []*Derivation
	shadowed []*Derivation
	detail   Detail
}

// Spec is the description of a derivation to build with New. It is a plain
// value: New copies what it needs, so a Spec can be reused or modified after
// the call.
type Spec struct {
	// Op is the operation. Required.
	Op Op
	// Stage is the stage producing the derivation. When zero (StageNone),
	// New uses Op.Stage(), the op's home stage.
	Stage Stage
	// Pos is the syntactic site of the operation, or nil when there is none
	// (synthesised values, merges without a single site). Required for
	// OpParse.
	Pos *Span
	// Inputs are the derivations of the values that contributed, in a
	// deterministic, meaningful order (merge order, chain order). Empty for
	// terminal ops (parse, inject, policy-inject), non-empty otherwise.
	Inputs []*Derivation
	// Shadowed are the derivations of the values this one replaced, in the
	// order they were defined. Only ops for which Op.CanShadow is true have
	// them.
	Shadowed []*Derivation
	// Detail holds the op-specific facts; nil or of the op's Detail type.
	Detail Detail
}

func cloneDerivs(in []*Derivation) []*Derivation {
	if len(in) == 0 {
		return nil
	}
	return slices.Clip(slices.Clone(in))
}

// Parse returns the OpParse derivation of a value written at span, in stage
// StageLoaded.
func Parse(span Span, detail ParseDetail) *Derivation {
	return New(Spec{Op: OpParse, Pos: &span, Detail: detail})
}

// Inject returns an OpInject derivation produced by stage (StageMerged for
// edge stages, StageComposed for implicit defaults, …). It has no position
// and no inputs.
func Inject(stage Stage, detail InjectDetail) *Derivation {
	return New(Spec{Op: OpInject, Stage: stage, Detail: detail})
}

// PolicyInject returns an OpPolicyInject derivation (stage StageInjected)
// for a value GitLab added server-side, with no source in the repository.
func PolicyInject(detail PolicyInjectDetail) *Derivation {
	return New(Spec{Op: OpPolicyInject, Detail: detail})
}

// Override returns an OpOverride derivation in stage: winner replaced the
// shadowed values (losers, in definition order). pos is the site of the
// winning definition, or nil.
func Override(stage Stage, pos *Span, winner *Derivation, shadowed []*Derivation, detail OverrideDetail) *Derivation {
	return New(Spec{Op: OpOverride, Stage: stage, Pos: pos, Inputs: []*Derivation{winner}, Shadowed: shadowed, Detail: detail})
}

// Op returns the operation that produced the value.
func (d *Derivation) Op() Op { return d.op }

// Stage returns the stage that produced the value.
func (d *Derivation) Stage() Stage { return d.stage }

// Pos returns the syntactic site of the operation and true, or the zero Span
// and false when the derivation has none.
func (d *Derivation) Pos() (Span, bool) { return d.pos, d.hasPos }

// Inputs returns the derivations of the values that contributed, in order.
// The slice is shared with d and must not be modified.
func (d *Derivation) Inputs() []*Derivation { return d.inputs }

// Shadowed returns the derivations of the values this one replaced. The
// slice is shared with d and must not be modified.
func (d *Derivation) Shadowed() []*Derivation { return d.shadowed }

// Detail returns the op-specific facts, or nil.
func (d *Derivation) Detail() Detail { return d.detail }

// IsLeaf reports whether d has no inputs. In a valid DAG the leaves are
// exactly the terminal ops (Op.IsTerminal).
func (d *Derivation) IsLeaf() bool { return len(d.inputs) == 0 }

// IsJoin reports whether d is a join: a merge derivation with no position,
// no detail and several inputs, recording one value that reached a key by
// several routes (ADR-0010 rule 2). A join is not a step of its own: each
// input carries its route.
func (d *Derivation) IsJoin() bool {
	return len(d.inputs) > 1 && !d.hasPos && d.detail == nil
}

// String returns a one-line summary: op, stage, position and detail, for
// example `parse@loaded doc0:3:8-3:19 {lexeme "golang" style plain tag !!str}`.
// It does not describe inputs.
func (d *Derivation) String() string {
	if d == nil {
		return "<nil>"
	}
	s := d.op.String() + "@" + d.stage.String()
	if d.hasPos {
		s += " " + d.pos.String()
	}
	if d.detail != nil {
		s += " {" + d.detail.String() + "}"
	}
	return s
}

// Edges selects which edges a walk follows.
type Edges uint8

const (
	// InputEdges follows Inputs only: the values that contributed.
	InputEdges Edges = 1 << iota
	// ShadowedEdges follows Shadowed only: the values that lost.
	ShadowedEdges
	// AllEdges follows both Inputs and Shadowed.
	AllEdges = InputEdges | ShadowedEdges
)

// Walk visits d and every derivation reachable from it through the selected
// edges, each exactly once, in depth-first pre-order: a derivation, then its
// Inputs in order, then its Shadowed in order. If fn returns false the
// derivations reachable only through the visited one are not visited. Walk is
// safe on cyclic graphs (which New cannot build) and does nothing for a nil d.
// The order is deterministic.
func (d *Derivation) Walk(edges Edges, fn func(*Derivation) bool) {
	if d == nil {
		return
	}
	seen := map[*Derivation]struct{}{}
	stack := []*Derivation{d}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == nil {
			continue
		}
		if _, ok := seen[cur]; ok {
			continue
		}
		seen[cur] = struct{}{}
		if !fn(cur) {
			continue
		}
		// Push in reverse so that the first input is visited first.
		if edges&ShadowedEdges != 0 {
			for i := len(cur.shadowed) - 1; i >= 0; i-- {
				stack = append(stack, cur.shadowed[i])
			}
		}
		if edges&InputEdges != 0 {
			for i := len(cur.inputs) - 1; i >= 0; i-- {
				stack = append(stack, cur.inputs[i])
			}
		}
	}
}

// Origins returns the leaves reachable from d through Inputs only: the
// original values that contributed to d ("why-provenance"). They are parse
// derivations, or inject / policy-inject derivations for synthesised values.
// Each appears once, in Walk order. d itself is returned when it is a leaf.
// Only the first input of an OpReference is followed: its second is the
// route of the !reference tag, which did not write the value.
func (d *Derivation) Origins() []*Derivation {
	var out []*Derivation
	seen := map[*Derivation]bool{}
	var rec func(x *Derivation)
	rec = func(x *Derivation) {
		if x == nil || seen[x] {
			return
		}
		seen[x] = true
		if x.IsLeaf() {
			out = append(out, x)
		}
		in := x.inputs
		if x.op == OpReference && len(in) > 1 {
			in = in[:1]
		}
		for _, i := range in {
			rec(i)
		}
	}
	rec(d)
	return out
}

// Leaves returns every leaf reachable from d through Inputs and Shadowed:
// the origins of d and of every value it, or any of its inputs, overrode.
// Each appears once, in Walk order.
func (d *Derivation) Leaves() []*Derivation { return d.leaves(AllEdges) }

func (d *Derivation) leaves(edges Edges) []*Derivation {
	var out []*Derivation
	d.Walk(edges, func(x *Derivation) bool {
		if x.IsLeaf() {
			out = append(out, x)
		}
		return true
	})
	return out
}

// CheckError is the error Check returns: the first derivation found to break
// an invariant, and why.
type CheckError struct {
	// Deriv is the offending derivation; nil when the problem is a nil
	// derivation.
	Deriv *Derivation
	// Reason describes the broken invariant.
	Reason string
}

// Error returns "prov: invalid derivation <summary>: <reason>".
func (e *CheckError) Error() string {
	return fmt.Sprintf("prov: invalid derivation %s: %s", e.Deriv, e.Reason)
}

// Check verifies the structural invariants of d and of every derivation
// reachable from it through Inputs and Shadowed, and returns a *CheckError
// for the first violation (nil if there is none). The invariants:
//
//   - no derivation is nil, and no Inputs or Shadowed entry is nil;
//   - Op is valid and Op.AllowedIn(Stage);
//   - terminal ops (parse, inject, policy-inject) have no inputs, every
//     other op has at least one;
//   - OpParse has a position; any position present is a valid Span;
//   - only ops whose CanShadow is true have Shadowed entries;
//   - a non-nil Detail is of the op's Detail type (Detail.Op() == Op);
//   - the graph has no cycle.
//
// Check is meant for tests and debug assertions; its cost is linear in the
// size of the reachable graph.
func (d *Derivation) Check() error {
	if d == nil {
		return &CheckError{Reason: "nil derivation"}
	}
	const (
		white = iota
		grey
		black
	)
	color := map[*Derivation]int{}
	// Iterative DFS with explicit exit markers, so deep chains cannot
	// overflow the stack.
	type frame struct {
		d    *Derivation
		exit bool
	}
	stack := []frame{{d: d}}
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if f.exit {
			color[f.d] = black
			continue
		}
		switch color[f.d] {
		case grey:
			return &CheckError{Deriv: f.d, Reason: "cycle through this derivation"}
		case black:
			continue
		}
		if err := f.d.checkLocal(); err != nil {
			return err
		}
		color[f.d] = grey
		stack = append(stack, frame{d: f.d, exit: true})
		for _, next := range [][]*Derivation{f.d.shadowed, f.d.inputs} {
			for i := len(next) - 1; i >= 0; i-- {
				c := next[i]
				if color[c] == grey {
					return &CheckError{Deriv: c, Reason: "cycle through this derivation"}
				}
				if color[c] == white {
					stack = append(stack, frame{d: c})
				}
			}
		}
	}
	return nil
}

// checkLocal checks the invariants of d alone.
func (d *Derivation) checkLocal() error {
	bad := func(format string, args ...any) error {
		return &CheckError{Deriv: d, Reason: fmt.Sprintf(format, args...)}
	}
	if !d.op.IsValid() {
		return bad("invalid op %d", uint8(d.op))
	}
	if !d.stage.IsValid() {
		return bad("invalid stage %d", uint8(d.stage))
	}
	if !d.op.AllowedIn(d.stage) {
		return bad("op %s cannot be produced by stage %s", d.op, d.stage)
	}
	if d.op.IsTerminal() && len(d.inputs) > 0 {
		return bad("terminal op %s has %d inputs", d.op, len(d.inputs))
	}
	if !d.op.IsTerminal() && len(d.inputs) == 0 {
		return bad("op %s has no inputs", d.op)
	}
	if d.op.NeedsPos() && !d.hasPos {
		return bad("op %s has no position", d.op)
	}
	if d.hasPos && !d.pos.IsValid() {
		return bad("invalid position %+v", d.pos)
	}
	if len(d.shadowed) > 0 && !d.op.CanShadow() {
		return bad("op %s cannot shadow values", d.op)
	}
	if d.detail != nil && d.detail.Op() != d.op {
		return bad("detail of op %s on op %s", d.detail.Op(), d.op)
	}
	for i, in := range d.inputs {
		if in == nil {
			return bad("input %d is nil", i)
		}
	}
	for i, s := range d.shadowed {
		if s == nil {
			return bad("shadowed %d is nil", i)
		}
	}
	return nil
}
