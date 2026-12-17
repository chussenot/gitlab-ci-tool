// Package diag is the diagnostics model: what a finding is, the registry of
// diagnostic codes, and the List that records a run's findings with the
// marking rules every stage shares (docs/explanation/architecture.md §6,
// docs/explanation/decisions/0006-dual-diagnostics-model.md).
//
// It is in layer L0: it imports prov and the standard library only, and
// refers to values by path, position and derivation, never by tree node.
//
// # Two views
//
// Each Diagnostic carries the tool's own Message and, when GitLab reports the
// condition, GitLab's exact message (GitLab). Reported marks the GitLab view:
// what GitLab would print, given that it stops at the first error of most
// stages. Everything else is the extended view. Certain is false for findings
// that follow a point the tool could not analyse.
//
// # Codes
//
// A Code is a stage mnemonic plus three digits ("EXT004"). Codes are
// registered once (Lookup, Codes), each with a default severity, a stage, a
// title, a description and GitLab's message template, and are never reused.
// docs/reference/diagnostics.md is generated from the registry by
// tools/diaggen (`mise run diag-docs`).
//
// # Use
//
//	var l diag.List
//	l.Add(diag.New(diag.EXTCircular, path, &span).
//		WithGitLabf("%s: circular dependency detected in `extends`", job).
//		WithMessagef("%s extends itself through %s", job, chain))
//	l.Add(diag.Unsupported("include.project", prov.StageIncluded, path, &span))
//	os.Exit(l.ExitCode(true))
package diag
