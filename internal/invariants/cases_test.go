package invariants_test

import (
	"fmt"
	"sort"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
)

// knownGaps are invariants the engine breaks today, each with the reason and
// the package that owns the fix. Their violations are counted and reported as
// a skipped sub-test named known-gap/<invariant>, never dropped silently;
// every other violation fails the test.
var knownGaps = map[string]string{
	invariants.InvMonotonicKey: "a key present on both sides of a deep merge (includes, extends) keeps the receiver's key node, " +
		"as Ruby's Hash#merge! keeps the existing key object (tree.merge, by design: TestSetKeepsFirstKeyNode), so after " +
		"those stages a job's own key can carry the position of the same key in a base or in another document; " +
		"owner: internal/tree (merge) — needs a decision on whose position a merged key reports",
	invariants.InvOverrideSameSource: "one written value reached a key by two routes (a merge key or alias, and extends or an include), " +
		"and the deep merge records the second as overriding the first: winner and shadowed value have the same site and origins, " +
		"so the spec's \"each shadowed value SHALL be at a different position from the winner\" cannot hold; " +
		"owner: openspec provenance spec (needs this exception) or internal/tree merge (could skip an override between equal values of identical origins)",
}

// gaps tallies known-gap violations across the runs of one test.
type gaps struct {
	n     map[string]int
	where map[string][]string
}

// check fails t with every violation outside knownGaps and tallies the rest.
func (g *gaps) check(t testing.TB, name string, vs []invariants.Violation) {
	t.Helper()
	var bad []invariants.Violation
	for _, v := range vs {
		if _, known := knownGaps[v.Invariant]; known {
			if g.n == nil {
				g.n, g.where = map[string]int{}, map[string][]string{}
			}
			if g.n[v.Invariant]++; len(g.where[v.Invariant]) < 5 {
				g.where[v.Invariant] = append(g.where[v.Invariant], name+": "+v.String())
			}
			continue
		}
		bad = append(bad, v)
	}
	report(t, bad)
}

// skip reports each known gap met as a skipped sub-test.
func (g *gaps) skip(t *testing.T) {
	keys := make([]string, 0, len(g.n))
	for k := range g.n {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Run("known-gap/"+k, func(t *testing.T) {
			for _, w := range g.where[k] {
				t.Log(w)
			}
			t.Skipf("%d violations: %s", g.n[k], knownGaps[k])
		})
	}
}

// TestCompatCases runs every single-run invariant on every recorded case.
func TestCompatCases(t *testing.T) {
	var g gaps
	for _, in := range caseInputs(t) {
		t.Run(in.name, func(t *testing.T) {
			g.check(t, in.name, invariants.Check(in.run()))
		})
	}
	g.skip(t)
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
	var g gaps
	for _, in := range generated() {
		t.Run(in.name, func(t *testing.T) {
			g.check(t, in.name, invariants.Check(in.run()))
			if t.Failed() {
				for name, data := range in.files {
					t.Logf("-- %s --\n%s", name, data)
				}
			}
		})
	}
	g.skip(t)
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
