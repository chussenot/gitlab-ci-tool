# entry-stage Specification

## Purpose

Defines how stage 6 shows to a user: the engine runs it after `merged`, `dump` prints its
result, `check` reports its diagnostics and those of stage 8 and claims validity only when
every stage ran and nothing out of scope was met,
the merged snapshot takes GitLab's in-place rewrites, and its codes are registered.

## Requirements

### Requirement: The engine runs the entry stage after merged
The engine SHALL run stage 6 on the merged tree when stages 1 to 5 report no GitLab-view error, and SHALL NOT run it otherwise. Its errors and warnings SHALL all be in the GitLab view, in GitLab's order, after any stage 1 to 5 diagnostic.

#### Scenario: Include error first
- **WHEN** an include is missing and a job has an unknown key
- **THEN** the GitLab view holds only the include error, and no `KEY` diagnostic is reported

### Requirement: Entry diagnostics have KEY codes and two views
Each distinct entry condition SHALL have a registered `KEY` code; warnings SHALL have severity `warning`. The GitLab view SHALL hold GitLab's exact messages, duplicates included. The extended view SHALL hold one diagnostic per condition, in original case, with indexes, the source span and, for an inherited node, the jobs that hold it as related locations.

#### Scenario: Duplicated default error
- **WHEN** `default: {interruptible: 1}` is inherited by jobs `a` and `b`
- **THEN** the GitLab view holds the message three times and the extended view one `KEY` diagnostic naming `a` and `b`

#### Scenario: Codes page
- **WHEN** a `KEY` code is added
- **THEN** the generated diagnostics reference lists it

### Requirement: dump prints the composed configuration
`dump --stage composed` SHALL print the stage-6 result as YAML or JSON: `stages` (GitLab's `Config#stages`), `variables` (the top-level variables with their data), `workflow` (`rules`, `name`, `auto_cancel`) and `jobs` (GitLab's `Config#jobs`, hidden jobs excluded, in configuration order), each value with its derivation under `--provenance`. A part whose entry is invalid SHALL be null, as GitLab's reader returns.

#### Scenario: Composed job
- **WHEN** `dump --stage composed --format json` runs on `build: {script: [echo]}`
- **THEN** `jobs.build` equals GitLab's composed job, key order included, and `stages` is `.pre`, `build`, `test`, `deploy`, `.post`

#### Scenario: Invalid job
- **WHEN** `dump --stage composed` runs and one job is invalid
- **THEN** `jobs` is null and the tool exits 1

### Requirement: check reports validity only when every check ran
`check` SHALL print the entry and logical diagnostics in both views. It SHALL exit 1 when the GitLab view holds a certain error. It SHALL report the configuration as valid and exit 0 only when stages 1 to 8 ran, no diagnostic is `TOOL`, and the GitLab view holds no error. Otherwise it SHALL say which parts were not checked, SHALL NOT report the configuration as valid, and SHALL exit 2.

#### Scenario: Entry error
- **WHEN** `check` runs on a job with `when: bogus`
- **THEN** it prints `jobs:a when should be one of: on_success, on_failure, always, manual, delayed` in the GitLab view and exits 1

#### Scenario: Valid configuration
- **WHEN** `check` runs on `build: {script: [echo]}`
- **THEN** it reports the configuration as valid and exits 0

#### Scenario: Logical error
- **WHEN** `check` runs on `{stages: [build], a: {script: [echo]}}`
- **THEN** it prints `a job: chosen stage test does not exist; available stages are .pre, build, .post` in the GitLab view and exits 1

#### Scenario: Unimplemented keyword
- **WHEN** `check` runs on a configuration whose only problem is a secret with the provider `gitlab_secrets_manager`
- **THEN** a `TOOL` diagnostic names `gitlab_secrets_manager`, and the tool exits 2

