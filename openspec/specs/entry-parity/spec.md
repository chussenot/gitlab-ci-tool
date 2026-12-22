# entry-parity Specification

## Purpose

Defines how the entry stage is measured against GitLab at observation point O2: what the
oracle records, which cases exist, how the runner compares them while stage 7 and
`Result#builds` are missing, and how tier-1 recordings are checked against a real GitLab.

## Requirements

### Requirement: Recordings hold the composed stages and jobs
The oracle result SHALL gain a field `composed`, after `jobs`: `{stages, jobs}` holding `Config#stages` and `Config#jobs` encoded like the other values, whenever `Config` was built and is valid, even if logical validation then fails; null otherwise. No other field SHALL change.

#### Scenario: Logical error after a valid entry stage
- **WHEN** job `a` has `stage: nope` and `stages: [build]`
- **THEN** `valid` is false, `jobs` is null, and `composed.jobs.a.stage` is `nope`

#### Scenario: Entry error
- **WHEN** a job has an unknown key
- **THEN** `composed` is null

### Requirement: Entry cases are mined from GitLab's specs and tagged
Cases SHALL be mined by running GitLab's `spec/lib/gitlab/ci/config/entry/**`, `spec/lib/gitlab/config/**` and `yaml_processor_spec.rb` under the tier-1 bootstrap with a recorder capturing each configuration given to `YamlProcessor#execute` and `Config#initialize`, de-duplicated, each with feature ids and a `source:` line. The mining script SHALL be committed and re-runnable at a new pin.

#### Scenario: Re-run at a new pin
- **WHEN** the mining script runs twice at the same pin
- **THEN** it produces the same cases

### Requirement: Every core keyword has valid and invalid cases
Every core-keyword feature id SHALL have a valid and an invalid case, and a case needing a slice-3 keyword SHALL be tagged so it does not count against slice 2.

#### Scenario: Case with a slice-3 keyword
- **WHEN** a mined case uses `release:`
- **THEN** it is tagged for slice 3 and is not counted in the slice-2 results

### Requirement: The runner compares O2 while later stages are missing
The runner SHALL compare `warnings` and `composed` exactly, key order included. It SHALL compare `errors` exactly when the tool's entry stage reports an error, and `valid` and `errors` exactly when stage 8 ran with no `TOOL` diagnostic (`logical-validation` spec); otherwise they SHALL count as not implemented. `stages` and `jobs` (`Result#builds`, observation point O3) SHALL count as not implemented.

#### Scenario: Entry error case
- **WHEN** the recording's errors come from the entry stage and the tool reports the same messages in the same order
- **THEN** the case passes

### Requirement: A case can pass at O2
A case whose compared fields all match SHALL be reported as passing when no field is left not implemented, and as passing at O2 when only the later-stage fields are; the slice-2 exit counts both. Any other case fails or is a listed known difference.

#### Scenario: Valid case
- **WHEN** the recording is valid, the case uses core keywords only, and the tool's `composed` and `warnings` match
- **THEN** `valid` and `errors` are compared too, the case passes at O2, and the results file names `stages` and `jobs` as not implemented

### Requirement: Tier 1 is calibrated against tier 2
A scripted run SHALL send every case of the corpus to a GitLab EE container at the pinned version through CI Lint and compare `valid`, `errors`, `warnings`, `merged_yaml` and `includes` with the tier-1 recording. Every difference SHALL be either fixed in the harness or explained in the oracle how-to.

#### Scenario: Calibration run
- **WHEN** the calibration script runs on the corpus
- **THEN** it reports zero unexplained differences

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
