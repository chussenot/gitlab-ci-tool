# simulation-parity Specification

## Purpose

Defines observation point O4: what GitLab's own pipeline creation is recorded for, and what
`simulate` is compared on. How GitLab is driven is the amendment of 2026-12-22 to
[ADR-0008](../../../../../docs/explanation/decisions/0008-oracle-strategy.md) (design D12).

## Requirements

### Requirement: An O4 case is a repository, a context and a recorded pipeline
A simulation case SHALL hold `mode: dry_run`, the configuration, the context as a `--context` file `context.json`, and a recorded result written only by the recorder. A context the oracle cannot put GitLab in SHALL NOT be recorded nor imitated: its scenario is covered by a golden and named as such.

#### Scenario: Case replayed
- **WHEN** the Go test suite runs on a case with a recorded pipeline
- **THEN** it simulates the case's own context, without the network, and compares the results

### Requirement: GitLab's creation chain records and its service calibrates
Recordings SHALL come from GitLab's own pipeline creation chain, `Build` to `StopDryRun`, run outside Rails. In the tier-2 job, every recorded case the container can be put in SHALL also be asked of `Ci::CreatePipelineService` with `dry_run` on a real GitLab, and a difference SHALL fail the run.

#### Scenario: Wrong stand-in
- **WHEN** a stand-in of the recorder leaves unset a variable that the real GitLab sets, and a recorded case shows it
- **THEN** the tier-2 job fails and names the case

### Requirement: The recorded contexts cover each kind of pipeline
Cases SHALL be recorded for pushes to a branch and of a tag, for the sources `web`, `api`, `trigger`, `schedule` and `pipeline`, and for detached merge requests. In each kind of context, one case SHALL show which predefined variables are unset, empty or set.

#### Scenario: Kind without the predefined-variables case
- **WHEN** a kind of context has no case showing the predefined variables
- **THEN** the coverage test fails

### Requirement: What no recording can show stays Partial
The matrix SHALL keep as `Partial`, never `Implemented`, the features holding: a job rule that reads `CI_PIPELINE_IID`; a rule that reads another runtime fact of the `variables` spec; merged results pipelines and the `environment_scope` of group variables, which need a licensed GitLab to calibrate them.

#### Scenario: Merged results
- **WHEN** no licensed instance has calibrated a merged results pipeline
- **THEN** its feature is `Partial` in the matrix, even if every recorded case passes

### Requirement: The outcome, the job set, when and allow_failure are compared
The runner SHALL compare exactly: the pipeline's outcome; GitLab's error messages, in order; the names of the created jobs, in order, with their stage; and each job's `when`, `allow_failure` and `failure_reason`. The recording SHALL list jobs only for a created pipeline. A field the oracle does not expose SHALL be left out of the recording and counted as not compared.

#### Scenario: Extra job
- **WHEN** the tool creates a job the recording does not have
- **THEN** the case fails and names the job and the tool's decision for it

#### Scenario: Different when
- **WHEN** both create `deploy` and the recording has `when: manual`, the tool `on_success`
- **THEN** the case fails and names `deploy` and both values

### Requirement: The needs and the delay of a created job are compared
A recording SHALL hold, per created job, the needs GitLab keeps (name, `artifacts`, `optional`), in order, and its `start_in`. The tool's `dropped_needs` SHALL be exactly the optional ones of jobs not in the recorded pipeline, its `needs` the others, and each `created` SHALL say whether that job is there. A job ordered by its stage SHALL differ from one with an empty list. `start_in` SHALL be compared as text.

#### Scenario: Need lost
- **WHEN** the recording of `b` has a need of `c` that the tool gives neither in `needs` nor in `dropped_needs`
- **THEN** the case fails and names `b` and both lists (fixture `simulate/needs-optional-beside-kept`)

#### Scenario: Delay of the matching rule
- **WHEN** the matching rule has `start_in: 1 day` and the tool gives another delay, or none
- **THEN** the case fails and names the job and both values (fixture `simulate/when-and-allow-failure`)

#### Scenario: Field the real GitLab does not give
- **WHEN** the job of the real GitLab has no value to read for a recorded field, `null` included
- **THEN** the calibration reports a difference for that field

### Requirement: What O4 does not show is not claimed
The reasons in decision records, variable values, tags, `workflow:name`, `auto_cancel`, and anything after creation SHALL NOT be compared, and the reference documentation SHALL say so.

#### Scenario: Matrix entry
- **WHEN** the compatibility matrix is generated
- **THEN** each simulation feature's status follows from O4 cases only

### Requirement: An undecided result never passes a case
A recorded case whose simulation is undecided or not checked SHALL count as not implemented, never as passing.

#### Scenario: Undecided case
- **WHEN** a recorded case makes the tool answer `undecided`
- **THEN** it is reported as not implemented, with the fact the tool lacked

### Requirement: Each feature is recorded in at least two contexts
Each feature id of job rules, `only`/`except`, `workflow:rules`, variables and needs pruning SHALL have recorded cases in at least two contexts that lead to different answers.

#### Scenario: Coverage check
- **WHEN** the coverage test runs
- **THEN** it fails for a simulation feature id with fewer than two contexts
