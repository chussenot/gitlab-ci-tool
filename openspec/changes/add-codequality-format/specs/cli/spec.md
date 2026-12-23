# Spec Delta

## ADDED Requirements

### Requirement: check emits a Code Quality report
`check --format codequality` SHALL print a JSON array, one entry per diagnostic, with `description`, `check_name` (the code), `fingerprint`, `severity` and `location` (`path`, `lines.begin`). Errors are `critical` (`major` if uncertain), warnings `minor`, infos `info`. It SHALL exit as `check --format json` does and print no masked value.

#### Scenario: Error, warning and unchecked feature
- **WHEN** the configuration has one of each
- **THEN** the report holds an entry for each and two runs give identical bytes

#### Scenario: No diagnostic
- **WHEN** `check --format codequality` runs on a clean configuration
- **THEN** it prints `[]` and exits 0

### Requirement: A Code Quality entry names a file of the repository
An entry whose diagnostic has no position, or one outside the repository's files, SHALL take the root configuration file and line 1; an outside position SHALL start the description. The fingerprint SHALL NOT depend on line or column, and SHALL differ between entries.

#### Scenario: Unrelated line added
- **WHEN** a line unrelated to a diagnostic is added above it
- **THEN** its `lines.begin` changes and its fingerprint does not
