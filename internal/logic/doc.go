// Package logic is stage 8, GitLab's logical validation
// (YamlProcessor#run_logical_validations!): a job's stage exists and is not
// reserved, its dependencies, needs and child-pipeline artifact jobs exist in
// the same or an earlier stage, a need's name is at most 255 characters and
// needs are listed once, an on_stop job stops the same environment, `publish`
// is given once, `identity: google_cloud` is refused, and needs have no cycle. It reads the normalised jobs
// (stage 7, internal/normalize, whose output the engine passes in) of a valid
// entry stage ([entry.Result]); a needs list jobs share is checked once per
// stage, as GitLab memoises it. The normaliser's needs size limit is
// reported as a TOOL diagnostic.
//
// GitLab raises at its first logical error; [Validate] continues past it so
// the extended view holds every error, each check stopping where Ruby's raise
// would leave it. Recorded in a diag.List after the entry result's
// diagnostics, only the first stays in the GitLab view.
//
// It is layer L2: it imports internal/entry and the layers below.
package logic
