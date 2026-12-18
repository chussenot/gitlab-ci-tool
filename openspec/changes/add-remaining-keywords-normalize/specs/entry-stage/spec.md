# Spec Delta

## Purpose

Adds to `entry-stage` (change `add-entry-validation`) what was found at the slice-2 exit
review: what `check --format gitlab` puts in `errors` when the analysis is incomplete (bead
`gct-auo.16`), the `jobs` key of that format (bead `gct-t3a.3`), and how `explain` and `trace` show the in-place rewrites of a job's own values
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

### Requirement: The CI Lint format prints the jobs key
`check --format gitlab` SHALL print, after `includes`, the `jobs` key of the CI Lint API as it answers with `include_jobs=true` on a static check: one object per build of `Result#builds` on exit 0, grouped by stage in the order of `stages`; `[]` on exit 1; no key on exit 2.

#### Scenario: Valid configuration
- **WHEN** `check --format gitlab` runs on `stages: [b, a]` with a job `first` in stage `a` and a job `second` in stage `b`
- **THEN** `jobs` lists `second` before `first`, and `first` has `"before_script":[]`, `"when":"on_success"`, `"allow_failure":false` and `"needs":null`

#### Scenario: Invalid configuration
- **WHEN** one job has `when: bogus`
- **THEN** `jobs` is `[]` and the tool exits 1

#### Scenario: Incomplete analysis
- **WHEN** a job has a `rules:if` and no error is found
- **THEN** the answer has `not_checked` and no `jobs` key, and the tool exits 2

#### Scenario: Recorded cases
- **WHEN** `check --format gitlab` runs on every recorded case it answers completely with exit 0 or 1
- **THEN** `jobs` equals the recording's `stages` and `jobs` reshaped as `Gitlab::Ci::Lint#yaml_processor_result_to_jobs` does

### Requirement: explain and trace show the rewrites of a job's own values
When `merged` or the composed value holds a rewrite GitLab's entries make in place (`retry:when` and `retry:exit_codes` wrapped, `allow_failure:exit_codes` wrapped, `artifacts:reports` values wrapped, `image: x` as `{name: x}`), `explain` and `trace` SHALL show the rewritten value and its `normalize` derivation for a job's own value exactly as they do for an inherited one, and SHALL agree with `dump`.

#### Scenario: Own retry
- **WHEN** job `a` has `retry: {max: 1, when: always}` and `explain a.retry.when` runs
- **THEN** it shows `[always]` with a `normalize` derivation over the written `always`, as `dump` prints it

### Requirement: A lint job holds twelve keys in the API's order
Each object of `jobs` SHALL hold, in this order, `name`, `stage`, `before_script`, `script`, `after_script`, `tag_list`, `only`, `except`, `environment`, `when`, `allow_failure` and `needs`. The three scripts and `tag_list` SHALL be `[]` when the job has none, and the other keys `null`.

#### Scenario: Job with a script only
- **WHEN** `check --format gitlab` runs on `build: {script: echo}`
- **THEN** the job's `before_script`, `after_script` and `tag_list` are `[]`, and `except`, `environment` and `needs` are `null`
