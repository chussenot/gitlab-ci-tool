# Spec Delta

## ADDED Requirements

### Requirement: Simulation errors have RUL codes
Each condition GitLab reports while evaluating rules or seeding jobs SHALL have its own `RUL` code, stage `simulate`, with GitLab's exact message: a rule that cannot be parsed, a missing need, a need on a job whose rules could not be parsed, too many needs, a variable expansion error, and a null byte in a variable. A pipeline or job left out by rules SHALL NOT be a diagnostic.

#### Scenario: Missing need
- **WHEN** a created job needs a job that is not created
- **THEN** the GitLab view holds one `RUL` error with GitLab's message, at the position of the need, with the decision that dropped the other job as related information (golden `simulate-needs-missing`)

### Requirement: A simulation error without a known GitLab text says so
GitLab shows one text for all the errors of a pipeline. When the plan does not know that text (its `message` is null; `simulation` spec), the diagnostic of a certain simulation error SHALL have a null `gitlab_message`, while `reported` and `certain` SHALL stay true; its own message SHALL be the error's.

#### Scenario: Certain error beside an undecided job
- **WHEN** a created job needs a job that is not created, and another job is undecided
- **THEN** the diagnostic has the text of the missing need, `gitlab_message` null, and `reported` and `certain` true (golden `simulate-errors-beside-undecided-json`)

### Requirement: A fact the context does not give has its own code
A decision left undecided because the context lacks a fact SHALL be reported with one `RUL` warning of the extended view, marked *incomplete*, naming each missing fact once, what read it, and the context field that gives it. It SHALL be distinct from `TOOL001`, which means that the tool lacks the feature.

#### Scenario: One fact, two jobs
- **WHEN** two jobs read `$CI_COMMIT_MESSAGE` and the context does not give it
- **THEN** one diagnostic names `CI_COMMIT_MESSAGE` and both positions, and the result is incomplete (golden `simulate-undecided-two-jobs`)
