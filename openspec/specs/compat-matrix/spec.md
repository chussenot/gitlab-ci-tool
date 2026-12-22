# compat-matrix Specification

## Purpose

Defines how the compatibility matrix in docs/reference/gitlab-compatibility.md is derived
from replayed fixture results, so that no feature can be marked implemented by editing
prose.

## Requirements

### Requirement: The matrix section is generated
`tools/compatgen` SHALL rewrite only the text between `<!-- BEGIN GENERATED: compat-matrix (tools/compatgen) -->` and `<!-- END GENERATED: compat-matrix -->` in docs/reference/gitlab-compatibility.md, from the runner's per-case results. A `mise` task SHALL run it.

#### Scenario: Regeneration
- **WHEN** the `mise` task runs after a test run
- **THEN** the section between the markers is rewritten and the rest of the page is byte-identical

#### Scenario: Hand edit inside the markers
- **WHEN** a pull request edits a status inside the markers without changing any fixture result
- **THEN** the CI check that regenerates the section and compares it fails

### Requirement: Status follows the fixture results
Per feature id, the status SHALL be Implemented when every case declaring it passes, at least one such case is valid and one invalid per the recording, and none is a known difference; Partial when some case passes or a known difference exists; otherwise Not implemented.

#### Scenario: Implemented
- **WHEN** feature `extends` has five passing cases, two of them recorded invalid, and no known difference
- **THEN** its status is Implemented

#### Scenario: Only valid cases
- **WHEN** every case of a feature passes but all are recorded valid
- **THEN** its status is Partial, not Implemented

#### Scenario: Known difference
- **WHEN** every case of a feature passes except one listed in known-differences.yaml
- **THEN** its status is Partial and the known difference is listed with its reason

#### Scenario: Engine stub
- **WHEN** every case is not implemented, as with the slice-0 engine stub
- **THEN** every feature id shows Not implemented

#### Scenario: Cases matching on the fields compared so far
- **WHEN** a feature's cases are not implemented but some match on every field compared, with `jobs` not compared yet
- **THEN** its status is Not implemented, followed by how many cases match so far and which fields they wait for

### Requirement: The feature catalogue is the source of the rows
The generated section SHALL list every feature of `tools/compatgen/features.txt` exactly once, with its group, description and planned slice, in catalogue order, including features no case declares yet.

#### Scenario: Feature with no case
- **WHEN** no case declares `include.remote`
- **THEN** `include.remote` still appears, with status Not implemented

#### Scenario: Adding a feature
- **WHEN** a contributor adds a feature id to the catalogue and regenerates
- **THEN** the new row appears in the catalogue's group, and no prose outside the markers changes
