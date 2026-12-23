# drift-pipeline Specification

## Purpose

Defines the drift pipeline: the steps that report what a newer GitLab would change for the
tool (re-recorded cases, mapped upstream files, feature flags, messages), how they run
(`tools/oracle/drift`, the weekly `oracle-drift.yml`) and what a run may and may not change.

## Requirements

### Requirement: Each drift step is one command
`tools/oracle/drift <step> --ref <tag>` SHALL run one step of testing.md §6 against a candidate GitLab release tag and write `<step>.json` and `<step>.md` under `--out`. It SHALL NOT write to the repository's tracked files.

#### Scenario: Candidate equal to the pin
- **WHEN** every step runs with the pinned checkout as both sides
- **THEN** the summary reports zero differences

### Requirement: Source tree steps need no recording
The `upstream`, `flags` and `messages` steps SHALL compare two GitLab source trees and SHALL NOT need gems, Docker or recordings.

#### Scenario: A mapped file changed
- **WHEN** a file listed in `docs/upstream-map.yaml` differs or is gone in the candidate tree
- **THEN** `upstream` lists it as changed or removed

#### Scenario: A consulted flag flips
- **WHEN** the `default_enabled` of a consulted feature flag differs, or the candidate's code consults a new one
- **THEN** `flags` lists it

#### Scenario: A message is reworded
- **WHEN** a string literal of a mapped Ruby file changes
- **THEN** `messages` lists the old and the new literal

### Requirement: Candidate recordings are compared per feature area
The `record` step SHALL record the cases into a copy under the candidate's oracle id. The `cases` step SHALL compare each case's answers, stamp aside, under each recorded Ruby, grouped by area. A case without a candidate recording SHALL be reported as not recorded.

#### Scenario: An answer changed
- **WHEN** the candidate answers a case differently
- **THEN** `cases` names the case, its area and the fields that differ

### Requirement: The summary says what did not run
The `summary` step SHALL list all six steps and SHALL mark a step without a result as not run, never as without difference.

#### Scenario: Tree steps only
- **WHEN** `summary` follows the three tree steps alone
- **THEN** `record`, `cases` and `calibration` are marked as not run

### Requirement: A scheduled workflow reports drift
A workflow SHALL run the drift steps weekly and on demand for a given tag, with read-only permissions, publish the summary as the job summary and upload the results. The weekly run SHALL take the highest `vX.Y.Z-ee` tag.

#### Scenario: On demand
- **WHEN** the workflow is started with a tag
- **THEN** that tag is the candidate
