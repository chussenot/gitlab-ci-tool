# Spec Delta

## Purpose

Adds to `entry-stage` (change `add-entry-validation`) two corrections found at the slice-2 exit
review: what `check --format gitlab` puts in `errors` when the analysis is incomplete (bead
`gct-auo.16`), and how `explain` and `trace` show the in-place rewrites of a job's own values
(bead `gct-auo.17`).

## ADDED Requirements

### Requirement: The CI Lint errors hold only certain errors
In `check --format gitlab`, `errors` SHALL hold only the GitLab-view errors the tool is certain of. An error that is not certain (reported after something out of scope) SHALL be listed instead in a tool-specific key `uncertain_errors`, after `not_checked`, in the same order, present only when not empty. `valid`, `not_checked` and the exit codes SHALL be unchanged.

#### Scenario: Error caused by a skipped template
- **WHEN** `check --format gitlab` runs on a template whose jobs all come from an `include: template:` the tool skips
- **THEN** `errors` does not hold `jobs config should contain at least one visible job`, `uncertain_errors` holds it, `not_checked` names the template, and the tool exits 2

#### Scenario: Certain error next to a skipped check
- **WHEN** one job has `when: bogus` and another has a `rules:if`
- **THEN** `errors` holds the `when` error, `uncertain_errors` is absent, and the tool exits 1

### Requirement: explain and trace show the rewrites of a job's own values
When `merged` or the composed value holds a rewrite GitLab's entries make in place (`retry:when` and `retry:exit_codes` wrapped, `allow_failure:exit_codes` wrapped, `artifacts:reports` values wrapped, `image: x` as `{name: x}`), `explain` and `trace` SHALL show the rewritten value and its `normalize` derivation for a job's own value exactly as they do for an inherited one, and SHALL agree with `dump`.

#### Scenario: Own retry
- **WHEN** job `a` has `retry: {max: 1, when: always}` and `explain a.retry.when` runs
- **THEN** it shows `[always]` with a `normalize` derivation over the written `always`, as `dump` prints it
