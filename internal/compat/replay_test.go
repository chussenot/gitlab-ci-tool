package compat

import "testing"

// TestCompatReplay replays every recorded case under testdata/compat through
// the engine below.
//
// PLUGGING THE REAL ENGINE IN: this is the one place. Replace StubEngine{}
// with an adapter that implements Engine (Run(*Case) Observed) on top of the
// real engine, set Observed.Implemented to the fields it now produces, and
// delete nothing else. Cases whose fields are not implemented stay
// "not-implemented"; the generated compatibility matrix follows.
func TestCompatReplay(t *testing.T) {
	RunAll(t, StubEngine{}) // <- swap the engine here
}
