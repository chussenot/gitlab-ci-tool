# Spec Delta

## Purpose

States what a decision record holds, as
[ADR-0015](../../../../../docs/explanation/decisions/0015-decision-records-can-be-undecided.md)
decides it (accepted on 2026-12-22, with three-valued results, and amended the same day to
list the comparisons of an expression).

## ADDED Requirements

### Requirement: A decision can be undecided or failed
A decision record SHALL have one of the outcomes `included`, `excluded`, `when:<value>`, `undecided` (a fact is missing or a feature is not implemented) or `failed` (GitLab raises an error while evaluating a job's rules or an include's; for `workflow:rules`, where GitLab filters the pipeline instead, the outcome is `excluded`). An undecided or failed decision SHALL end with the clause that caused it, and SHALL have no matched rule.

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

### Requirement: A clause result and a variable state can be not known
A clause's trace SHALL give its result as `true`, `false` or `undecided`, and a variable read SHALL give its state as `defined`, `undefined` or `unknown`, where `unknown` is a variable GitLab sets that the context does not give. A result or a state that nothing set SHALL read as not known, never as `false` or `undefined`.

#### Scenario: Missing predefined variable
- **WHEN** an `if` reads `$CI_COMMIT_MESSAGE`, and the context has a `pipeline` but not that variable
- **THEN** the clause's result is `undecided` and the variable's state is `unknown`

#### Scenario: Variable that does not exist
- **WHEN** an `if` reads `$DEPLOY`, which nothing defines
- **THEN** the variable's state is `undefined` and the clause's result is `true` or `false`

### Requirement: The trace of an expression lists its comparisons
A clause that evaluates an expression SHALL list, in order of evaluation, each comparison it evaluated: the operator, its position in the expression, both operands with the variable each was read from, and the result. A comparison that `&&` or `||` skipped SHALL NOT be listed. An operand's value SHALL be masked wherever a variable's value is.

#### Scenario: Which half was false
- **WHEN** `$A == "x" && $B == "y"` is evaluated with `A` set to `x` and `B` set to `z`
- **THEN** the clause's trace lists the first comparison as true and the second as false, each with both values (golden `simulate-expr-trace`)
