// Package compat replays recorded GitLab results against an engine.
//
// A compatibility case is one txtar archive under testdata/compat (layout:
// docs/reference/fixture-format.md). The oracle, a separate tool, records what
// GitLab did into the archive's expected/ file; this package reads the case,
// asks an [Engine] for its own view of the same input, compares the two field
// by field and reports the result per case. It never runs GitLab and needs no
// network.
//
// It is test-support code: it may read files, and nothing in the product
// imports it. The entry point is [RunAll]; the replay test that calls it, and
// the one line that says which engine runs, are in replay_test.go.
package compat
