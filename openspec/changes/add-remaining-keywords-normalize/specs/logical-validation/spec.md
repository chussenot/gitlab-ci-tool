# Spec Delta

## Purpose

Adds to the logical validation (stage 8) of `add-entry-validation` the checks
`YamlProcessor#run_logical_validations!` (`lib/gitlab/ci/yaml_processor.rb`) runs for the
keywords of this slice, and runs every check on the normalised jobs. The checks of slice 2 keep
their messages and order; the requirement "Stage-8 checks of later slices are not run" of that
change is replaced by the requirements below.

## ADDED Requirements

### Requirement: Logical validation reads the normalised jobs
Stage 8 SHALL run on the jobs stage 7 returns, in their order, with the generated names, and SHALL NOT run when stage 7 reported an error. The slice-2 `TOOL` diagnostics standing for the needs and dependencies of `parallel` jobs SHALL go.

#### Scenario: Need on an expanded job of a later stage
- **WHEN** job `lint` (stage `test`) needs `test` and `test` has `parallel: 2` and stage `deploy`
- **THEN** the message is `lint job: need test 1/2 is not defined in current or prior stages`

#### Scenario: Dependency on an expanded job
- **WHEN** job `a` has `parallel: 2` and job `b` has `dependencies: [a, ghost]`
- **THEN** the message is `b job: undefined dependency: ghost`, reported as certain, and `check` exits 1

#### Scenario: Cycle through generated names
- **WHEN** job `a` has `parallel: 2` and `needs: [b]`, and job `b` needs `a`
- **THEN** the DAG check reports the cycle with the generated names, as GitLab does

### Requirement: The checks run in GitLab's order per job
For each job, stage 8 SHALL run, in order: the stage check, the dependencies check, the needs check, the `trigger:include` check, the environment check and the `pages:publish` check, with the EE `identity` check where the EE recordings place it; after every job, the DAG check.

#### Scenario: Needs before trigger:include
- **WHEN** bridge `child` has `needs: [ghost]` and `trigger: {include: [{artifact: c.yml, job: ghost2}]}`
- **THEN** the message is `child job: undefined need: ghost`

### Requirement: A need's name is at most 255 characters once expanded
A `need` that names an existing job SHALL give ``<job> job: need `<name>` name is too long (maximum is 255 characters)`` when the name is longer than 255 characters, checked after the existence of the job and before its stage order. `dependencies` names SHALL NOT be checked for length.

#### Scenario: Long generated name
- **WHEN** job `test1` needs a job whose 255-character name has `parallel: 1`, so the need becomes `<name> 1/1`
- **THEN** the message is the recorded ``test1 job: need `<name> 1/1` name is too long (maximum is 255 characters)``

### Requirement: A shared needs list is checked once per stage
Once any job is expanded, jobs whose `needs:job` lists are equal share one list (the jobs of one expansion always do). The needs check SHALL check a shared list once per stage, as GitLab does, so the extended view SHALL report an error of a shared list for the first job of that stage only.

#### Scenario: Shared undefined need
- **WHEN** job `t` has `parallel: 3` and `needs: [ghost]`
- **THEN** the GitLab view holds `t 1/3 job: undefined need: ghost`, and the extended view does not repeat it for `t 2/3` and `t 3/3`

### Requirement: Child-pipeline artifact jobs exist in the same or an earlier stage
For a job whose `trigger:include` is an array or a hash, each included hash with a `job` key SHALL be checked as a dependency: `<job> job: undefined dependency: <name>` when the job does not exist, `<job> job: dependency <name> is not defined in current or prior stages` when it comes later.

#### Scenario: Artifact job in a later stage
- **WHEN** bridge `child` (stage `build`) has `trigger: {include: [{artifact: c.yml, job: gen}]}` and `gen` has stage `test`
- **THEN** the message is `child job: dependency gen is not defined in current or prior stages`

### Requirement: publish is given once
A job whose `pages` is a hash with `publish` and that also has `publish` SHALL give `<job> job: use either <job>:publish or <job>:pages:publish`.

#### Scenario: Both publish keys
- **WHEN** job `pages` has `publish: public` and `pages: {publish: dist}`
- **THEN** the message is `pages job: use either pages:publish or pages:pages:publish`

### Requirement: The identity check is taken from EE recordings
The stage-8 check of `identity` SHALL reproduce the EE recordings of the pin, message and order included, and SHALL stay a `TOOL` diagnostic while the oracle cannot record it (bead `gct-t3a.1`: the oracle raises `NameError` on `identity: google_cloud`). Its messages SHALL NOT be taken from GitLab's `ee/` sources.

#### Scenario: Oracle cannot record identity
- **WHEN** a job has `identity: google_cloud` and no recording of it exists
- **THEN** a `TOOL` diagnostic stands for the check, and `check` exits 2
