//go:build !provstub

package prov

// New builds a derivation from s. It copies the Inputs and Shadowed slices
// and the Pos span, so later changes to s do not affect the result. New does
// not validate: use Check (normally in tests) to assert the invariants.
func New(s Spec) *Derivation {
	d := &Derivation{
		op:       s.Op,
		stage:    s.Stage,
		inputs:   cloneDerivs(s.Inputs),
		shadowed: cloneDerivs(s.Shadowed),
		detail:   s.Detail,
	}
	if d.stage == StageNone {
		d.stage = s.Op.Stage()
	}
	if s.Pos != nil {
		d.hasPos, d.pos = true, *s.Pos
	}
	return d
}
