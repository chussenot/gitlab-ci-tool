# Spec Delta

## MODIFIED Requirements

### Requirement: Unimplemented keywords and checks produce TOOL diagnostics
A keyword or a check the tool does not implement (such as an Onigmo `regexp`, a CI expression construct it cannot decide, a value on which GitLab raises an exception) SHALL produce one `TOOL` diagnostic naming it at its position and make the result incomplete; the tool SHALL NOT guess its errors or its value.

#### Scenario: Slice-3 keyword in a job
- **WHEN** job `a` has `release: x` and `stage: 1`
- **THEN** a `TOOL` diagnostic names `release`, `jobs:a:stage config should be a string` is reported as certain, and the result is incomplete

#### Scenario: Rule condition
- **WHEN** a rule has `if: '$X =~ /\C/'`
- **THEN** a `TOOL` diagnostic says the expression construct is not checked, and the result is incomplete

### Requirement: A skipped check makes only the diagnostics it gates uncertain
A `KEY` diagnostic SHALL be marked not certain when a skipped check belongs to the `:new` validation of one of its node's ancestors, or when the `:composed` validation producing it reads the skipped value; other `KEY` diagnostics SHALL stay certain.

#### Scenario: Skipped check in the job's own validation
- **WHEN** job `a` has `release: {tag_name: v, description: d, released_at: 1, assets: {foo: 1}}`
- **THEN** a `TOOL` diagnostic names `released_at`, on which GitLab raises, and the errors of `assets` are reported as not certain
