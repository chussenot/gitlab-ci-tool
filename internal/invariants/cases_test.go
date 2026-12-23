package invariants_test

import (
	"fmt"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
)

// TestCompatCases runs every single-run invariant on every case, replayed as
// compat.LocalEngine does: context, locked external includes, variables,
// feature flags and, for a dry_run case, the simulation. Only knownViolations
// are tolerated.
func TestCompatCases(t *testing.T) {
	cases := loadCases(t)
	met := make([]bool, len(knownViolations))
	ran := 0
	for _, c := range cases {
		t.Run(c.Path, func(t *testing.T) {
			ran++
			res, opts, why := c.Replay()
			if why != "" {
				t.Skip(why)
			}
			if c.Mode == compat.ModeDryRun {
				compat.Simulate(res, opts)
			}
			report(t, unknown(knownViolations, met, c.Path, invariants.Check(res)))
		})
	}
	if ran < len(cases) {
		return // -run picked some cases: an entry may have had no chance to occur
	}
	for i, k := range knownViolations {
		if !met[i] {
			t.Errorf("known violation no longer occurs, remove its entry: %+v", k)
		}
	}
}

// generated returns the generated inputs the tests run: many in a normal
// run, fewer with -short.
func generated() []input {
	n := 400
	if testing.Short() {
		n = 60
	}
	out := make([]input, n)
	for i := range out {
		out[i] = input{name: fmt.Sprintf("seed-%d", i), files: invariants.Generate(uint64(i))}
		out[i].opts.Entry = invariants.Entry
	}
	return out
}

// TestGenerated runs every single-run invariant on generated configurations.
func TestGenerated(t *testing.T) {
	for _, in := range generated() {
		t.Run(in.name, func(t *testing.T) {
			report(t, invariants.Check(in.run()))
			if t.Failed() {
				for name, data := range in.files {
					t.Logf("-- %s --\n%s", name, data)
				}
			}
		})
	}
}

// TestGenerateDeterministic: a seed names one configuration.
func TestGenerateDeterministic(t *testing.T) {
	a, b := invariants.Generate(42), invariants.Generate(42)
	if fmt.Sprint(a) != fmt.Sprint(b) {
		t.Fatal("Generate(42) differs between calls")
	}
	if fmt.Sprint(a) == fmt.Sprint(invariants.Generate(43)) {
		t.Fatal("Generate ignores its seed")
	}
}
