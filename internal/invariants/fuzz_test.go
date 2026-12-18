package invariants_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
)

// fuzzInvariants are the invariants FuzzEngine holds every input to: a
// derivation on every node with a well-formed DAG (invariant 1) and the
// diagnostics' marks, which include "no recovered panic". With
// FUZZ_ALL_INVARIANTS=1 every invariant outside knownGaps is checked, to
// explore.
var fuzzInvariants = map[string]bool{invariants.InvDerivation: true, invariants.InvDiag: true}

// FuzzEngine runs the engine on an entry file and one included file
// (inc.yml): it must never panic (the engine turns a panic into TOOL002,
// which the diag invariant rejects), every node must keep a valid derivation,
// and a second run must render byte-identical outputs.
func FuzzEngine(f *testing.F) {
	for i := range 40 {
		files := invariants.Generate(uint64(i))
		f.Add([]byte(files[invariants.Entry]), []byte(files["inc.yml"]))
	}
	f.Add([]byte("include: inc.yml\njob:\n  extends: .b\n  script: !reference [.b, script]\n"), []byte(".b: &x\n  script: [a]\n  <<: *x\n"))
	f.Add([]byte("a: &a [*a]\n"), []byte(""))
	f.Add([]byte("include:\n  - inc.yml\n  - inc.yml\n? [a, b]\n: c\n"), []byte("1: 2\n"))
	all := os.Getenv("FUZZ_ALL_INVARIANTS") == "1"
	f.Fuzz(func(t *testing.T, entry, inc []byte) {
		in := input{files: map[string]string{invariants.Entry: string(entry), "inc.yml": string(inc)}}
		res := in.run()
		for _, d := range res.Diags.All() {
			if d.Code == diag.TOOLInternal {
				t.Fatalf("engine panic: %s", d)
			}
		}
		for _, v := range invariants.Check(res) {
			if _, known := knownGaps[v.Invariant]; fuzzInvariants[v.Invariant] || all && !known {
				t.Error(v)
			}
		}
		if a, b := invariants.Outputs(res), invariants.Outputs(in.run()); !bytes.Equal(a, b) {
			t.Fatalf("two runs differ: %s", firstDiff(a, b))
		}
	})
}
