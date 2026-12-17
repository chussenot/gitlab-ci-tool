// Package bench holds the baseline benchmarks of the engine
// (docs/explanation/testing.md §7): engine.Run end to end on a small
// configuration, on the largest GitLab template the engine loads, and on a
// synthetic configuration of 500, 1,000 and 2,000 jobs with three-level extends
// chains and local includes, plus one benchmark per stage. It has no production
// code; run it with `mise run bench`.
package bench
