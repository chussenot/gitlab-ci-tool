//go:build provstub

package prov

// stub is the one derivation every value carries in a provstub build.
var stub = &Derivation{op: OpParse}

// New returns a shared empty derivation without allocating or copying. This
// file exists only so that `mise run bench` can measure what provenance
// costs: a provstub build is not correct (every check on derivations fails)
// and must never be used for anything else.
func New(s Spec) *Derivation { return stub }
