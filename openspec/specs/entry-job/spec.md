# entry-job Specification

## Purpose

Defines `Job` and `Bridge` as GitLab's `Processable`, `Job` and `Bridge` entries do, and
the core job-level keywords: the script family, `when`, `allow_failure`, `tags`,
`timeout`, `retry`, `interruptible`, `needs` (structure), `rules` (structure) and
`only`/`except`. The other job keywords have their own capabilities.

## Requirements

### Requirement: Processable checks shared by jobs and bridges
A job or bridge SHALL be present, SHALL have a symbol name of at most 255 characters, SHALL NOT combine `script` or `run` with `trigger`, and with a non-null `rules` SHALL NOT use `only`, `except` or `start_in` (`config key may not be used with `rules`: <keys>`). `extends` SHALL be a string or an array of strings, `resource_group` a string, and `description` a string of at most 128 characters (reported as `job description`).

#### Scenario: rules with only
- **WHEN** job `a` has `rules: [{when: always}]` and `only: [main]`
- **THEN** the message is ``jobs:a config key may not be used with `rules`: only``

#### Scenario: Raw attributes
- **WHEN** job `a` has `resource_group: 1` and `description: 1`
- **THEN** the messages are `jobs:a resource group should be a string` then `jobs:a job description should be a string`

### Requirement: Job allows its keys and checks its own attributes
A `Job` SHALL allow the keys of `Job::ALLOWED_KEYS`, the EE keys and the processable keys; SHALL NOT combine `run` with `script`, `before_script` or `after_script`; SHALL require a non-blank `script` unless `run` is present; SHALL accept `when` among `on_success`, `on_failure`, `always`, `manual`, `delayed`; SHALL accept `allow_failure` as a boolean or a mapping; and SHALL accept `start_in` only with `when: delayed`, as a duration of at most one week.

#### Scenario: Empty script
- **WHEN** job `a` has `script: []`
- **THEN** the message is `jobs:a script can't be blank`

#### Scenario: Unknown when
- **WHEN** job `a` has `when: bogus`
- **THEN** the message is `jobs:a when should be one of: on_success, on_failure, always, manual, delayed`

#### Scenario: start_in without delayed
- **WHEN** job `a` has `start_in: 1h` and no `when`
- **THEN** the message is `jobs:a start in must be blank`

#### Scenario: start_in over a week
- **WHEN** job `a` has `when: delayed` and `start_in: 2 weeks`
- **THEN** the message is `jobs:a start in should not exceed the limit`

### Requirement: Bridge is checked for structure
A `Bridge` SHALL allow only `trigger`, `parallel` and the processable keys, and SHALL accept `when` among `on_success`, `on_failure`, `always`, `manual` and `allow_failure` only as a boolean. The content of `trigger` SHALL be checked as the `entry-trigger` capability says.

#### Scenario: Bridge with job-only values
- **WHEN** bridge `b` has `trigger: p`, `when: delayed` and `allow_failure: {exit_codes: 1}`
- **THEN** the messages are `jobs:b when should be one of: on_success, on_failure, always, manual`, `jobs:b allow failure should be a boolean value`, then `jobs:b config should contain either a trigger or a needs:pipeline`

#### Scenario: Unknown key in trigger
- **WHEN** bridge `a` has `trigger: {project: g/p, foo: 1}`
- **THEN** the message is `jobs:a:trigger config contains unknown keys: foo`

### Requirement: Bridge has a trigger or one bridge need
After composition, a `Bridge` SHALL report `config should contain either a trigger or a needs:pipeline` unless it has a `trigger` or a bridge need, and `config should contain at most one bridge need` for more than one.

#### Scenario: Two bridge needs
- **WHEN** bridge `b` has `needs: [{pipeline: g/p}, {pipeline: g/q}]`
- **THEN** the GitLab view holds `jobs:b config should contain at most one bridge need`

### Requirement: The script family is a string or nested string arrays, flattened
`script`, `before_script` and `after_script` SHALL accept a string or arrays of strings nested up to 10 levels (`config should be a string or a nested array of strings up to 10 levels deep`); the value SHALL be the flattened array, an empty array kept, with a `normalize` derivation when it differs from the source.

#### Scenario: Non-string item
- **WHEN** job `a` has `script: [1]`
- **THEN** the message is `jobs:a:script config should be a string or a nested array of strings up to 10 levels deep`

