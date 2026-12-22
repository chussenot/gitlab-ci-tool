# Spec Delta

## Purpose

States what a decision record holds. It depends on
[ADR-0015](../../../../../docs/explanation/decisions/0015-decision-records-can-be-undecided.md),
which is proposed: if the owner decides otherwise, this delta changes with it.

## ADDED Requirements

### Requirement: A decision can be undecided or failed
A decision record SHALL have one of the outcomes `included`, `excluded`, `when:<value>`, `undecided` (a fact is missing or a feature is not implemented) or `failed` (GitLab raises an error while evaluating it). An undecided or failed decision SHALL end with the clause that caused it, and SHALL have no matched rule.

#### Scenario: Undecided record
- **WHEN** a rule's `changes` needs a diff the context does not give
- **THEN** the record's outcome is `undecided` and its last clause names `changed_paths`

### Requirement: A clause says why when the result alone does not
A clause's trace SHALL give a reason when its result does not follow from the variables and files listed: no diff information, an empty diff, the comparison limit, a missing fact, or GitLab's error.

#### Scenario: No diff
- **WHEN** `changes` is true because GitLab has no diff
- **THEN** the clause's reason says so and its list of files is empty

### Requirement: A decision made without a rule says so
A job with neither `rules` nor policies, a job under the default `only`, and a pipeline without `workflow:rules` SHALL each have a record that says that no rule was written and which default applied.

#### Scenario: No rules
- **WHEN** a job has no `rules`, `only` or `except` and `workflow` has `rules`
- **THEN** its record is `when:on_success`, with no clause, marked as the default
