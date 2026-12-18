// Package logic is stage 8, GitLab's logical validation
// (YamlProcessor#run_logical_validations!) of the core keywords: a job's stage
// exists and is not reserved, its needs exist in the same or an earlier stage
// and are listed once, an on_stop job stops the same environment, and needs
// have no cycle. It reads the composed configuration of a valid entry stage
// ([entry.Result]); the checks of later-slice keywords (dependencies, and the
// normaliser's needs size limit) are reported as TOOL diagnostics.
//
// GitLab raises at its first logical error; [Validate] continues past it so
// the extended view holds every error, each check stopping where Ruby's raise
// would leave it. Recorded in a diag.List after the entry result's
// diagnostics, only the first stays in the GitLab view.
//
// It is layer L2: it imports internal/entry and the layers below.
package logic