#### Scenario: Nested lines
- **WHEN** job `a` has `script: [a, [b, [c]]]`
- **THEN** its composed script is `[a, b, c]`

### Requirement: allow_failure accepts exit codes
`allow_failure` as a mapping SHALL allow only `exit_codes`, an integer or an array of integers (`exit codes should be an array of integers or an integer`). The job value SHALL hold `ignore` (the boolean, a mapping counting as false, or `when: manual` when absent) and `allow_failure_criteria` (the mapping, exit codes wrapped in an array).

#### Scenario: Non-integer exit code
- **WHEN** job `a` has `allow_failure: {exit_codes: x}`
- **THEN** the message is `jobs:a:allow_failure exit codes should be an array of integers or an integer`

#### Scenario: Manual job
- **WHEN** job `a` has `when: manual` and no `allow_failure`
- **THEN** its composed `ignore` is true

### Requirement: tags are strings, at most 49 after GitLab's tag parsing
`tags` SHALL be an array of strings, and SHALL report `config must be less than the limit of 50 tags` when GitLab's tag parser (comma-separated, quote-aware, stripped, blanks dropped, de-duplicated) yields 50 or more. The value SHALL be the raw array.

#### Scenario: Fifty tags
- **WHEN** job `a` has 50 distinct tags
- **THEN** the message is `jobs:a:tags config must be less than the limit of 50 tags`

### Requirement: timeout is a duration under the build limit
`timeout` SHALL be a duration string not exceeding `1 mo 10 hrs 29 mins 6 secs` (durations spec). The job value's `timeout` SHALL be the job's own raw timeout parsed to seconds; an inherited `default:timeout` SHALL be used only with the feature flag `ci_default_timeout_inheritance`.

#### Scenario: Declaration order
- **WHEN** job `a` writes `timeout: 1` before `stage: 1`
- **THEN** the messages are `jobs:a:stage config should be a string`, `jobs:a:timeout config should be a duration`, `jobs:a:timeout config should not exceed the limit`

### Requirement: retry is an integer from 0 to 2 or a mapping, located at retry
`retry` SHALL accept an integer from 0 to 2, or a mapping with `max` (same range), `when` (a string or array of strings among the pinned failure reasons and `always`) and `exit_codes` (integer or array of integers); any other shape SHALL give `retry config has to be either an integer or a hash`. Its messages SHALL be located at `retry`, with no job path.

#### Scenario: Too many retries
- **WHEN** job `a` has `retry: 3`
- **THEN** the message is `retry config must be less than or equal to 2`

#### Scenario: Unknown reason
- **WHEN** job `a` has `retry: {when: bogus}`
- **THEN** the message is `retry when is not included in the list`

### Requirement: retry warns on deprecated reasons and wraps its lists
A `retry:when` value among the deprecated failure-reason aliases SHALL add the warning ``retry uses deprecated `when` value(s): <values>. These match the more specific failure reasons that replaced them; migrate to those reasons. See https://docs.gitlab.com/ci/yaml/#retrywhen``. The value SHALL be `{max: n}`, or the mapping with `when` and `exit_codes` wrapped in arrays and a null `exit_codes` removed.

#### Scenario: Deprecated reason
- **WHEN** job `a` has `retry: {when: stuck_or_timeout_failure}`
- **THEN** the configuration is valid and the deprecation warning names `stuck_or_timeout_failure`

### Requirement: interruptible is a boolean
`interruptible` SHALL be `true` or `false` (`config should be a boolean value`), for jobs and bridges.

#### Scenario: Quoted boolean
- **WHEN** job `a` has `interruptible: "true"`
- **THEN** the message is `jobs:a:interruptible config should be a boolean value`

### Requirement: needs is checked for structure
`needs` SHALL be an array or a non-empty mapping. Each need SHALL be classified by GitLab's strategies in order (job name string; job mapping; cross-pipeline mapping; EE bridge need; EE cross-project need; otherwise `has an unsupported type`), with their keys and types checked. A need's `parallel` SHALL be checked as the `entry-parallel` capability says. Whether needed jobs exist SHALL NOT be checked here (stage 8).

#### Scenario: Empty mapping
- **WHEN** job `a` has `needs: {}`
- **THEN** the message is `jobs:a:needs config can not be an empty hash`

