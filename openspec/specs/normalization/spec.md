# normalization Specification

## Purpose

Defines stage 7, normalisation, as `Gitlab::Ci::Config::Normalizer`
(`lib/gitlab/ci/config/normalizer.rb`, `normalizer/*.rb`,
`lib/gitlab/ci/config/interpolation/matrix_interpolator.rb`) does it at the pinned GitLab: which
jobs `parallel` expands, their names, order and variables, how `needs` and `dependencies` are
rewritten, the normaliser's error, the provenance of expanded jobs, and how a user sees the
stage.

## Requirements

### Requirement: Normalisation runs on a valid entry stage and is the identity without parallel
Stage 7 SHALL run on `Config#jobs` when stages 1 to 6 report no GitLab-view error, before stage 8, and stage 8 SHALL read its output. When no job has `parallel` and `ci_check_limits_during_job_normalization` is off, it SHALL return the jobs unchanged. With that flag on, the needs-size limit SHALL stay the `TOOL` diagnostic of slice 2.

#### Scenario: No parallel job
- **WHEN** no job has `parallel`
- **THEN** the normalised jobs are the composed jobs, value for value and derivation for derivation

### Requirement: parallel N expands into numbered jobs in place
A job `J` with `parallel: N` (or `{number: N}`) SHALL be replaced, at its position, by `N` jobs named `J 1/N` … `J N/N`, each holding the job's value deep-merged with `name`, `instance` (1 to `N`) and `parallel: {total: N}`.

#### Scenario: Three instances
- **WHEN** jobs `a`, `t` (with `parallel: 3`) and `b` are written in that order
- **THEN** the normalised jobs are `a`, `t 1/3`, `t 2/3`, `t 3/3`, `b`, and `t 2/3` has `instance: 2` and `parallel: {number: 3, total: 3}`

### Requirement: parallel:matrix expands one job per combination
A job `J` with `parallel: {matrix: rows}` SHALL be replaced, at its position, by one job per combination: rows in order, and within a row the Cartesian product of its value lists with the first variable varying slowest. Each job SHALL be named `J: [<values joined by ", ">]` and SHALL hold `instance` (1-based over all combinations) and `parallel` deep-merged with `{total: <combinations>}`.

#### Scenario: Recorded single-row matrix
- **WHEN** job `parallel` has `parallel: {matrix: [{VAR1: '1', VAR2: '2'}]}`
- **THEN** one job `parallel: [1, 2]` replaces it, with job variables `VAR1: 1`, `VAR2: 2`, `instance: 1` and `parallel: {matrix: [{VAR1: ["1"], VAR2: ["2"]}], total: 1}`

#### Scenario: Product order
- **WHEN** job `b` has `parallel: {matrix: [{P: [aws, gcp], S: [x, y]}, {P: azure}]}`
- **THEN** the jobs are `b: [aws, x]`, `b: [aws, y]`, `b: [gcp, x]`, `b: [gcp, y]`, `b: [azure]`, with instances 1 to 5 and total 5

### Requirement: A matrix job holds its combination's variables
The combination's variables SHALL be deep-merged into the generated job's variables: a matrix variable replaces a job variable of the same name in its place, and the others follow in row order.

#### Scenario: Matrix variable overrides a job variable
- **WHEN** job `b` has `variables: {A: '1', P: none}` and `parallel: {matrix: [{P: aws, Q: x}]}`
- **THEN** the build of `b: [aws, x]` has `job_variables` `A=1`, `P=aws`, `Q=x`, in this order

### Requirement: needs and dependencies follow the expansion
In a configuration where any job is expanded, every job's `needs:job` entry naming an expanded job SHALL be replaced, in place, by one entry per generated job with the same `artifacts` and `optional`; an entry with `parallel:matrix` SHALL be replaced only by the jobs its own matrix generates, named as above whether or not such a job exists. Every `dependencies` name of an expanded job SHALL be replaced by all its generated names. Other entries SHALL be kept.

#### Scenario: Need on a numbered job
- **WHEN** job `lint` needs `test` and `test` has `parallel: 2`
- **THEN** `lint`'s needs are `test 1/2` then `test 2/2`, each with `artifacts: true` and `optional: false`

#### Scenario: Need on one matrix row
- **WHEN** job `d` has `needs: [{job: b, parallel: {matrix: [{P: gcp, S: x}]}}]` and `b` is the job of the previous scenario
- **THEN** `d`'s only need is `b: [gcp, x]`

#### Scenario: Dependency on an expanded job
- **WHEN** job `d` has `dependencies: [t]` and `t` has `parallel: 2`
- **THEN** `d`'s dependencies are `t 1/2`, `t 2/2`

### Requirement: Matrix expressions in needs are interpolated
In a configuration where any job is expanded, each `$[[ matrix.NAME ]]` in the strings of a job's `needs` SHALL be replaced by the value of `NAME` among that job's variables after expansion. A name that is not among them SHALL record the error `<job> job: 'NAME' does not exist in matrix configuration` and leave that job's needs uninterpolated.

#### Scenario: Interpolated need
- **WHEN** job `deploy` has `parallel: {matrix: [{P: [aws]}]}` and `needs: [{job: build, parallel: {matrix: [{P: '$[[ matrix.P ]]'}]}}]`, and `build` expands over `P`
- **THEN** the need of `deploy: [aws]` is `build: [aws]`

### Requirement: The normaliser's errors are one GitLab error
When stage 7 records errors, the GitLab view SHALL hold one error, the distinct messages in order of first occurrence joined by `, `, and stage 8 SHALL NOT run, as GitLab raises before its logical checks. The extended view SHALL report each message as an `NRM` diagnostic at the expression that caused it.

#### Scenario: Two matrix jobs with the same missing name
- **WHEN** both jobs generated from `deploy` need `$[[ matrix.REGION ]]` and no variable `REGION` exists
- **THEN** the GitLab view holds once ``deploy job: 'REGION' does not exist in matrix configuration``

### Requirement: An expanded job records its matrix row
Every value of a generated job SHALL carry a `matrix-expand` derivation over the original job's value, naming the instance, the total, the generated name and, for a matrix, the row and combination. A rewritten need or dependency SHALL carry a `normalize` derivation over the entry it replaced.

#### Scenario: Trace of an expanded job
- **WHEN** `trace --job 'b: [gcp, x]'` runs
- **THEN** it names job `b`, the matrix row at its position and the combination `P=gcp, S=x` that produced the job

### Requirement: dump prints the normalised jobs
`dump --stage normalized` SHALL print the stage-7 result (`stages` and the normalised `jobs`, in order) as YAML or JSON, with derivations under `--provenance`, and SHALL exit as `dump --stage composed` does, 1 also on a normaliser error. It SHALL no longer be a usage error.

#### Scenario: Normalised dump
- **WHEN** `dump --stage normalized --format json` runs on a job with `parallel: 2`
- **THEN** `jobs` holds `t 1/2` and `t 2/2`, and the tool exits 0
