package compat

import "testing"

// TestCompatReplay replays every recorded case under testdata/compat through
// the engine below: LocalEngine, the real engine (stages 1–8 and
// Result#builds). It sets
// Observed.Implemented to the fields it computes for each case (see its doc
// comment); cases whose recorded fields it does not compute stay
// "not-implemented", and the generated compatibility matrix follows.
func TestCompatReplay(t *testing.T) {
	RunAll(t, LocalEngine{})
}
