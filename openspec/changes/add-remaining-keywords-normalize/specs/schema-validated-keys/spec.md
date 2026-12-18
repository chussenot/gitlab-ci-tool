# Spec Delta

## Purpose

Defines what the tool reports for the keys GitLab checks against a JSON schema with
`json_schemer` (`app/validators/json_schema_validator.rb`, schemas in the GitLab repository):
a job's `run`, the `docker` and `kubernetes` options of `image` and `services`
(`executor_opts`), and `environment:kubernetes:managed_resources` and `:dashboard`. How the
tool checks them (a JSON Schema library, a hand port of the schemas, or a comparison by
category) is decided by the ADR of bead `gct-zu8`; this spec fixes only the behaviour that any
of those mechanisms must show, and the parts the ADR may still change are marked as such.

## ADDED Requirements

### Requirement: The schema keys are checked once the ADR is taken
Until the ADR of `gct-zu8` is accepted, each schema key SHALL keep its slice-2 `TOOL` diagnostic. Once it is accepted, the tool SHALL check `run`, `image:docker`, `image:kubernetes`, `services[]:docker`, `services[]:kubernetes`, `environment:kubernetes:managed_resources` and `environment:kubernetes:dashboard` against the schemas of the pinned GitLab, and the slice-2 `TOOL` diagnostics for them SHALL go. A schema key the chosen mechanism cannot check SHALL stay a `TOOL` diagnostic.

#### Scenario: Before the decision
- **WHEN** job `job` has `run: [{name: a}]` and the ADR is not accepted
- **THEN** a `TOOL` diagnostic names `run`, and `check` exits 2

### Requirement: A valid value is accepted whatever the mechanism
A value the schema accepts SHALL produce no diagnostic, and the composed value SHALL be GitLab's (`executor_opts` holding `docker` and `kubernetes` without null members; `run` as written).

#### Scenario: Valid docker options
- **WHEN** job `job` has `image: {name: ruby, docker: {platform: linux/amd64, user: dave}}`
- **THEN** stage 6 reports nothing for `image`, and the composed `image` equals GitLab's

### Requirement: An invalid value gives GitLab's messages, or their category if the ADR says so
For a value the schema rejects, the GitLab view SHALL hold GitLab's message list for that key, in order: one message per `json_schemer` error, prefixed with the location and the humanised attribute (`run`, `executor opts`, `managed resources`, `dashboard`), lowercased as the entry framework does. The ADR MAY replace this, per key, by the category comparison below, and in no other way.

#### Scenario: Missing step property
- **WHEN** job `job` has `run: [{name: a}]`
- **THEN** the GitLab view holds `jobs:job run object at `/0` is missing required properties: step`, or, under the category policy, one schema error on `jobs:job:run`

#### Scenario: Disallowed kubernetes option
- **WHEN** a service of job `job` has `kubernetes: {opt: 1}`
- **THEN** the GitLab view holds ``jobs:job:services:service executor opts object property at `/kubernetes/opt` is a disallowed additional property``, or, under the category policy, one schema error on that service

### Requirement: A key compared by category reports one schema error
For a key the ADR assigns to comparison by category, the tool SHALL report one diagnostic flagged as a schema error at the key, and the compat runner SHALL compare its cases under a `category` policy registered for that key in the fixture format.

#### Scenario: Category policy
- **WHEN** the ADR assigns `environment:kubernetes:dashboard` to category comparison and its value is invalid
- **THEN** the tool reports one schema error on it, and the case passes when GitLab's recording also reports an error for that key

### Requirement: Schema checks keep the framework's order and gating
A schema error SHALL be reported where GitLab's validator runs: after the entry's other `:new` validations declared before it, and not at all when an ancestor is invalid at `:new`. The size limit of the kubernetes schemas (`is too large. Maximum size allowed is 64 KB`) SHALL be checked before the schema.

#### Scenario: Gated by an unclassifiable job
- **WHEN** job `a` is `{stage: x}` and job `job` has an invalid `run`
- **THEN** the GitLab view holds only `jobs a config should implement the script:, run:, or trigger: keyword`
