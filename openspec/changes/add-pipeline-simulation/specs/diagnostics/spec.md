# Spec Delta

## ADDED Requirements

### Requirement: Simulation errors have RUL codes
Each condition GitLab reports while evaluating rules or seeding jobs SHALL have its own `RUL` code, stage `simulate`, with GitLab's exact message: a rule that cannot be parsed, a missing need, a need on a job whose rules could not be parsed, too many needs, a variable expansion error, and a null byte in a variable. A pipeline or job left out by rules SHALL NOT be a diagnostic.

#### Scenario: Missing need
- **WHEN** a created job needs a job that is not created
- **THEN** the GitLab view holds one `RUL` error with GitLab's message, at the position of the need, with the decision that dropped the other job as related information (golden `simulate-needs-missing`)

### Requirement: A fact the context does not give has its own code
A decision left undecided because the context lacks a fact SHALL be reported with one `RUL` warning of the extended view, marked *incomplete*, naming each missing fact once, what read it, and the context field that gives it. It SHALL be distinct from `TOOL001`, which means that the tool lacks the feature.

#### Scenario: One fact, two jobs
- **WHEN** two jobs read `$CI_COMMIT_MESSAGE` and the context does not give it
- **THEN** one diagnostic names `CI_COMMIT_MESSAGE` and both positions, and the result is incomplete (golden `simulate-undecided-two-jobs`)
