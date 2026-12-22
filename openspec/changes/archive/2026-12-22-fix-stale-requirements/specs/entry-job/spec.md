# Spec Delta

## MODIFIED Requirements

### Requirement: Bridge is checked for structure
A `Bridge` SHALL allow only `trigger`, `parallel` and the processable keys, and SHALL accept `when` among `on_success`, `on_failure`, `always`, `manual` and `allow_failure` only as a boolean. The content of `trigger` SHALL be checked as the `entry-trigger` capability says.

#### Scenario: Bridge with job-only values
- **WHEN** bridge `b` has `trigger: p`, `when: delayed` and `allow_failure: {exit_codes: 1}`
- **THEN** the messages are `jobs:b when should be one of: on_success, on_failure, always, manual`, `jobs:b allow failure should be a boolean value`, then `jobs:b config should contain either a trigger or a needs:pipeline`

#### Scenario: Unknown key in trigger
- **WHEN** bridge `a` has `trigger: {project: g/p, foo: 1}`
- **THEN** the message is `jobs:a:trigger config contains unknown keys: foo`

### Requirement: needs is checked for structure
`needs` SHALL be an array or a non-empty mapping. Each need SHALL be classified by GitLab's strategies in order (job name string; job mapping; cross-pipeline mapping; EE bridge need; EE cross-project need; otherwise `has an unsupported type`), with their keys and types checked. A need's `parallel` SHALL be checked as the `entry-parallel` capability says. Whether needed jobs exist SHALL NOT be checked here (stage 8).

#### Scenario: Empty mapping
- **WHEN** job `a` has `needs: {}`
- **THEN** the message is `jobs:a:needs config can not be an empty hash`

#### Scenario: Unknown key in a need
- **WHEN** job `a` has `needs: [{job: b, foo: 1}]`
- **THEN** the message is `jobs:a:needs:need config contains unknown keys: foo`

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
- **WHEN** a rule of job `a` has a `regexp` in `changes` or in `exists`
- **THEN** a `TOOL` diagnostic names the `regexp`, and the result is incomplete

#### Scenario: Rules remove the implicit only
- **WHEN** job `a` has a `rules` key, even `rules: null`
- **THEN** its composed value has no `only`

### Requirement: only and except are checked for structure
`only` and `except` SHALL accept an array of strings or `/regexp/` refs (RE2), or a non-empty mapping with `refs`, `kubernetes` (`active` only), `variables` and `changes`; any other shape SHALL give `<location> has to be either an array of conditions or a hash`, in original case. The syntax of each `variables` expression SHALL be checked. The value SHALL be the default merged deeply with the given policy.

#### Scenario: Unknown kubernetes value
- **WHEN** job `a` has `only: {kubernetes: bogus}`
- **THEN** the message is `jobs:a:only kubernetes unknown value: bogus`

#### Scenario: Changes keep the default refs
- **WHEN** job `a` has `only: {changes: [a]}`
- **THEN** its composed `only` is `{refs: [branches, tags], changes: [a]}`

#### Scenario: Invalid variables expression
- **WHEN** job `a` has `only: {variables: ['$X ==']}`
- **THEN** the message is `jobs:a:only variables invalid expression syntax`

## REMOVED Requirements

### Requirement: Rule clauses are checked except their expressions and regexps
**Reason**: the syntax of a rule's `if` is checked; only a `regexp`, and an expression construct the tool cannot decide, are not.
**Migration**: its true part is in "rules are checked for structure".
