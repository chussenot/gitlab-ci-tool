# semantic-diff Specification

## Purpose

Defines `diff`: the semantic difference between two composed configurations, job by job, with
the provenance of each changed value, for reviewing changes to shared templates
([architecture.md §7](../../../docs/explanation/architecture.md)). CLI goldens are in
`internal/cli/testdata`.

## Requirements

### Requirement: diff compares two composed configurations
`diff A B` SHALL compose the entry files `A` and `B` as `check` does, against the same root, context, mode, lockfile and flags, and compare them at stage `composed`. Jobs SHALL be compared by name; the top-level keys that are not jobs SHALL be compared as one global section. A job SHALL be reported as added, removed or changed; a changed job SHALL list each changed key path with its value on each side. Hidden jobs SHALL be compared like jobs.

#### Scenario: Added, removed and changed jobs
- **WHEN** `B` adds job `lint`, removes job `old` and changes `build.image` from `alpine` to `golang`
- **THEN** `diff` reports `lint` added, `old` removed and `build.image` changed from `alpine` to `golang` (goldens `diff-jobs`, `diff-jobs-json`)

#### Scenario: Same configuration
- **WHEN** `A` and `B` compose to equal trees while their files differ (a key moved to an included file)
- **THEN** `diff` reports no difference

### Requirement: Each change names where both values come from
For every changed, added or removed value, `diff` SHALL print the origin of the value on each side as `explain` names it (document, line, and the route through includes, `extends`, `!reference`, `default:` or interpolation), so a change made in a shared template is attributed to that template.

#### Scenario: Change in an included template
- **WHEN** `B` differs from `A` only in `templates/base.yml`, which changes `default.image`
- **THEN** every job inheriting that image is reported changed, each naming `templates/base.yml` and its line on both sides (golden `diff-provenance`)

### Requirement: diff --rev compares two git revisions without the working tree
`diff --rev A..B [FILE]` SHALL read the entry file, its local includes and the lockfile and store of each side from the git repository at the root at revisions `A` and `B`, through the `gitrepo` source, and SHALL NOT read the working tree. An unknown revision SHALL be a usage error (exit 3).

#### Scenario: Uncommitted change ignored
- **WHEN** the working tree has an uncommitted change and `diff --rev HEAD~1..HEAD` runs
- **THEN** the change does not appear in the output (golden `diff-rev-ignores-worktree`)

### Requirement: diff output is deterministic in text and JSON
`--format text` (default) and `--format json` SHALL list the global section, then jobs in the order of `B`'s composed configuration followed by removed jobs in the order of `A`'s, and changed paths in the jobs' key order. JSON SHALL carry `"schema": "gitlab-ci-tool/v1"` and `"changed": true|false`.

#### Scenario: Two runs
- **WHEN** `diff --format json` runs twice on the same inputs
- **THEN** the outputs are byte-identical

### Requirement: diff exits by the worse of its two sides
`diff` SHALL exit 1 when either side holds a certain GitLab-view error, else 2 when either side is incomplete, else 0, whether or not the sides differ; 3 on a usage or internal error. A side stopped by a fatal error SHALL be reported with its error and not compared.

#### Scenario: Invalid side
- **WHEN** `B` has a YAML syntax error
- **THEN** `diff` prints `B`'s error, compares nothing and exits 1 (golden `diff-invalid-side`)
