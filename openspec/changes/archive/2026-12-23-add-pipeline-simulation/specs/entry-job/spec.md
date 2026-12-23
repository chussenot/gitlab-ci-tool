# Spec Delta

## MODIFIED Requirements

### Requirement: rules are checked for structure
`rules` SHALL be a non-empty array of mappings (nested arrays up to 10 levels flattened), with the keys `if`, `changes`, `exists`, `when`, `start_in`, `allow_failure`, `variables`, `needs` and `interruptible`; `when` SHALL be among `on_success`, `on_failure`, `always`, `never`, `manual`, `delayed`, and `start_in` allowed only with `when: delayed` (a duration of at most one week). A job with a `rules` key SHALL lose its implicit `only` and `except`.

#### Scenario: Empty rules
- **WHEN** job `a` has `rules: []`
- **THEN** the message is `jobs:a:rules config can't be blank`

#### Scenario: start_in without delayed
- **WHEN** a rule of job `a` is `{start_in: 1h}`
- **THEN** the message is `jobs:a:rules:rule config contains disallowed keys: start_in`

#### Scenario: Clause shapes
- **WHEN** a rule is written
- **THEN** `allow_failure` and `interruptible` are booleans, `changes` and `exists` take their array and mapping forms, `variables` takes scalar values only and `needs` the `job` type only; anything else is an error of the GitLab view

#### Scenario: Invalid expression
- **WHEN** a rule of job `a` is `{if: '$X =='}`
- **THEN** the message is `jobs:a:rules:rule if invalid expression syntax`

#### Scenario: Regexp clause not checked
- **WHEN** a rule of job `a` has, in `changes` or in `exists`, a `regexp` with a construct outside the subset of the `job-rules` spec
- **THEN** a `TOOL` diagnostic names the `regexp` and the construct, and the result is incomplete

#### Scenario: Rules remove the implicit only
- **WHEN** job `a` has a `rules` key, even `rules: null`
- **THEN** its composed value has no `only`
