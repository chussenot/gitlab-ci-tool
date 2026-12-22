# schema-validated-keys Specification

## Purpose

Defines what the tool reports for the keys GitLab checks against a JSON schema with
`json_schemer` (`app/validators/json_schema_validator.rb`, schemas in the GitLab repository):
a job's `run`, the `docker` and `kubernetes` options of `image` and `services`
(`executor_opts`), and `environment:kubernetes:managed_resources` and `:dashboard`. ADR-0012
(accepted, option 1, decided by bead `gct-zu8`) fixes the mechanism: the four schema files of the
pin are vendored verbatim and the subset of `json_schemer` 2.4.0 they use is ported, so the
GitLab view is byte-exact, order and duplicates included.

## Requirements

### Requirement: The schema keys are checked by a json_schemer port over the vendored schemas
The tool SHALL check `run`, `image:docker`, `image:kubernetes`, `services[]:docker`, `services[]:kubernetes`, `environment:kubernetes:managed_resources` and `environment:kubernetes:dashboard` against the schema files of the pinned GitLab, vendored verbatim with their upstream path and the pinned commit, and the slice-2 `TOOL` diagnostics for these keys SHALL go.

#### Scenario: Run is checked
- **WHEN** job `job` has `run: [{name: a, script: echo}]`
- **THEN** no diagnostic names `run`, and `check` exits 0

### Requirement: The port is json_schemer's subset and refuses the rest
The checker SHALL be a port of `json_schemer` 2.4.0 (keyword evaluation order, `classic` error flattening, message templates) carrying the library's MIT notice. Loading a schema that uses a keyword the port does not implement SHALL fail, in a test, rather than be approximated, and a value the port cannot convert as GitLab's JSON round trip does SHALL stay a `TOOL` diagnostic.

#### Scenario: Unported keyword
- **WHEN** a vendored schema is changed to use `enum`, which the port does not implement
- **THEN** loading it returns an error naming `enum`, and the schema test fails

### Requirement: A valid value is accepted
A value the schema accepts SHALL produce no diagnostic, and the composed value SHALL be GitLab's (`executor_opts` holding `docker` and `kubernetes` without null members; `run` as written).

#### Scenario: Valid docker options
- **WHEN** job `job` has `image: {name: ruby, docker: {platform: linux/amd64, user: dave}}`
- **THEN** stage 6 reports nothing for `image`, and the composed `image` equals GitLab's

### Requirement: An invalid value gives GitLab's messages
For a value the schema rejects, the GitLab view SHALL hold GitLab's message list for that key, in order and with duplicates: one message per `json_schemer` `classic` error, prefixed with the location and the humanised attribute (`run`, `executor opts`, `managed resources`, `dashboard`), lowercased as the entry framework does.

#### Scenario: Missing step property
- **WHEN** job `job` has `run: [{name: a}]`
- **THEN** the GitLab view holds ``jobs:job run object at `/0` is missing required properties: step``, then the same for `func` and for `script`

#### Scenario: Disallowed kubernetes option
- **WHEN** a service of job `job` has `kubernetes: {opt: 1}`
- **THEN** the GitLab view holds ``jobs:job:services:service executor opts object property at `/kubernetes/opt` is a disallowed additional property``

### Requirement: Schema checks keep the framework's order and gating
A schema error SHALL be reported where GitLab's validator runs: after the entry's other `:new` validations declared before it, and not at all when an ancestor is invalid at `:new`. The size limit of the kubernetes schemas (`is too large. Maximum size allowed is 64 KB`) SHALL be checked before the schema.

#### Scenario: Gated by an unclassifiable job
- **WHEN** job `a` is `{stage: x}` and job `job` has an invalid `run`
- **THEN** the GitLab view holds only `jobs a config should implement the script:, run:, or trigger: keyword`

#### Scenario: Dashboard over the size limit
- **WHEN** job `job` has `environment: {name: e, kubernetes: {agent: a, dashboard: {namespace: <70 000 characters>}}}`
- **THEN** the GitLab view holds `jobs:job:environment:kubernetes dashboard is too large. maximum size allowed is 64 kb` and no schema message
