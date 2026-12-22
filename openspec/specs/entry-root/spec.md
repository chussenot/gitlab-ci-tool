# entry-root Specification

## Purpose

Defines the top of the entry tree as GitLab's `Entry::Root` builds it: which top-level
keys are globals and which are jobs, how jobs are classified, hidden jobs, the stage list,
`workflow` (structure) and `variables` in every context they appear.

## Requirements

### Requirement: Top-level keys are split into globals and jobs before validation
Before the root validates, the keys `include`, `before_script`, `image`, `services`, `after_script`, `variables`, `stages` and `cache` SHALL be globals whatever their value. `default` and `workflow` SHALL be jobs when their value classifies as a job, and globals otherwise. Every other top-level key SHALL be a job, in configuration order. The root SHALL compose `default` first and `jobs` last.

#### Scenario: Reserved key with job content
- **WHEN** the configuration has `image: {script: x}` and one job `a`
- **THEN** `image name should be a string`, `image name can't be blank` and `image config contains unknown keys: script` are reported three times: for the root, for `default:` which holds the top-level image, and for `a`

#### Scenario: default with a script
- **WHEN** the configuration has `default: {script: x}`
- **THEN** a job named `default` is composed, and there is no `default:` section

#### Scenario: Misspelt global keyword
- **WHEN** the configuration has `stagess: [build]` and a valid job
- **THEN** the message is `jobs stagess config should implement the script:, run:, or trigger: keyword`

### Requirement: Jobs are classified as hidden, Job or Bridge, in that order
A job whose name starts with `.` SHALL be hidden whatever its value. Otherwise a mapping with the key `script` or `run` SHALL be a `Job`, and a mapping with the key `trigger` or `needs` SHALL be a `Bridge`; the presence of the key decides, even with a null value. Any other value SHALL be unclassifiable: `jobs <name> config should implement the script:, run:, or trigger: keyword`.

#### Scenario: Script and trigger together
- **WHEN** job `a` has `script: x` and `trigger: p`
- **THEN** `a` is a `Job`, and the messages are `jobs:a config these keys cannot be used together: script, trigger` then `jobs:a config contains unknown keys: trigger`

#### Scenario: needs only
- **WHEN** job `b` has only `needs: [a]`
- **THEN** `b` is a `Bridge`, and `jobs:b config should contain either a trigger or a needs:pipeline` is reported

### Requirement: jobs needs a visible job and named entries
When no job is a `Job` or a `Bridge`, `jobs config should contain at least one visible job` SHALL be added. A job name SHALL be a symbol, so a YAML key of another type is reported. A null job value SHALL be composed as an empty mapping.

#### Scenario: Only hidden jobs
- **WHEN** the only top-level key is `.tpl: {script: x}`
- **THEN** the message is `jobs config should contain at least one visible job`

#### Scenario: Integer job name
- **WHEN** a job's YAML key is the integer `1`
- **THEN** the message is `jobs:1 name should be a symbol`

### Requirement: Hidden jobs must not be blank and are not composed
A hidden job SHALL only be checked for presence (`jobs:<name> config can't be blank` for an empty mapping, null or `false`), SHALL NOT be composed further, and SHALL NOT appear in the composed jobs.

#### Scenario: Empty hidden job
- **WHEN** the configuration has `.tpl: {}` and a valid job
- **THEN** the message is `jobs:.tpl config can't be blank`

#### Scenario: String hidden job
- **WHEN** the configuration has `.tpl: anything`
- **THEN** no error is reported for `.tpl`

### Requirement: stages is a nested array of strings, flattened, with GitLab's default
`stages` SHALL accept strings nested up to 10 levels, else `stages config should be an array of strings or a nested array of strings up to 10 levels deep`; its value SHALL be the flattened list, duplicates kept. Absent, it SHALL be `.pre`, `build`, `test`, `deploy`, `.post`, recorded as `inject`.

#### Scenario: Integer stage
- **WHEN** the configuration has `stages: [1]`
- **THEN** the message is `stages config should be an array of strings or a nested array of strings up to 10 levels deep`

#### Scenario: Nested stages
- **WHEN** the configuration has `stages: [build, [test, lint]]`
- **THEN** the composed stages are `.pre`, `build`, `test`, `lint`, `.post`

#### Scenario: Default stages
- **WHEN** the configuration has no `stages:`
- **THEN** the composed stages are `.pre`, `build`, `test`, `deploy`, `.post`, each with an `inject` derivation

### Requirement: stage is a string with the default test
A job's `stage` SHALL be a string (`jobs:<job>:stage config should be a string`); absent or null, it SHALL be `test` with an `inject` derivation. Whether the stage exists SHALL NOT be checked here (stage 8).

#### Scenario: Unknown stage name
- **WHEN** a job has `stage: nope` and `stages:` has no `nope`
- **THEN** the entry stage reports no error for it

### Requirement: workflow is checked for structure
`workflow` SHALL be a mapping with the keys `rules`, `name` and `auto_cancel`; `name` a string of at most 255 characters; `auto_cancel` a mapping with `on_new_commit` among `conservative`, `interruptible`, `none` and `on_job_failure` among `none`, `all`.

#### Scenario: Workflow name type
- **WHEN** the configuration has `workflow: {name: 1}`
- **THEN** the message is `workflow name should be a string`

### Requirement: workflow rules are job rules with fewer choices
`workflow:rules` SHALL be checked as job rules are, with `when` limited to `always` and `never` and the keys `if`, `changes`, `exists`, `when`, `start_in`, `allow_failure`, `variables`, `needs` and `auto_cancel`. The presence of a `rules` key SHALL drop the jobs' implicit `only` and their rules warning.

#### Scenario: Workflow rule when
- **WHEN** a workflow rule has `when: manual`
- **THEN** the message is `workflow:rules:rule when unknown value: manual`

### Requirement: variables accept scalars
`variables` SHALL be a mapping whose keys are alphanumeric (string, symbol or integer). A scalar value (string, symbol, integer, float, boolean) SHALL be stringified as Ruby's `to_s` does. A null value SHALL be read as an empty mapping. Any other value that is not a mapping SHALL give `variable definition must be either a string or a hash`, with no location.

#### Scenario: Float value
- **WHEN** the top-level variables hold `V: 1.10`
- **THEN** the composed value of `V` is `"1.1"`, with a `normalize` derivation

#### Scenario: Null value
- **WHEN** a job has `variables: {A: null}`
- **THEN** the composed value of `A` is the empty string

#### Scenario: Array value
- **WHEN** the top-level variables hold `A: [1]`
- **THEN** the message is `variable definition must be either a string or a hash`

### Requirement: Variable data keys depend on the context
A mapping value SHALL be allowed the data keys `value`, `description`, `expand` and `options` at the top level and `value` and `expand` in a job, and SHALL be rejected with `config must be a string` in `rules:variables` and `services:variables`. With `options`, the value SHALL be one of them.

#### Scenario: Extra data key in a job
- **WHEN** job `a` has `variables: {A: {value: x, description: d}}`
- **THEN** the message is `jobs:a:variables:a config uses invalid data keys: description`

#### Scenario: Option not in options
- **WHEN** the top-level variables hold `A: {value: x, options: [y]}`
- **THEN** the message is `variables:a config value must be present in options`
