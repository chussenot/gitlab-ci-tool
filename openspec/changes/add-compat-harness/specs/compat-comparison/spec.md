# Spec Delta

## Purpose

Defines how the offline runner replays every compatibility case against the tool and decides
pass, fail or not implemented, field by field, so that compatibility is a measured property
and an accepted difference is always listed with a reason.

## ADDED Requirements

### Requirement: Cases replay offline in the Go test suite
`go test ./...` SHALL load every case under `testdata/compat/`, run the tool's engine on it in the case's mode and settings, and compare the tool's GitLab view with the case's recording for the pinned version. It SHALL NOT need Ruby, Docker, network access or credentials.

#### Scenario: Pull-request CI
- **WHEN** CI runs `go test ./...` on a machine with no Ruby, no Docker and no network
- **THEN** every case is replayed and the test result depends only on the committed files

### Requirement: Each field is compared under a fixed policy
The runner SHALL compare `valid`, `stages` and `includes` exactly; `errors` and `warnings` exactly and in order, from the tool's GitLab view only; `merged` and `jobs` exactly, object key order included. `stamp` and `merged_yaml` SHALL NOT be compared.

#### Scenario: Key order differs
- **WHEN** the tool's `merged` has the same keys and values as the recording but jobs `b` and `a` in the opposite order
- **THEN** the case fails on `merged` and the report shows the first differing key position

#### Scenario: Extended-view diagnostic present
- **WHEN** the tool reports one GitLab-view error equal to the recording and one extra extended-view diagnostic
- **THEN** `errors` matches, because extended-view diagnostics are not compared

#### Scenario: Error order differs
- **WHEN** the tool reports the recorded errors in a different order
- **THEN** the case fails on `errors`

### Requirement: YAML syntax errors are compared by category and line
When the recording's `yaml_error` is not null, the runner SHALL compare under the `category` policy: the case matches when the tool's GitLab view holds exactly one error, it is a YAML syntax error, and its line equals `yaml_error.line`. Message wording SHALL NOT be compared.

#### Scenario: Same line, different wording
- **WHEN** the recording has `yaml_error.line` 2 and the tool reports one YAML syntax error at line 2 with different text
- **THEN** the YAML error matches

#### Scenario: Different line
- **WHEN** the tool reports its YAML syntax error at line 3 and the recording says line 2
- **THEN** the case fails, naming both lines

#### Scenario: Tool reports another kind of error
- **WHEN** the recording has a `yaml_error` and the tool reports an include error instead
- **THEN** the case fails on the error category

### Requirement: A set policy is available but unassigned
The runner SHALL provide a `set` policy (equal as multisets, order ignored) besides `exact` and `category`. No field SHALL use it unless fixture-format.md assigns it.

#### Scenario: No field uses set today
- **WHEN** the runner compares any case under the current contract
- **THEN** no field is compared with the `set` policy

### Requirement: Fields of unimplemented stages count as not implemented
A field SHALL be compared only once the tool implements the stage that produces it. A case whose compared fields all match but which has an uncompared field SHALL count as not implemented, not as passed or failed.

#### Scenario: Engine stub
- **WHEN** the engine is the slice-0 stub, which implements no stage
- **THEN** every case is reported as not implemented and the test passes

#### Scenario: Stages 1 to 5 implemented
- **WHEN** the engine implements stages 1 to 5 but not stage 6
- **THEN** `merged` is compared, `jobs` is not, and a case whose `merged` matches counts as not implemented

#### Scenario: Compared field mismatches
- **WHEN** a compared field differs from the recording
- **THEN** the case fails, whatever the state of other fields

### Requirement: Known differences are listed and strict
`testdata/compat/known-differences.yaml` SHALL be a list of entries with `case` (path), `id`, `reason` and `feature`. A mismatching case not listed SHALL fail the run. A listed case that matches SHALL also fail the run, so the list cannot rot.

#### Scenario: Unlisted mismatch
- **WHEN** a case mismatches and is not in the list
- **THEN** the run fails and names the case and the differing field

#### Scenario: Listed mismatch
- **WHEN** a case mismatches and is listed with id, reason and feature
- **THEN** the run passes and reports the case as a known difference

#### Scenario: Listed case now passes
- **WHEN** a listed case matches its recording
- **THEN** the run fails and asks for the entry to be removed

#### Scenario: Entry for a case that does not exist
- **WHEN** an entry names a case path with no archive
- **THEN** the run fails and names the stale entry

### Requirement: Per-case results are written for the matrix generator
The runner SHALL write each case's outcome (`pass`, `fail`, `known-difference`, `not-implemented`) with its path, features and whether GitLab found the configuration valid, in a machine-readable file read by the matrix generator.

#### Scenario: Results file after a run
- **WHEN** the runner has replayed every case
- **THEN** the results file has one record per case with its outcome, features and recorded `valid` value, in case-path order

### Requirement: Replay is deterministic
Two runs over the same files SHALL produce byte-identical results files and reports.

#### Scenario: Double run
- **WHEN** the runner is run twice on an unchanged tree
- **THEN** both results files are byte-identical
