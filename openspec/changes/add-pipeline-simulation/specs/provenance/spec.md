# Spec Delta

## Purpose

States what a decision record holds, as
[ADR-0015](../../../../../docs/explanation/decisions/0015-decision-records-can-be-undecided.md)
decides it (accepted on 2026-12-22, with three-valued results, and amended the same day to
list the comparisons of an expression), and where the pipeline inputs of a context file are
written.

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

### Requirement: A pipeline input is a parse of the context file
Each value, key and collection of the `inputs` a context file gives SHALL have a `parse` derivation of stage `loaded`, positioned in that file. The root document SHALL be the first document of a run; a context file that gives pipeline inputs SHALL be the second, before the included ones, and no include edge leads to it.

#### Scenario: Pipeline input of a context file
- **WHEN** the context file `ctx.json` gives the input `image` on line 4 and a job has `image: $[[ inputs.image ]]`
- **THEN** the job's `image` is an `interpolate` over two `parse` derivations, the template's and the input's, the latter at the value's line and column in `ctx.json`

#### Scenario: Context file with inputs
- **WHEN** `ctx.json` gives `inputs` and `.gitlab-ci.yml` includes `ci/a.yml`
- **THEN** the documents are, in order, `.gitlab-ci.yml` (`root`), `ctx.json` (`inline`) and `ci/a.yml` (`local`)

## MODIFIED Requirements

### Requirement: Documents and include edges record why a file is in the configuration
Each loaded document SHALL record its kind (`root`, `local`, `project`, `remote`, `template` or `component`; `inline` for a context file that gives pipeline inputs), its location as GitLab names it, its display path and the sha256 of its bytes. Each include SHALL record the including document, the position of the include item and its index in the include list.

#### Scenario: Include chain of a value
- **WHEN** a value is written in `templates/base.yml`, included by `templates/language.yml`, included by `.gitlab-ci.yml`
- **THEN** walking the include edges from its document yields `templates/base.yml` ← `templates/language.yml` (include[0]) ← `.gitlab-ci.yml` (include[0])
