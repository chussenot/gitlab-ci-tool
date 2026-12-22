# fixture-recorder Specification

## Purpose

Defines how GitLab results are written into compatibility cases: one command, run outside
pull-request CI, that is the only writer of `expected/` and produces no diff when nothing
changed.

## Requirements

### Requirement: The recorder writes the oracle result into the case
`tools/oracle record <path>...` SHALL run the oracle on each case at the given paths (archives, or directories searched recursively) and write the result into the archive as `expected/gitlab-src@v<version>-<edition>.json` for the pinned version, leaving every other archive file byte-identical.

#### Scenario: Recording a new case
- **WHEN** `tools/oracle record testdata/compat/extends/chain.txtar` runs on a case with no `expected/` file
- **THEN** the archive gains `expected/gitlab-src@v19.7.0-ee.json` holding the oracle's JSON, and its comment, `case.yaml` and repository files are unchanged

#### Scenario: Recording a directory
- **WHEN** `tools/oracle record testdata/compat/include` runs
- **THEN** every `.txtar` archive under that directory is recorded, in path order

### Requirement: Recording is idempotent
When the new result equals the stored one in every field except `stamp.recorded_at`, the recorder SHALL keep the stored `recorded_at` and leave the archive byte-identical.

#### Scenario: Second run
- **WHEN** the recorder runs twice on the same cases with the same oracle image
- **THEN** the second run changes no file

#### Scenario: GitLab result changed
- **WHEN** a re-pin changes the message GitLab returns for a case
- **THEN** the recorder rewrites the result with the new message and a new `recorded_at`

### Requirement: Recorded JSON has a canonical form
The recorder SHALL write the JSON with a fixed indentation, a trailing newline and the protocol's field order, so a change in a result shows as a line diff in review.

#### Scenario: Reviewing a re-recording
- **WHEN** one error message changes in a recording
- **THEN** the diff of the archive touches only the lines of that message and of `recorded_at`

### Requirement: The recorder refuses a stamp that does not match the pin
The recorder SHALL fail without writing when the oracle's stamp (`gitlab_version`, `gitlab_commit`, `edition`, `ruby`) differs from `gitlab-pin.yaml`.

#### Scenario: Stale oracle image
- **WHEN** the oracle image was built for an older commit than `gitlab-pin.yaml` names
- **THEN** the recorder exits non-zero, names the mismatching stamp fields and writes nothing

### Requirement: A failing case does not stop the others
When the oracle fails on one case (invalid case, oracle crash), the recorder SHALL report it, continue with the remaining cases, and exit non-zero at the end.

#### Scenario: One invalid case in a directory
- **WHEN** one archive in the directory has no `case.yaml`
- **THEN** the other archives are recorded, the invalid one is named in the output, and the exit status is non-zero
