# Spec Delta

## MODIFIED Requirements

### Requirement: changes is true without diff information
`changes` SHALL be true when the context gives no changed paths, and otherwise SHALL match its globs against the context's changed paths with the same `File.fnmatch?` flags. `changes:compare_to` with a ref whose diff the context does not give SHALL give a `TOOL` and make the result incomplete.

#### Scenario: No diff information
- **WHEN** no context gives changed paths and a rule has `changes: [src/**/*]`
- **THEN** the rule matches (fixture `include-forms/rules-changes-no-diff`)

#### Scenario: compare_to
- **WHEN** a rule has `changes: {paths: [a], compare_to: main}` and no context is given
- **THEN** a `TOOL` diagnostic says the include is neither kept nor dropped, and the result is incomplete
