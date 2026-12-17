package invariants_test

import (
	"bytes"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
)

// firstDiff locates the first differing line of two outputs.
func firstDiff(a, b []byte) string {
	la, lb := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := 0; i < len(la) && i < len(lb); i++ {
		if la[i] != lb[i] {
			return "line " + la[i] + "\n  vs " + lb[i]
		}
	}
	return "lengths differ"
}

// TestDeterminism runs every case and generated input several times, each
// on a fresh MemFS (so with a fresh map iteration order): twice in a row,
// with GOMAXPROCS=1, with a large GOMAXPROCS, and concurrently. Every
// rendered output and the diagnostics must be byte-identical.
func TestDeterminism(t *testing.T) {
	inputs := append(caseInputs(t), generated()...)
	want := make([][]byte, len(inputs))
	for i, in := range inputs {
		want[i] = invariants.Outputs(in.run())
	}
	check := func(label string, i int, got []byte) {
		if !bytes.Equal(got, want[i]) {
			t.Errorf("%s: %s: output differs from the first run: %s", inputs[i].name, label, firstDiff(want[i], got))
		}
	}
	for i, in := range inputs {
		check("second run", i, invariants.Outputs(in.run()))
	}

	prev := runtime.GOMAXPROCS(1)
	for i, in := range inputs {
		check("GOMAXPROCS=1", i, invariants.Outputs(in.run()))
	}
	runtime.GOMAXPROCS(4 * max(prev, 2))
	var wg sync.WaitGroup
	outs := make([][]byte, len(inputs))
	for i, in := range inputs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i] = invariants.Outputs(in.run())
		}()
	}
	wg.Wait()
	runtime.GOMAXPROCS(prev)
	for i := range inputs {
		check("concurrent, GOMAXPROCS raised", i, outs[i])
	}
}