#### Scenario: Unknown key in a need
- **WHEN** job `a` has `needs: [{job: b, foo: 1}]`
- **THEN** the message is `jobs:a:needs:need config contains unknown keys: foo`

### Requirement: needs types are checked after composition and grouped
After composition, needs of a type the job does not allow (`job` and `cross_dependency` for a job, `job` and `bridge` for a bridge, `job` in a rule) SHALL give `config uses invalid types: <types>`. The value SHALL group needs by type, a job need as `{name, artifacts: true, optional: false}` by default, and the job's `scheduling_type` SHALL be `dag` when `needs` is defined.

#### Scenario: Bridge need in a job
- **WHEN** job `a` has `needs: [{pipeline: x}]`
- **THEN** the message is `jobs:a:needs config uses invalid types: bridge`

#### Scenario: Job need value
- **WHEN** job `a` has `needs: [b]` and `b` is a job
- **THEN** `a`'s composed needs are `{job: [{name: b, artifacts: true, optional: false}]}` and its scheduling type is `dag`

### Requirement: rules are checked for structure
`rules` SHALL be a non-empty array of mappings (nested arrays up to 10 levels flattened), with the keys `if`, `changes`, `exists`, `when`, `start_in`, `allow_failure`, `variables`, `needs` and `interruptible`; `when` SHALL be among `on_success`, `on_failure`, `always`, `never`, `manual`, `delayed`, and `start_in` allowed only with `when: delayed` (a duration of at most one week). A job with a `rules` key SHALL lose its implicit `only` and `except`.

#### Scenario: Empty rules
- **WHEN** job `a` has `rules: []`
- **THEN** the message is `jobs:a:rules config can't be blank`

#### Scenario: start_in without delayed
- **WHEN** a rule of job `a` is `{start_in: 1h}`
- **THEN** the message is `jobs:a:rules:rule config contains disallowed keys: start_in`

#### Scenario: Clause shapes
- **WHEN** a rule is written
- **THEN** `allow_failure` and `interruptible` are booleans, `changes` and `exists` take their array and mapping forms, `variables` takes scalar values only and `needs` the `job` type only; anything else is an error of the GitLab view

#### Scenario: Invalid expression
- **WHEN** a rule of job `a` is `{if: '$X =='}`
- **THEN** the message is `jobs:a:rules:rule if invalid expression syntax`

#### Scenario: Regexp clause not checked
- **WHEN** a rule of job `a` has, in `changes` or in `exists`, a `regexp` with a construct outside the subset of the `job-rules` spec
- **THEN** a `TOOL` diagnostic names the `regexp` and the construct, and the result is incomplete

#### Scenario: Rules remove the implicit only
- **WHEN** job `a` has a `rules` key, even `rules: null`
- **THEN** its composed value has no `only`

### Requirement: only and except are checked for structure
`only` and `except` SHALL accept an array of strings or `/regexp/` refs (RE2), or a non-empty mapping with `refs`, `kubernetes` (`active` only), `variables` and `changes`; any other shape SHALL give `<location> has to be either an array of conditions or a hash`, in original case. The syntax of each `variables` expression SHALL be checked. The value SHALL be the default merged deeply with the given policy.

#### Scenario: Unknown kubernetes value
- **WHEN** job `a` has `only: {kubernetes: bogus}`
- **THEN** the message is `jobs:a:only kubernetes unknown value: bogus`

#### Scenario: Changes keep the default refs
- **WHEN** job `a` has `only: {changes: [a]}`
- **THEN** its composed `only` is `{refs: [branches, tags], changes: [a]}`

#### Scenario: Invalid variables expression
- **WHEN** job `a` has `only: {variables: ['$X ==']}`
- **THEN** the message is `jobs:a:only variables invalid expression syntax`

### Requirement: The job value has GitLab's keys in GitLab's order
A job's composed value SHALL have the keys of `Processable#value` followed by those `Job#value` (or `Bridge#value`) adds, in the order the Ruby builds them, with null values removed.

#### Scenario: Minimal job
- **WHEN** the configuration is `build: {script: [echo]}`
- **THEN** the composed job is `{name: :build, stage: test, job_variables: {}, root_variables_inheritance: true, only: {refs: [branches, tags]}, script: [echo], ignore: false, scheduling_type: :stage}`, in that key order
