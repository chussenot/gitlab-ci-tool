package bench

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// TestBudgets fails when a workload passes its budget. It measures time, so it
// runs only when BENCH_BUDGETS is set: `mise run bench-budgets`, which
// .github/workflows/bench.yml runs every night.
func TestBudgets(t *testing.T) {
	if os.Getenv("BENCH_BUDGETS") == "" {
		t.Skip("BENCH_BUDGETS is unset: run `mise run bench-budgets`")
	}
	for _, w := range workloads() {
		t.Run(w.name, func(t *testing.T) {
			// The fastest of five runs: another process can only slow one down.
			ms, allocs := 0.0, int64(0)
			for i := range 5 {
				r := testing.Benchmark(func(b *testing.B) {
					for b.Loop() {
						run(w.fs, prov.StageNone)
					}
				})
				if r.N == 0 {
					t.Fatal("the benchmark did not run")
				}
				if d := float64(r.T.Nanoseconds()) / float64(r.N) / 1e6; i == 0 || d < ms {
					ms = d
				}
				if a := r.AllocsPerOp(); i == 0 || a < allocs {
					allocs = a
				}
			}
			t.Logf("%s: %.1f ms (budget %.3g), %d allocs (budget %d)", w.name, ms, w.budgetMS(), allocs, w.budgetAllocs())
			if ms > w.budgetMS() {
				t.Errorf("%s takes %.1f ms, over its budget of %.3g ms", w.name, ms, w.budgetMS())
			}
			if allocs > w.budgetAllocs() {
				t.Errorf("%s makes %d allocations, over its budget of %d", w.name, allocs, w.budgetAllocs())
			}
		})
	}
}

// TestWorkloads checks that every workload runs without an error, on every
// stage, and has the jobs its name says.
func TestWorkloads(t *testing.T) {
	for _, w := range workloads() {
		if n := mustRun(t, w.fs).Builds.Len(); n != w.jobs {
			t.Errorf("%s has %d jobs, want %d", w.name, n, w.jobs)
		}
	}
}

// TestBudgetsAreDocumented compares workloads with the table of testing.md §7.1.
func TestBudgetsAreDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../docs/explanation/testing.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range workloads() {
		row := fmt.Sprintf("| `%s` | %.3g ms | %.3g ms | %d | %d |\n", w.name, w.baseMS, w.budgetMS(), w.baseAllocs, w.budgetAllocs())
		if !strings.Contains(string(doc), row) {
			t.Errorf("docs/explanation/testing.md §7.1 has no row\n%s", row)
		}
	}
}
