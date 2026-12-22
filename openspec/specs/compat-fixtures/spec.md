# compat-fixtures Specification

## Purpose

Defines the on-disk format of a compatibility case: one txtar archive holding a
configuration, how to run it, and GitLab's recorded results for it. The format is the
contract between case authors, the oracle, the recorder, the runner and the matrix generator.

## Requirements

### Requirement: One case is one txtar archive under testdata/compat
A compatibility case SHALL be exactly one txtar archive at `testdata/compat/<area>/<name>.txtar`, where `<area>` is the case's `area:` header value. Only files with the `.txtar` extension under `testdata/compat/` are cases.

#### Scenario: A case file is discovered
- **WHEN** the runner scans `testdata/compat/` and finds `testdata/compat/extends/chain.txtar`
- **THEN** it loads that file as one case named `extends/chain`

#### Scenario: Area directory and header disagree
- **WHEN** `testdata/compat/include/x.txtar` declares `area: extends`
- **THEN** loading the case fails with an error naming the file, the directory area and the header area

### Requirement: The archive comment is a description followed by header lines
The txtar comment (the text before the first file marker) SHALL be a one-line description, followed by the header lines `area:`, `features:` and `source:`, each required exactly once. Any other header key, or a missing one, SHALL make the case invalid.

#### Scenario: Well-formed header
- **WHEN** the comment is `Extends chain overrides image.` then `area: extends`, `features: [extends]`, `source: hand-written`
- **THEN** the case loads with that description, area, feature list and source

#### Scenario: Missing source header
- **WHEN** the comment has `area:` and `features:` but no `source:` line
- **THEN** loading the case fails with an error naming the file and the missing `source:` header

### Requirement: The features header lists matrix feature ids
`features:` SHALL be a YAML flow list of one or more feature ids, each declared in the feature catalogue `tools/compatgen/features.txt`, from which the matrix of docs/reference/gitlab-compatibility.md is generated.

#### Scenario: Unknown feature id
- **WHEN** a case declares `features: [extends.typo]` and `extends.typo` is not in the feature catalogue
- **THEN** loading the case fails with an error naming the case and the unknown id

#### Scenario: Empty feature list
- **WHEN** a case declares `features: []`
- **THEN** loading the case fails, because every case counts toward at least one feature

### Requirement: The source header records where the input came from
`source:` SHALL be one of `hand-written`, `spec-mined:<upstream path>:<line>`, `corpus:<path>` or `template:<path>`. Content from GitLab's `doc/` or `ee/` directories SHALL NOT be committed in a case.

#### Scenario: Spec-mined source
- **WHEN** a case declares `source: spec-mined:spec/lib/gitlab/ci/config/extendable_spec.rb:120`
- **THEN** the case loads and its source is recorded as that upstream path and line

#### Scenario: Unrecognised source form
- **WHEN** a case declares `source: docs`
- **THEN** loading the case fails with an error listing the four accepted forms

### Requirement: case.yaml says how to run the case
Every case SHALL contain a `case.yaml` file with the optional keys `entry` (default `.gitlab-ci.yml`), `mode` (`lint` or `pipeline`, default `pipeline`), `settings`, `feature_flags` and `variables` (maps, default empty). Any other key SHALL make the case invalid.

#### Scenario: Defaults apply
- **WHEN** `case.yaml` is empty
- **THEN** the case runs with entry `.gitlab-ci.yml`, mode `pipeline`, and no setting, feature-flag or variable overrides

#### Scenario: Lint mode
- **WHEN** `case.yaml` contains `mode: lint`
- **THEN** both the oracle and the tool process the entry file as raw content, without the synthetic pipeline include

#### Scenario: Unknown mode
- **WHEN** `case.yaml` contains `mode: dry_run`
- **THEN** loading the case fails with an error naming the accepted modes `lint` and `pipeline`

#### Scenario: Missing case.yaml
- **WHEN** an archive has no `case.yaml` file
- **THEN** loading the case fails with an error naming the file

### Requirement: Other files are the case's repository
Every archive file that is not `case.yaml` and not under `expected/` SHALL be a repository file of the case, at the path given by its file marker, relative to the repository root. The entry file SHALL be one of them.

#### Scenario: Multi-file repository
- **WHEN** an archive holds `.gitlab-ci.yml`, `templates/language.yml` and `templates/base.yml`
- **THEN** an `include: templates/language.yml` in the entry resolves to the archive's `templates/language.yml`

#### Scenario: Entry file absent
- **WHEN** `case.yaml` names `entry: ci/main.yml` and the archive has no `ci/main.yml`
- **THEN** loading the case fails with an error naming the missing entry file

### Requirement: Recorded results are named by oracle and pinned version
A recorded result SHALL be the archive file `expected/gitlab-src@v<version>-<edition>.json`, with `<version>` and `<edition>` taken from `gitlab-pin.yaml` (today `expected/gitlab-src@v19.7.0-ee.json`). Files under `expected/` SHALL be written only by the recorder.

#### Scenario: Result for the pinned version
- **WHEN** `gitlab-pin.yaml` pins version `19.7.0`, edition `ee`
- **THEN** the runner reads the case's result from `expected/gitlab-src@v19.7.0-ee.json`

#### Scenario: Case without a recording for the pinned version
- **WHEN** a case has no `expected/gitlab-src@v19.7.0-ee.json`
- **THEN** the runner reports the case as unrecorded and the test fails
