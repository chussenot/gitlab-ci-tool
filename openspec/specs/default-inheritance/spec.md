# default-inheritance Specification

## Purpose

Defines how values reach a job without being written in it: the top-level globals moved
into `default:`, `default:` shared with the jobs, the job's `inherit:` choices, global
variables, and the implicit values GitLab adds, each with a derivation that `trace` shows.

## Requirements

### Requirement: default allows only the inheritable keys
`default` SHALL allow `before_script`, `after_script`, `hooks`, `cache`, `image`, `services`, `interruptible`, `timeout`, `retry`, `tags`, `artifacts` and `id_tokens`; any other key SHALL give `default config contains unknown keys: <keys>`. `hooks` and `id_tokens` SHALL be checked as the `entry-job-options` capability says.

#### Scenario: Variables in default
- **WHEN** the configuration has `default: {variables: {A: "1"}}`
- **THEN** the message is `default config contains unknown keys: variables`

#### Scenario: Unknown hook in default
- **WHEN** the configuration has `default: {hooks: {foo: 1}}`
- **THEN** the GitLab view holds `default:hooks config contains unknown keys: foo` and no `TOOL` diagnostic is reported

### Requirement: Top-level globals move into default, and a conflict stops everything
After `default` is composed, each of `before_script`, `after_script`, `cache`, `image` and `services` written at the top level and not in `default:` SHALL become `default:`'s entry: the same node, keeping its top-level location. When a key is written in both places, the whole result SHALL be the single error ``<key> is defined in top-level and `default:` entry``, with no location, not lowercased, and no warning.

#### Scenario: Conflict
- **WHEN** the configuration has `image: a` and `default: {image: b}`
- **THEN** the only error is ``image is defined in top-level and `default:` entry``

#### Scenario: Top-level image reaches a job
- **WHEN** the configuration has `image: top` and job `a` without `image`
- **THEN** `a`'s composed image is `{name: top}` with a `default` derivation pointing at the top-level `image`

### Requirement: Jobs share default's entries, shallowly and after composition
After a job is composed and validated, for each key it may inherit (`before_script`, `after_script`, `hooks`, `cache`, `image`, `services`, `timeout`, `retry`, `tags`, `artifacts`, `id_tokens` and `interruptible`; only `interruptible` for a bridge) that it does not specify and that `inherit:default` allows, the job SHALL hold `default:`'s entry for that key, whole, never merged. A null value SHALL count as not specified, an empty array as specified. A job invalid at `:new` SHALL inherit nothing.

#### Scenario: Null inherits, empty array blocks
- **WHEN** `default:` has `image: d` and `services: [s]`, and job `a` has `image: null` and `services: []`
- **THEN** `a`'s composed image is `{name: d}` and its services are `[]`

#### Scenario: default:timeout without the flag
- **WHEN** the configuration has `default: {timeout: 1h}` and job `a` without `timeout`
- **THEN** `a`'s composed value has no `timeout`

### Requirement: An inherited entry reports once per holder
The inherited node SHALL NOT be composed or validated again, and its errors and warnings SHALL be reported once by `default:` and once by each job holding it, at `default:`'s location.

#### Scenario: Error repeated per job
- **WHEN** the configuration has `default: {interruptible: 1}` and jobs `a` and `b`
- **THEN** `default:interruptible config should be a boolean value` is reported three times

#### Scenario: Warning repeated per job
- **WHEN** the configuration has `default: {retry: {when: stuck_or_timeout_failure}}` and jobs `a` and `b`
- **THEN** the `retry uses deprecated` warning is reported three times

### Requirement: inherit selects what a job inherits
`inherit` SHALL be a mapping with `default` and `variables`, each true (the default), false, or an array of strings; another shape SHALL give `<location> should be a bool or array of strings`, in original case. The names in `inherit:default` SHALL be among `default:`'s allowed keys (`config contains unknown values: <names>`); those in `inherit:variables` are not checked. The job value SHALL hold `root_variables_inheritance` as given.

#### Scenario: Boolean and list
- **WHEN** `default:` has `image: d` and `tags: [t]`, job `a` has `inherit: {default: false}` and job `b` has `inherit: {default: [image]}`
- **THEN** `a` inherits nothing, and `b` inherits `image` but not `tags`

#### Scenario: Unknown key name
- **WHEN** job `a` has `inherit: {default: [foo]}`
- **THEN** the message is `jobs:a:inherit:default config contains unknown values: foo`

#### Scenario: Wrong shape
- **WHEN** job `a` has `inherit: {default: 1}`
- **THEN** the message is `jobs:a:inherit:default should be a bool or array of strings`

### Requirement: A job receives the global variables inherit:variables allows
The tool SHALL compute the variables a job receives as GitLab's `inherit_yaml_variables` does: the job's own variables first, in job order, then the top-level variables that `inherit:variables` allows and the job does not override, in top-level order. Each received global SHALL carry an `inherit-variables` derivation naming the decision; an overridden global SHALL be recorded as shadowed.

#### Scenario: Listed variable only
- **WHEN** the top level has `A` and `B`, and job `a` has `C` and `inherit: {variables: [B]}`
- **THEN** `a` receives `C` then `B`, `B` with an `inherit-variables` derivation, and its composed `root_variables_inheritance` is `[B]`

### Requirement: Implicit defaults are injected with their rule
Values GitLab adds with no source SHALL carry an `inject` derivation naming the GitLab rule: `stage: test`; `only: {refs: [branches, tags]}`, which SHALL be absent when the job has a `rules` key, `workflow` has a `rules` key or the project setting `ci_skip_branch_pipelines_for_mrs` is on, unless the job writes `only` itself; the default stage list; the cache defaults; `action: start` of a string environment; a job need's `artifacts: true` and `optional: false`; `ignore`; and `scheduling_type`.

#### Scenario: Workflow rules drop the implicit only
- **WHEN** the configuration has `workflow: {rules: [{when: always}]}` and job `a` without `only`
- **THEN** `a`'s composed value has no `only`

### Requirement: trace shows inherited and implicit values
`trace --job NAME` SHALL list, after the keys written in the merged job, the keys the entry stage adds: each inherited key with the position of its `default:` or top-level value and the `inherit:default` decision, each implicit value as a GitLab implicit default with its rule, and each received global variable with its position.

#### Scenario: Three-file example
- **WHEN** `trace --job build` runs on the three-file example
- **THEN** it ends with `stage test` marked as a GitLab implicit default

#### Scenario: Inherited image
- **WHEN** `default:` has `image: d` at `.gitlab-ci.yml:2:10` and job `a` has none
- **THEN** `trace --job a` shows `image` with value `{name: d}`, from `default:` at `.gitlab-ci.yml:2:10`
