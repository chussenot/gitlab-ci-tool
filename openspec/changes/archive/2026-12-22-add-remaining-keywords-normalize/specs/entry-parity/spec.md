# Spec Delta

## Purpose

Adds to `entry-parity` (change `add-entry-validation`) how slice-3 cases are tagged and how
the matrix accounts for every entry class of the pinned GitLab. Its requirement "The runner
compares O2 while later stages are missing" stops applying to `stages` and `jobs`, which the
`builds-parity` spec now compares.

## ADDED Requirements

### Requirement: A case declares the features that block it
A case SHALL declare, in `features:`, the feature id of every keyword or feature it uses that belongs to a slice after 2. A check SHALL fail when the tool's run of a case reports a `TOOL` diagnostic for a feature the case does not declare.

#### Scenario: Slice-2 id on a slice-3 case
- **WHEN** a case declares `keyword.core.image` and the tool reports the `image:docker` schema `TOOL` diagnostic on it
- **THEN** the check fails until the case also declares the schema keys' feature id

#### Scenario: Expression case
- **WHEN** a case's only `TOOL` diagnostic is for a `rules:if` expression
- **THEN** it declares `expr`, and the matrix counts it under `expr` (slice 5), not against slice 3

### Requirement: Slice-3 keywords have their own feature ids
`keyword.other` SHALL be split in `tools/compatgen/features.txt` into one id per keyword or entry family, each planned for slice 3: at least `release`, `pages` with `publish`, `coverage`, `hooks`, `id_tokens`, job `inputs`, `trigger`, `parallel`, the JSON-schema keys, `secrets`, `identity` and `dast_configuration`.

#### Scenario: Release case
- **WHEN** a mined case uses `release:`
- **THEN** it declares the `release` feature id, and the matrix row of that id counts it

### Requirement: Every entry class of the pin is implemented or explicitly unsupported
A committed script SHALL list the entry files of `lib/gitlab/ci/config/entry/` and, by file name only (no EE content is read into or committed to the repository), those the EE pin adds, and SHALL check that each is either ported (listed in `docs/upstream-map.yaml`) or named in the matrix as unsupported with its reason (unreachable, like `Release::Assets::Link` and the image `ports`; or planned for a later slice).

#### Scenario: New entry at a new pin
- **WHEN** the pin moves and GitLab adds an entry file
- **THEN** the check fails until the file is ported or listed as unsupported

### Requirement: The entry-class check runs where a GitLab checkout is
The entry-class check needs a GitLab checkout at the pin: it SHALL run in `mise run check` (task `upstream-check`) when `GITLAB_DIR` names one, and in the scheduled oracle workflow, which has one. Without a checkout (the pull request CI job) `upstream-check` SHALL say that the upstream files were not checked.

#### Scenario: No checkout
- **WHEN** `mise run upstream-check` runs and `GITLAB_DIR` names no directory
- **THEN** its output says that the upstream files were not checked
