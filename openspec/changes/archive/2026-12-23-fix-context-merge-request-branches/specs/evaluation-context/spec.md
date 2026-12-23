## MODIFIED Requirements

### Requirement: diffs gives the changes against other refs
`diffs` (object, optional) SHALL map a ref, as `compare_to` writes it after expansion (`develop` and `refs/heads/develop` are two keys), to the files changed since the merge base with it, or `null` when it does not resolve. A ref not listed SHALL be not known. `null` SHALL be a usage error for `HEAD`, a given `project.default_branch`, the pipeline's branch or tag, and `refs/merge-requests/<iid>/head`.

#### Scenario: Unresolved ref
- **WHEN** `diffs` is `{"nope": null}` and a job rule has `changes: {paths: [a], compare_to: nope}`
- **THEN** the rule fails with `rules:changes:compare_to is not a valid ref` (fixture `simulate/parse-failure-alone`)

#### Scenario: One branch, two names
- **WHEN** `diffs` lists `develop` only and a job has `compare_to: refs/heads/develop`
- **THEN** the job is undecided, and is decided once `diffs` lists `refs/heads/develop` too (fixture `rules/compare-to-match`)

#### Scenario: A default branch that does not resolve
- **WHEN** `project.default_branch` is `trunk` and `diffs` is `{"trunk": null}`
- **THEN** the tool names `diffs.trunk` and exits 3, and the recorder refuses the case too (row `a default branch that does not resolve` of `internal/evalctx/testdata/contexts.json`)

#### Scenario: The pipeline's branch
- **WHEN** `pipeline.branch` is `feature` and `diffs` is `{"feature": null}`
- **THEN** the tool names `diffs.feature` and exits 3, and the recorder refuses the case too

#### Scenario: No default branch given
- **WHEN** the context has no `project.default_branch`, the branch is `feature` and `diffs` is `{"main": null}`
- **THEN** the context is read, though the recorder, which assumes `main`, cannot record it

#### Scenario: A merge request's branch that is gone
- **WHEN** `diffs` is `null` for a merge request's source or target branch, not the default one
- **THEN** the context is read and the ref does not resolve, though the recorder cannot record it
