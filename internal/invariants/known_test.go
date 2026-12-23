package invariants_test

import (
	"regexp"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
)

// knownViolation is one defect TestCompatCases tolerates: the violations of
// one case (every case when empty) whose text matches, filed as bead. The list
// may only shrink: an entry that no longer occurs fails the test.
type knownViolation struct {
	bead, caseName, match string
}

var knownViolations = []knownViolation{
	{"gct-wny", "include-forms/component-context.txtar", `^\[derivation\] .*\{component data of lock entry .*: op inject cannot be produced by stage included$`},
}

// unknown returns the violations of a case that no entry covers, and marks in
// met the entries that cover one.
func unknown(known []knownViolation, met []bool, caseName string, vs []invariants.Violation) []invariants.Violation {
	var out []invariants.Violation
next:
	for _, v := range vs {
		for i, k := range known {
			if (k.caseName == "" || k.caseName == caseName) && regexp.MustCompile(k.match).MatchString(v.String()) {
				met[i] = true
				continue next
			}
		}
		out = append(out, v)
	}
	return out
}

func TestUnknownViolations(t *testing.T) {
	known := []knownViolation{{"b", "a.txtar", `: known$`}, {"b", "", `: gone$`}}
	met := make([]bool, len(known))
	v := invariants.Violation{Invariant: invariants.InvDiag, Msg: "known"}
	if got := unknown(known, met, "a.txtar", []invariants.Violation{v}); len(got) != 0 || !met[0] || met[1] {
		t.Errorf("listed violation: unknown %v, met %v", got, met)
	}
	if got := unknown(known, met, "other.txtar", []invariants.Violation{v}); len(got) != 1 {
		t.Errorf("the entry of another case covered it: %v", got)
	}
}
