// Package bench holds the baseline benchmarks of the engine
// (docs/explanation/testing.md §7): engine.Run end to end on a small
// configuration, on the Auto-DevOps template, on a parallel:matrix of 200 jobs,
// on a synthetic configuration of 500, 1,000 and 2,000 jobs with three-level
// extends chains and local includes, and on GitLab's own configuration when
// GITLAB_MONOREPO_DIR names a checkout, plus one benchmark per stage. Three of
// them have a budget (TestBudgets). It has no production code; run it with
// `mise run bench` and `mise run bench-budgets`.
package bench
