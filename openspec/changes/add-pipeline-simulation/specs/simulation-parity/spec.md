# Spec Delta

## Purpose

Defines observation point O4: what GitLab's own pipeline creation is recorded for, and what
`simulate` is compared on. How GitLab is driven is decided by the oracle spike (`gct-djd`,
design open point 1); these requirements hold for either route.

## ADDED Requirements

### Requirement: An O4 case is a repository, a context and a recorded pipeline
A simulation case SHALL hold the configuration, the context as a `--context` file, and a recorded result written only by the recorder. A context the oracle cannot put GitLab in SHALL NOT be recorded nor imitated: its scenario is covered by a golden and named as such.

#### Scenario: Case replayed
- **WHEN** the Go test suite runs on a case with a recorded pipeline
- **THEN** it simulates the case's own context, without the network, and compares the results

### Requirement: The outcome, the job set, when and allow_failure are compared
The runner SHALL compare exactly: the pipeline's outcome; GitLab's error messages, in order; the names of the created jobs, in order, with their stage; and each job's `when` and `allow_failure`. A field the oracle does not expose SHALL be left out of the recording and counted as not compared.

#### Scenario: Extra job
- **WHEN** the tool creates a job the recording does not have
- **THEN** the case fails and names the job and the tool's decision for it

#### Scenario: Different when
- **WHEN** both create `deploy` and the recording has `when: manual`, the tool `on_success`
- **THEN** the case fails and names `deploy` and both values

### Requirement: What O4 does not show is not claimed
The reasons in decision records, variable values, `needs`, `start_in`, tags, `workflow:name`, `auto_cancel`, and anything after creation SHALL NOT be compared, and the reference documentation SHALL say so.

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
