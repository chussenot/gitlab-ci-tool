# Spec Delta

## Purpose

Defines how stage 6 shows to a user: the engine runs it after `merged`, `dump` prints its
result, `check` reports its diagnostics without claiming a validity it has not checked,
the merged snapshot takes GitLab's in-place rewrites, and its codes are registered.

## ADDED Requirements

### Requirement: The engine runs the entry stage after merged
The engine SHALL run stage 6 on the merged tree when stages 1 to 5 report no GitLab-view error, and SHALL NOT run it otherwise. Its errors and warnings SHALL all be in the GitLab view, in GitLab's order, after any stage 1 to 5 diagnostic.

#### Scenario: Include error first
- **WHEN** an include is missing and a job has an unknown key
- **THEN** the GitLab view holds only the include error, and no `KEY` diagnostic is reported

### Requirement: Entry diagnostics have KEY codes and two views
Each distinct entry condition SHALL have a registered `KEY` code; warnings SHALL have severity `warning`. The GitLab view SHALL hold GitLab's exact messages, duplicates included. The extended view SHALL hold one diagnostic per condition, in original case, with indexes, the source span and, for an inherited node, the jobs that hold it as related locations.

#### Scenario: Duplicated default error
- **WHEN** `default: {interruptible: 1}` is inherited by jobs `a` and `b`
- **THEN** the GitLab view holds the message three times and the extended view one `KEY` diagnostic naming `a` and `b`

#### Scenario: Codes page
- **WHEN** a `KEY` code is added
- **THEN** the generated diagnostics reference lists it

### Requirement: dump prints the composed configuration
`dump --stage composed` SHALL print the stage-6 result as YAML or JSON: `stages` (GitLab's `Config#stages`), `variables` (the top-level variables with their data), `workflow` (`rules`, `name`, `auto_cancel`) and `jobs` (GitLab's `Config#jobs`, hidden jobs excluded, in configuration order), each value with its derivation under `--provenance`. A part whose entry is invalid SHALL be null, as GitLab's reader returns. `dump --stage normalized` SHALL say the stage is not implemented and exit 3.

#### Scenario: Composed job
- **WHEN** `dump --stage composed --format json` runs on `build: {script: [echo]}`
- **THEN** `jobs.build` equals GitLab's composed job, key order included, and `stages` is `.pre`, `build`, `test`, `deploy`, `.post`

#### Scenario: Invalid job
- **WHEN** `dump --stage composed` runs and one job is invalid
- **THEN** `jobs` is null and the tool exits 1

### Requirement: check reports entry validation without claiming validity
`check` SHALL print the entry diagnostics in both views. When the GitLab view holds a certain error it SHALL exit 1. Otherwise it SHALL say that entry validation passed and that normalisation and logical validation (stages 7 and 8) are not implemented, SHALL NOT report the configuration as valid, and SHALL exit 2. `check --format gitlab` SHALL still answer that the CI Lint format is not implemented.

#### Scenario: Entry error
- **WHEN** `check` runs on a job with `when: bogus`
- **THEN** it prints `jobs:a when should be one of: on_success, on_failure, always, manual, delayed` in the GitLab view and exits 1

#### Scenario: Entry stage clean
- **WHEN** `check` runs on `build: {script: [echo]}`
- **THEN** it says entry validation passed and logical validation is not implemented, and exits 2

#### Scenario: Unimplemented keyword
- **WHEN** `check` runs on a configuration whose only problem is a `release:` keyword
- **THEN** a `TOOL` diagnostic names `release`, and the tool exits 2

### Requirement: Exit codes of the other commands follow stage 6
`dump --stage composed`, `trace` and `explain` SHALL exit 0 when stages 1 to 6 report no error and no unsupported feature, 1 on a certain GitLab-view error, 2 when the result is incomplete, and 3 on a usage error.

#### Scenario: Clean composed dump
- **WHEN** `dump --stage composed` runs on `build: {script: [echo]}`
- **THEN** it exits 0

### Requirement: merged takes GitLab's in-place rewrites
When stage 6 reports no error, the GitLab-view `merged` SHALL hold the rewrites GitLab's entries make in place when a job's value is read: each `artifacts:reports` value wrapped in an array, `retry:when` and `retry:exit_codes` wrapped and a null `retry:exit_codes` removed, `allow_failure:exit_codes` wrapped, including in a `default:` entry a job inherits, each with a `normalize` derivation.

#### Scenario: Inherited reports
- **WHEN** `default:` has `artifacts: {reports: {junit: d.xml}}` and job `a` has no `artifacts`
- **THEN** `merged` holds `default.artifacts.reports.junit: [d.xml]`

### Requirement: merged is not rewritten when entries are invalid
When stage 6 reports an error, `merged` SHALL be the stage-5 tree. `release:assets` SHALL be a `TOOL` diagnostic until `release` is implemented.

#### Scenario: Invalid configuration
- **WHEN** job `a` has `retry: {max: 1, when: always}` and `stage: 1`
- **THEN** `merged` holds `retry: {max: 1, when: always}` unchanged

#### Scenario: Valid entries, logical error
- **WHEN** job `a` has `retry: {max: 1, when: always}` and its stage is not in `stages:`
- **THEN** `merged` holds `when: [always]`

#### Scenario: Templates no longer withheld
- **WHEN** the compat runner compares GitLab's templates
- **THEN** the templates using these keys are compared on `merged`, and no template is withheld for them