#### Scenario: Expression not checked
- **WHEN** `check` runs on `{a: {script: [echo], rules: [{if: '$X =~ /\C/'}]}}`, a pattern RE2 may treat differently
- **THEN** a `TOOL` diagnostic names the `rules:if` expression, the configuration is not reported as valid, and the tool exits 2

### Requirement: Exit codes of the other commands follow stage 6
`dump --stage composed`, `trace` and `explain` SHALL exit 0 when stages 1 to 6 report no error and no unsupported feature, 1 on a certain GitLab-view error, 2 when the result is incomplete, and 3 on a usage error.

#### Scenario: Clean composed dump
- **WHEN** `dump --stage composed` runs on `build: {script: [echo]}`
- **THEN** it exits 0

### Requirement: merged takes GitLab's in-place rewrites
When stage 6 reports no error, the GitLab-view `merged` SHALL hold the rewrites GitLab's entries make in place when a job's value is read: each `artifacts:reports` value wrapped in an array, `retry:when` and `retry:exit_codes` wrapped and a null `retry:exit_codes` removed, `allow_failure:exit_codes` wrapped, including in a `default:` entry a job inherits, each with a `normalize` derivation.

#### Scenario: Inherited reports
- **WHEN** `default:` has `artifacts: {reports: {junit: d.xml}}` and job `a` has no `artifacts`
- **THEN** `merged` holds `default.artifacts.reports.junit: [d.xml]`

### Requirement: merged is not rewritten when entries are invalid
When stage 6 reports an error, `merged` SHALL be the stage-5 tree.

#### Scenario: Invalid configuration
- **WHEN** job `a` has `retry: {max: 1, when: always}` and `stage: 1`
- **THEN** `merged` holds `retry: {max: 1, when: always}` unchanged

#### Scenario: Valid entries, logical error
- **WHEN** job `a` has `retry: {max: 1, when: always}` and its stage is not in `stages:`
- **THEN** `merged` holds `when: [always]`

#### Scenario: Templates no longer withheld
- **WHEN** the compat runner compares GitLab's templates
- **THEN** the templates using these keys are compared on `merged`, and no template is withheld for them

### Requirement: check --format gitlab prints the CI Lint answer
`check --format gitlab` SHALL print one JSON object with the keys `valid`, `errors`, `warnings`, `merged_yaml` and `includes`, in the shape of GitLab's CI Lint API, taken from the GitLab view. The `jobs` key SHALL follow the requirement "The CI Lint format prints the jobs key". `valid` SHALL be true only when `check` exits 0. The format SHALL imply `--mode lint` unless `--mode` is given. The exit code SHALL be the one `check` gives in any other format.

#### Scenario: Valid configuration
- **WHEN** `check --format gitlab` runs on `build: {script: [echo]}`
- **THEN** it prints `valid: true`, empty `errors` and `warnings`, a `jobs` list holding `build` and no `not_checked`, and exits 0

#### Scenario: Certain error
- **WHEN** `check --format gitlab` runs on a job with `when: bogus`
- **THEN** `valid` is false, `errors` holds `jobs:a when should be one of: on_success, on_failure, always, manual, delayed`, `not_checked` is absent, and the tool exits 1

### Requirement: check --format gitlab lists what was not checked
Whenever the analysis is incomplete, on exit 2 or exit 1, the object of `check --format gitlab` SHALL carry a key `not_checked`, a non-empty list with one string per diagnostic that makes the analysis incomplete, in diagnostic order; `not_checked` SHALL be absent otherwise. When `check` exits 2, `valid` SHALL be false.

#### Scenario: Incomplete analysis
- **WHEN** `check --format gitlab` runs on a configuration whose only problem is a job with `release: x`
- **THEN** `valid` is false, `errors` is empty, `not_checked` has one entry naming `release`, and the tool exits 2

#### Scenario: Certain error next to an unchecked keyword
- **WHEN** `check --format gitlab` runs on a job with `when: bogus` and another job with `release: x`
- **THEN** `valid` is false, `errors` holds the `when` error, `not_checked` has one entry naming `release`, and the tool exits 1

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
