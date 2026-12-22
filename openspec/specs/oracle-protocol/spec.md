# oracle-protocol Specification

## Purpose

Defines how the tier-1 oracle (GitLab's own Ruby at the pinned commit, run outside Rails)
is invoked on a case and the JSON object it returns, so that a GitLab result can be stored,
read back and compared without Ruby.

## Requirements

### Requirement: The oracle runs one case and prints one JSON object
`tools/oracle run <case.txtar>` SHALL process the case with GitLab's code at the commit pinned in `gitlab-pin.yaml`, in the case's mode, and print exactly one JSON object on standard output. It SHALL NOT read the network.

#### Scenario: Single-file case in pipeline mode
- **WHEN** `tools/oracle run` is given a case whose only repository file is a valid `.gitlab-ci.yml` and whose mode is `pipeline`
- **THEN** it prints one JSON object with `valid: true` and exits 0

#### Scenario: Single-file case in lint mode
- **WHEN** the same case is run with `mode: lint`
- **THEN** it prints one JSON object computed from the raw content, without the synthetic `include: [{local: .gitlab-ci.yml}]` wrapper

### Requirement: The result carries exactly the protocol fields
The JSON object SHALL have exactly the fields `stamp`, `valid`, `errors`, `warnings`, `yaml_error`, `merged`, `merged_yaml`, `stages`, `jobs` and `includes`, in that order, with the types of the fixture-format contract (docs/reference/fixture-format.md).

#### Scenario: Valid configuration
- **WHEN** the oracle runs a valid configuration
- **THEN** `valid` is `true`, `errors` is `[]`, `yaml_error` is `null`, and `merged`, `merged_yaml`, `stages`, `jobs` and `includes` are non-null

#### Scenario: Invalid configuration
- **WHEN** the oracle runs a configuration whose job extends an unknown base
- **THEN** `valid` is `false` and `errors` holds GitLab's message for it, verbatim

### Requirement: errors and warnings are GitLab's messages in GitLab's order
`valid` SHALL be the value of `YamlProcessor::Result#valid?`. `errors` and `warnings` SHALL be arrays of GitLab's message strings, verbatim and in the order GitLab returns them.

#### Scenario: Several entry errors
- **WHEN** GitLab reports two errors for a configuration
- **THEN** `errors` holds both strings in GitLab's order, unmodified

### Requirement: yaml_error describes a YAML syntax error
`yaml_error` SHALL be `null` unless loading failed with a Psych syntax error; then it SHALL be an object with `line`, `column`, `problem` and `context` as Psych reports them.

#### Scenario: Flow sequence not closed
- **WHEN** the entry file is `a: [x` followed by more lines
- **THEN** `yaml_error` holds the line and column Psych reports, its `problem` and its `context`, and `errors` holds Psych's message

#### Scenario: Error that is not a syntax error
- **WHEN** loading fails with `Tried to load unspecified class: Date`
- **THEN** `yaml_error` is `null` and `errors` holds that message

### Requirement: merged is GitLab's composed hash, in order
`merged` SHALL be `Config#to_hash` with keys stringified, as an ordered JSON value (object key order equals GitLab's hash order), or `null` when loading failed. `merged_yaml` SHALL be GitLab's own `merged_yaml` text, or `null`.

#### Scenario: Job order follows the include merge
- **WHEN** an included file defines job `a` and the entry defines job `b` after including it
- **THEN** the keys of `merged` list `a` before `b`, and `merged_yaml` is the text GitLab produces

#### Scenario: Loading failed
- **WHEN** the entry file has a YAML syntax error
- **THEN** `merged` and `merged_yaml` are `null`

### Requirement: stages, jobs and includes are GitLab's projections
`stages` SHALL be GitLab's stage list, `jobs` SHALL be `Result#builds` in order, and `includes` SHALL be GitLab's include metadata entries with `type`, `location`, `blob`, `raw`, `extra`, `context_project` and `context_sha`; each is `null` when GitLab did not produce it.

#### Scenario: A local include
- **WHEN** the entry includes `templates/base.yml`
- **THEN** `includes` has one entry with `type` `local` and `location` `templates/base.yml`

### Requirement: The stamp identifies how the result was produced
`stamp` SHALL hold `oracle` (`gitlab-src`), `gitlab_version`, `gitlab_commit`, `edition`, `ruby`, `psych`, `libyaml`, `feature_flags` (every flag value consulted), `settings` (every setting value used) and `recorded_at`.

#### Scenario: Stamp matches the pin
- **WHEN** the oracle image is built from `gitlab-pin.yaml` (19.7.0, `e550935b1397…`, ee, Ruby 3.4.13)
- **THEN** the stamp's `gitlab_version`, `gitlab_commit`, `edition` and `ruby` equal those values

#### Scenario: Overridden feature flag
- **WHEN** `case.yaml` sets a feature flag to `true`
- **THEN** `stamp.feature_flags` records that flag as `true`, alongside the default value of every other flag consulted

### Requirement: Values JSON cannot carry are tagged
A value JSON cannot represent SHALL be a single-key object: `{"$sym": "<name>"}` for a Ruby Symbol, `{"$float": "inf" | "-inf" | "nan"}`, `{"$bytes": "<base64>"}` for a binary string, `{"$bigint": "<digits>"}` for an integer beyond 64 bits.

#### Scenario: Binary scalar
- **WHEN** a value is written `!!binary aGVsbG8=`
- **THEN** it appears in `merged` as `{"$bytes": "aGVsbG8="}`

#### Scenario: Infinite float
- **WHEN** a value is written `.inf`
- **THEN** it appears as `{"$float": "inf"}`

#### Scenario: Integer beyond 64 bits
- **WHEN** a value is written `123456789012345678901234567890`
- **THEN** it appears as `{"$bigint": "123456789012345678901234567890"}`

### Requirement: include:local is served from the case's files
The oracle SHALL answer `include:local` from the case's repository files, through a stub of repository access only, so that GitLab's own include code and messages run unchanged.

#### Scenario: Nested local includes
- **WHEN** the entry includes `a.yml`, which includes `b.yml`, both in the archive
- **THEN** `merged` contains the content of both files and `includes` lists both

#### Scenario: Missing local file
- **WHEN** the entry includes `missing.yml`, which is not in the archive
- **THEN** `errors` holds GitLab's own message ``Local file `missing.yml` does not exist!``, with the pipeline-mode prefix where GitLab adds one

### Requirement: Only infrastructure is stubbed
The oracle SHALL NOT change GitLab CI configuration logic. Stubs SHALL replace infrastructure only (database, Gitaly, Redis, HTTP, settings); the one seam allowed inside `lib/gitlab/ci/config/` is the method that fetches a local file's bytes. Each stub SHALL be listed in the oracle's documentation.

#### Scenario: Reviewing the stub list
- **WHEN** a reviewer reads the oracle's documentation
- **THEN** it lists every stubbed constant or method with the infrastructure it replaces, and the only entry under `lib/gitlab/ci/config/` is the local-file content fetch
