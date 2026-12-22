# builds-parity Specification

## Purpose

Defines observation point O3: the tool builds GitLab's `Result#stages` and `Result#builds`
(`lib/gitlab/ci/yaml_processor/result.rb`) from the normalised jobs, and the compat runner
compares them, so a case is no longer passed "at O2" for want of them.

## Requirements

### Requirement: The engine builds Result#builds from the normalised jobs
When GitLab's `valid` is true, the engine SHALL produce `stages` (`Config#stages`) and `jobs`, one object per normalised job in order, as `Result#build_attributes` builds it: the same keys in the same order (design D6 lists them), without null members, `name` as a string, `allow_failure` from the job's `ignore`, `when` defaulting to `on_success` and `environment` as the environment's name. When `valid` is false, both SHALL be null.

#### Scenario: Recorded plain job
- **WHEN** job `build1` has `stage: build` and `script: test`, with `stages` defaulted
- **THEN** its build is `{stage_idx: 1, stage: build, name: build1, allow_failure: false, when: on_success, job_variables: [], root_variables_inheritance: true, only: {refs: [branches, tags]}, scheduling_type: :stage, options: {script: [test]}}`

#### Scenario: Logical error
- **WHEN** a job's stage does not exist
- **THEN** `stages` and `jobs` are null

### Requirement: A build's options follow Result#build_options
A build's `options` SHALL hold the keys of `Result#build_options` in its order, without null members (design D6), `bridge_needs` being the first bridge need; `execution_config` SHALL be `{run_steps}` when the job has `run`. Attributes the EE pin adds SHALL be taken from EE recordings only.

#### Scenario: Expanded job options
- **WHEN** job `t` has `script: [x]` and `parallel: 2`
- **THEN** the options of `t 2/2` are `{script: [x], parallel: {number: 2, total: 2}, instance: 2}`

### Requirement: Every build value has a derivation
Each value of `jobs` SHALL be a value of the normalised job or a new value whose derivation reaches it (`normalize` for a renamed or reshaped value such as `tag_list`, `stage_idx` or `job_variables`; `inject` for a default such as `when: on_success`), so `trace` and `explain` can answer for a build attribute.

#### Scenario: Injected when
- **WHEN** `explain` is asked about the build `when` of a job with no `when`
- **THEN** it shows an `inject` derivation naming `result.rb`

### Requirement: The runner compares O3
The compat runner SHALL compare `stages` exactly and `jobs` exactly, job by job, order and key order included, whenever the tool claims them; a case whose every recorded field matches SHALL pass, and no case SHALL pass "at O2" for want of `stages` and `jobs`. At the slice exit the results file SHALL hold no `not_compared` field on any passing case.

#### Scenario: Valid matrix case
- **WHEN** the recording of a valid case holds expanded jobs and the tool's `jobs` match them
- **THEN** the case's status is `pass` and it has no `not_compared`

#### Scenario: Different job order
- **WHEN** the tool lists the same builds in another order
- **THEN** the case fails, naming the first differing index
