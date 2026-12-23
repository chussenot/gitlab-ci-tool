# Spec Delta

## MODIFIED Requirements

### Requirement: The CI Lint errors hold only certain errors
In `check --format gitlab`, `errors` SHALL hold only the GitLab-view errors the tool is certain of. An error that is not certain (reported after something out of scope) SHALL be listed instead in a tool-specific key `uncertain_errors`, after `not_checked`, in the same order, present only when not empty. `valid`, `not_checked` and the exit codes SHALL be unchanged.

#### Scenario: Error caused by a skipped template
- **WHEN** `check --format gitlab` runs on a template whose jobs all come from a `remote:` include the lockfile does not hold
- **THEN** `errors` does not hold `jobs config should contain at least one visible job`, `uncertain_errors` holds it, `not_checked` names the include, and the tool exits 2

#### Scenario: Certain error next to a skipped check
- **WHEN** one job has `when: bogus` and another has `rules: [{changes: {regexp: '(?!x)'}}]`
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
- **WHEN** a job has `rules: [{changes: {regexp: '(?!x)'}}]` and no error is found
- **THEN** the answer has `not_checked` and no `jobs` key, and the tool exits 2

#### Scenario: Recorded cases
- **WHEN** `check --format gitlab` runs on every recorded case it answers completely with exit 0 or 1
- **THEN** `jobs` equals the recording's `stages` and `jobs` reshaped as `Gitlab::Ci::Lint#yaml_processor_result_to_jobs` does
