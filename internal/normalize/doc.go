// Package normalize is stage 7, GitLab's Config::Normalizer: it expands every
// job with `parallel: N` or `parallel: {matrix: …}` into its generated jobs, in
// place, and rewrites the `needs:job` and `dependencies` entries that name an
// expanded job, after interpolating `$[[ matrix.NAME ]]` in each job's needs.
//
// [Run] takes Config#jobs, the entry stage's value of a valid configuration
// (the value of the jobs entry of internal/entry's Result), and returns the normalised jobs map. With
// no parallel job it is the input itself. A generated job is a new node built
// by deep-merging its attributes (name, instance, job_variables, parallel
// total) into the original job: the map and every value the expansion adds or
// replaces carry a prov.OpMatrixExpand derivation naming the instance, the
// total, the generated name and the matrix combination, over the original job
// and its matrix row; values it inherits unchanged are shared by pointer and
// keep their derivations. A rewritten need, dependency or interpolated string
// carries a prov.OpNormalize derivation over the value it replaced.
//
// GitLab shares one needs:job list between jobs whose lists are equal;
// [Result.Shared] records that sharing so stage 8 can check a list once, as
// YamlProcessor does. The normaliser's errors are returned as data
// ([Result.Errors]); GitLab raises them as one error ([Result.Message]) before
// its logical checks.
//
// It is layer L2: it imports only internal/tree, internal/prov,
// internal/gitlabversion and the standard library.
package normalize
