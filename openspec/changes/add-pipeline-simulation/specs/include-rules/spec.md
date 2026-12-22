# Spec Delta

## MODIFIED Requirements

### Requirement: changes is true without diff information
`changes` SHALL be true when GitLab has no diff information, and otherwise SHALL match its globs against the context's changed paths with the same `File.fnmatch?` flags. Without a `pipeline` in the context, absent changed paths mean no diff; with one, the `evaluation-context` spec says whether they mean "no diff" or "not known", and "not known" SHALL leave the include undecided. `compare_to` SHALL be read from the context's `diffs` and `regexp` evaluated as the `job-rules` spec says.

#### Scenario: No diff information
- **WHEN** no context gives changed paths and a rule has `changes: [src/**/*]`
- **THEN** the rule matches (fixture `include-forms/rules-changes-no-diff`)

#### Scenario: compare_to given
- **WHEN** a rule has `changes: {paths: [a], compare_to: main}` and the context gives `"diffs": {"main": ["a"]}`
- **THEN** the rule matches (golden `includes-compare-to`)

#### Scenario: compare_to
- **WHEN** the context does not list `main` in `diffs`
- **THEN** a diagnostic names `diffs["main"]` and the result is incomplete
