# Spec Delta

## Purpose

Defines the recorded injection file and stage 5b. The merge is the tool's own rule for that
file; it is not verified against GitLab EE.

## ADDED Requirements

### Requirement: The injection file is strict
`--injections FILE` SHALL read JSON with schema `gitlab-ci-tool/injections/v1` and a list `injections` of objects with `kind` (`required_template` or `execution_policy`), `source`, `merge` (`over` or `under`) and `content` (one YAML mapping), all required. A wrong file SHALL be a usage error (exit 3) naming the field.

#### Scenario: Unknown merge
- **WHEN** an injection has `"merge": "replace"`
- **THEN** the tool names `injections[0].merge` and exits 3

### Requirement: Content the tool cannot expand is refused
Content with `include`, a `spec:` header, a job with `extends` or a `!reference` SHALL be a usage error (exit 3) naming `injections[<i>].content`.

#### Scenario: Include in injected content
- **WHEN** an injection's content holds `include:`
- **THEN** the tool exits 3 and names `injections[0].content`

### Requirement: Injections merge by the file's rule
Stage 5b SHALL apply the injections in file order: mappings merge recursively, project keys first; otherwise `over` takes the injected value and `under` keeps the project's. A changed `stages` list SHALL be wrapped in `.pre` and `.post`.

#### Scenario: Over and under
- **WHEN** the project and an injection both set `image`
- **THEN** `over` gives the injected image and `under` the project's

### Requirement: Injected values say where they came from
Every value an injection adds or puts in place of another SHALL carry a `policy-inject` derivation, without a position, naming the kind and source; a replaced value SHALL be an `override` with cause `policy-inject`.

#### Scenario: Explain an injected value
- **WHEN** `explain` runs on an injected value
- **THEN** it shows `policy-inject` and the source label (golden `explain-injected`)

### Requirement: The tool states what happened to injections
Without `--injections`, `check`, `simulate`, `explain --why-not` and `dump --stage injected` SHALL report `TOOL003` saying they were not applied. With it, commands SHALL report `TOOL003` saying they were applied as the file says, not checked against GitLab. It SHALL NOT change the exit code.

#### Scenario: No file
- **WHEN** `check` runs on a valid configuration without `--injections`
- **THEN** it reports `TOOL003` and exits 0
