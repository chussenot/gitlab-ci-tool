package keyword

// WireJobsForTest puts Job, Bridge and Artifacts in place of the placeholders
// gct-i59 replaces for good, and returns the function that restores them. It
// lets the tests read the values of jobs before that wiring lands; Default and
// Inherit stay placeholders.
func WireJobsForTest() (restore func()) {
	oj, ob := jobPlaceholder, bridgePlaceholder
	jobPlaceholder, bridgePlaceholder = Job, Bridge
	var undo []func()
	for i, c := range Job.Children {
		if c.Def == jobArtifactsPlaceholder {
			Job.Children[i].Def = Artifacts
			undo = append(undo, func() { Job.Children[i].Def = c.Def })
		}
	}
	return func() {
		jobPlaceholder, bridgePlaceholder = oj, ob
		for _, u := range undo {
			u()
		}
	}
}
