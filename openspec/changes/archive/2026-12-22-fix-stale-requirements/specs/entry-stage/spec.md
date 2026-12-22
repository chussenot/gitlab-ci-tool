# Spec Delta

## MODIFIED Requirements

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
- **WHEN** one job has `when: bogus` and another has `rules: [{changes: {regexp: x}}]`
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
- **WHEN** a job has `rules: [{changes: {regexp: x}}]` and no error is found
- **THEN** the answer has `not_checked` and no `jobs` key, and the tool exits 2

#### Scenario: Recorded cases
- **WHEN** `check --format gitlab` runs on every recorded case it answers completely with exit 0 or 1
- **THEN** `jobs` equals the recording's `stages` and `jobs` reshaped as `Gitlab::Ci::Lint#yaml_processor_result_to_jobs` does
