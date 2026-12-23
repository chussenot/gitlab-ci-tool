package prov

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func span(doc DocID, line int32) Span {
	start := Pos{Doc: doc, Line: line, Col: 1, Offset: line * 10}
	end := Pos{Doc: doc, Line: line, Col: 5, Offset: line*10 + 4}
	return SpanOf(start, end)
}

func parse(doc DocID, line int32, lexeme string) *Derivation {
	return Parse(span(doc, line), ParseDetail{Lexeme: lexeme, Style: StylePlain, Tag: "!!str"})
}

func TestNewCopiesAndDefaults(t *testing.T) {
	a, b := parse(0, 1, "a"), parse(0, 2, "b")
	inputs := []*Derivation{a}
	sp := span(0, 3)
	spec := Spec{Op: OpOverride, Pos: &sp, Inputs: inputs, Shadowed: []*Derivation{b}, Detail: OverrideDetail{Cause: OpIncludeMerge}}
	d := New(spec)
	inputs[0], sp = b, Span{}
	spec.Shadowed[0] = a
	if d.Inputs()[0] != a || d.Shadowed()[0] != b {
		t.Error("New must copy Inputs and Shadowed")
	}
	if got, ok := d.Pos(); !ok || got != span(0, 3) {
		t.Errorf("New must copy Pos, got %v %v", got, ok)
	}
	if d.Stage() != StageIncluded {
		t.Errorf("default stage = %s, want the op's home stage", d.Stage())
	}
	if cap(d.Inputs()) != len(d.Inputs()) {
		t.Error("Inputs must be clipped so an append cannot write into d")
	}
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
	if got := d.String(); got != "override@included doc0:3:1-3:5 {by include-merge, doc0 over []}" {
		t.Errorf("String = %q", got)
	}
}

func TestConstructors(t *testing.T) {
	p := parse(1, 4, "x")
	if p.Op() != OpParse || p.Stage() != StageLoaded || !p.IsLeaf() || p.Detail().(ParseDetail).Lexeme != "x" {
		t.Errorf("Parse = %s", p)
	}
	in := Inject(StageMerged, InjectDetail{Reason: "edge stage .pre"})
	if _, ok := in.Pos(); ok || in.Stage() != StageMerged || in.Check() != nil {
		t.Errorf("Inject = %s", in)
	}
	pi := PolicyInject(PolicyInjectDetail{Fixture: "f1"})
	if pi.Stage() != StageInjected || pi.Check() != nil {
		t.Errorf("PolicyInject = %s", pi)
	}
	o := Override(StageExtended, nil, p, []*Derivation{in}, OverrideDetail{Cause: OpExtends})
	if o.Op() != OpOverride || o.Stage() != StageExtended || o.Check() != nil {
		t.Errorf("Override = %s: %v", o, o.Check())
	}
	var nilD *Derivation
	if nilD.String() != "<nil>" {
		t.Error("nil String")
	}
}

// diamond builds: top = override(include-merge(a, b), shadowed: [c]),
// where c = coerce(a). a, b, c are reachable; a twice.
func diamond() (top, a, b, c *Derivation) {
	a, b = parse(0, 1, "a"), parse(1, 1, "b")
	c = New(Spec{Op: OpCoerce, Inputs: []*Derivation{a}, Detail: CoerceDetail{Lexeme: "a", Rule: "bool"}})
	merge := New(Spec{Op: OpIncludeMerge, Inputs: []*Derivation{a, b}, Detail: IncludeMergeDetail{Docs: []DocID{1, 0}}})
	top = Override(StageIncluded, nil, merge, []*Derivation{c}, OverrideDetail{Cause: OpIncludeMerge})
	return top, a, b, c
}

func TestWalkOriginsLeaves(t *testing.T) {
	top, a, b, c := diamond()
	if err := top.Check(); err != nil {
		t.Fatal(err)
	}
	var order []*Derivation
	top.Walk(AllEdges, func(d *Derivation) bool { order = append(order, d); return true })
	merge := top.Inputs()[0]
	if want := []*Derivation{top, merge, a, b, c}; !slices.Equal(order, want) {
		t.Errorf("walk order: got %v want %v", order, want)
	}
	if got := top.Origins(); !slices.Equal(got, []*Derivation{a, b}) {
		t.Errorf("Origins = %v", got)
	}
	// a is the only leaf under c, already seen through the inputs.
	if got := top.Leaves(); !slices.Equal(got, []*Derivation{a, b}) {
		t.Errorf("Leaves = %v", got)
	}
	// Shadowed only: top, then c, then nothing (c's input is an input edge).
	order = nil
	top.Walk(ShadowedEdges, func(d *Derivation) bool { order = append(order, d); return true })
	if !slices.Equal(order, []*Derivation{top, c}) {
		t.Errorf("shadowed walk: %v", order)
	}
	// Pruning: refusing merge skips a and b, but a is still reached via c.
	order = nil
	top.Walk(AllEdges, func(d *Derivation) bool { order = append(order, d); return d != merge })
	if !slices.Equal(order, []*Derivation{top, merge, c, a}) {
		t.Errorf("pruned walk: %v", order)
	}
	if got := a.Origins(); !slices.Equal(got, []*Derivation{a}) {
		t.Errorf("leaf Origins = %v", got)
	}
	var nilD *Derivation
	nilD.Walk(AllEdges, func(*Derivation) bool { t.Error("visited nil"); return true })
}

