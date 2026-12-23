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

const (
	incompleteButComplete = `^\[diag\] none : an incomplete diagnostic was recorded but the result is complete$`
	exitZeroWithError     = `^\[diag\] none : ExitCode 0, Diags\.ExitCode\(true\) is 1$`
	exitInvalidIncomplete = `^\[diag\] none : ExitCode 1, Diags\.ExitCode\(false\) is 2$`
)

var knownViolations = []knownViolation{
	{"gct-wny", "include-forms/component-context.txtar", `^\[derivation\] .*\{component data of lock entry .*: op inject cannot be produced by stage included$`},

	// Every diagnostic of the simulation: simulate.Run does not advance Result.Last.
	{"gct-NEW-1", "", `^\[diag\] none : diagnostic of stage simulate from a run that ended at logic: `},

	{"gct-NEW-2", "rules/compare-to-non-ascii-path.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/merge-request-changes.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/merge-request-no-changes.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-merge-request.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-api.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-merge-request.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-pipeline.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-push-branch.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-push-tag.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-schedule.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-trigger.txtar", incompleteButComplete},
	{"gct-NEW-2", "variables/predefined-names-web.txtar", incompleteButComplete},
	{"gct-NEW-2", "workflow-rules/trigger.txtar", incompleteButComplete},
	{"gct-NEW-2", "workflow-rules/user-not-given.txtar", incompleteButComplete},

	{"gct-NEW-3", "simulate/include-left-out.txtar", exitZeroWithError},
	{"gct-NEW-3", "simulate/include-left-out-branch.txtar", exitZeroWithError},

	{"gct-NEW-4", "simulate/variables-blank-key.txtar", exitInvalidIncomplete},
	{"gct-NEW-4", "simulate/variables-invalid-key.txtar", exitInvalidIncomplete},
	{"gct-NEW-4", "simulate/variables-long-key.txtar", exitInvalidIncomplete},
	{"gct-NEW-4", "simulate/variables-repeated-key.txtar", exitInvalidIncomplete},
	{"gct-NEW-4", "simulate/variables-repeated-keys.txtar", exitInvalidIncomplete},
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