func TestWalkSharedDAGIsLinear(t *testing.T) {
	// An alias bomb: each level aliases the previous one twice. 2^60 paths,
	// 61 derivations.
	d := parse(0, 1, "lol")
	for range 60 {
		d = New(Spec{Op: OpAlias, Inputs: []*Derivation{d, d}, Detail: AliasDetail{Anchor: "x"}})
	}
	n := 0
	d.Walk(AllEdges, func(*Derivation) bool { n++; return true })
	if n != 61 {
		t.Errorf("visited %d derivations, want 61", n)
	}
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestCheckNegatives(t *testing.T) {
	p := parse(0, 1, "p")
	sp := span(0, 2)
	tests := []struct {
		name string
		d    *Derivation
		want string
	}{
		{"nil", nil, "nil derivation"},
		{"op none", New(Spec{Stage: StageLoaded, Pos: &sp}), "invalid op"},
		{"unknown op", New(Spec{Op: Op(77), Stage: StageLoaded}), "invalid op"},
		{"wrong stage", New(Spec{Op: OpParse, Stage: StageComposed, Pos: &sp}), "cannot be produced by stage composed"},
		{"invalid stage", New(Spec{Op: OpParse, Stage: Stage(42), Pos: &sp}), "invalid stage"},
		{"parse without pos", New(Spec{Op: OpParse}), "has no position"},
		{"parse with inputs", New(Spec{Op: OpParse, Pos: &sp, Inputs: []*Derivation{p}}), "terminal op parse has 1 inputs"},
		{"inject with inputs", New(Spec{Op: OpInject, Stage: StageMerged, Inputs: []*Derivation{p}}), "terminal op inject"},
		{"coerce without inputs", New(Spec{Op: OpCoerce}), "op coerce has no inputs"},
		{"invalid pos", New(Spec{Op: OpParse, Pos: &Span{Start: Pos{Line: 1, Col: 1}}}), "invalid position"},
		{"reference shadows", New(Spec{Op: OpReference, Inputs: []*Derivation{p}, Shadowed: []*Derivation{p}}), "cannot shadow"},
		{"wrong detail", New(Spec{Op: OpParse, Pos: &sp, Detail: CoerceDetail{}}), "detail of op coerce on op parse"},
		{"nil input", New(Spec{Op: OpAlias, Inputs: []*Derivation{nil}}), "input 0 is nil"},
		{"nil shadowed", New(Spec{Op: OpOverride, Inputs: []*Derivation{p}, Shadowed: []*Derivation{nil}}), "shadowed 0 is nil"},
		{"deep bad input", New(Spec{Op: OpAlias, Inputs: []*Derivation{New(Spec{Op: OpExtends, Stage: StageExtended})}}), "op extends has no inputs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.d.Check()
			var ce *CheckError
			if !errors.As(err, &ce) {
				t.Fatalf("Check() = %v, want a *CheckError", err)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Check() = %q, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestCheckCycle(t *testing.T) {
	// New cannot build a cycle; forge one to prove Check and Walk survive it.
	a := New(Spec{Op: OpAlias, Inputs: []*Derivation{parse(0, 1, "x")}})
	b := New(Spec{Op: OpAlias, Inputs: []*Derivation{a}})
	a.inputs[0] = b
	if err := b.Check(); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("Check() = %v, want a cycle error", err)
	}
	n := 0
	b.Walk(AllEdges, func(*Derivation) bool { n++; return true })
	if n != 2 {
		t.Errorf("walk visited %d, want 2", n)
	}
	self := New(Spec{Op: OpOverride, Inputs: []*Derivation{parse(0, 1, "x")}})
	self.shadowed = []*Derivation{self}
	if err := self.Check(); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("self cycle: Check() = %v", err)
	}
}

func TestDecision(t *testing.T) {
	d := Decision{Subject: KeyPath("build"), Outcome: OutcomeExcluded}
	if i, ok := d.MatchedRule(); ok || i != -1 {
		t.Error("no match")
	}
	two := 2
	d.Matched = &two
	d.Clauses = []ClauseTrace{{Rule: 2, Kind: ClauseIf, Expr: `$CI_PIPELINE_SOURCE == "push"`, Result: ResultTrue,
		Vars: []VarRead{{Name: "CI_PIPELINE_SOURCE", Value: "push", State: VarDefined, Source: "--context push.json"}}}}
	if i, ok := d.MatchedRule(); !ok || i != 2 {
		t.Error("match")
	}
}

// A result or a state nobody set is "not known", never "no" (ADR-0015).
func TestDecisionZeroValuesAreNotKnown(t *testing.T) {
	var c ClauseTrace
	var v VarRead
	if c.Result != ResultUndecided || c.Result.String() != "undecided" {
		t.Errorf("zero clause result = %v, want undecided", c.Result)
	}
	if v.State != VarUnknown || v.State.String() != "unknown" {
		t.Errorf("zero variable state = %v, want unknown", v.State)
	}
	if ResultOf(true) != ResultTrue || ResultOf(false) != ResultFalse {
		t.Error("ResultOf")
	}
	if ResultFalse.String() != "false" || ResultTrue.String() != "true" ||
		VarUndefined.String() != "undefined" || VarDefined.String() != "defined" {
		t.Error("String")
	}
}
