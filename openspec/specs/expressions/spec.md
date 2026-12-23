# expressions Specification

## Purpose

Defines the CI expression language of `rules:if`, `workflow:rules:if`, `include:rules:if`,
`only:variables` and input rules (`gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/`).
`internal/expr` evaluates it since slice 4; this states the contract and adds the trace.

## Requirements

### Requirement: The language is the pin's
An expression SHALL accept variables (`$NAME`), strings in single or double quotes, `null`, `true` and `false`, `/regexp/` with flags, input references where an input rule allows them, the operators `==`, `!=`, `=~`, `!~`, `!`, `&&` and `||`, and parentheses. `!` SHALL bind tightest, then the comparisons, then `&&`, then `||`.

#### Scenario: Precedence
- **WHEN** `A` is set, `B` and `C` are not, and the expression is `$A || $B && $C`
- **THEN** it is true (fixture `rules/expr-precedence`)

#### Scenario: Parentheses
- **WHEN** the expression is `($A || $B) && $C` with the same variables
- **THEN** it is false (fixture `rules/expr-parentheses`)

### Requirement: Results follow Ruby's truthiness and present?
An unset variable SHALL be null. The result of a whole expression, and the operand of `!`, SHALL be tested with `present?`: null, false, an empty string and a blank string are false. The operands of `&&` and `||` SHALL be tested with Ruby's truthiness: only null and false are false, so an empty string is true there. `==` and `!=` SHALL compare strictly, except that a boolean is compared with a string by its text.

#### Scenario: Empty string
- **WHEN** `A` is set to an empty string
- **THEN** `$A` is false, `$A == ""` is true and `$A == null` is false (fixture `rules/expr-empty-string`)

#### Scenario: Unset variable
- **WHEN** `A` is not set
- **THEN** `$A == null` is true and `$A == ""` is false (fixture `rules/expr-null`)

#### Scenario: Empty string in a conjunction
- **WHEN** `A` is an empty string and `B` is `x`
- **THEN** `$A && $B` is true and `$A || $B` is false (fixture `rules/expr-empty-string-logical`)

#### Scenario: Boolean and string
- **WHEN** `A` is `true`
- **THEN** `$A == true` is true (fixture `rules/expr-boolean-string`)

### Requirement: && and || return an operand and stop early
`&&` and `||` SHALL evaluate the left operand first and the right one only when the left does not decide, as Ruby does; a variable that is not evaluated SHALL be neither read nor recorded.

#### Scenario: Right side not read
- **WHEN** the expression is `$CI_COMMIT_BRANCH || $CI_COMMIT_MESSAGE` and only the branch is known
- **THEN** it is true, and the trace reads `CI_COMMIT_BRANCH` only (golden `simulate-expr-short-circuit`)

### Requirement: Patterns are RE2
`=~` and `!~` SHALL search the text of the left operand with RE2, a null left operand being the empty string. A right operand that is a variable SHALL be compiled when its value has the form `/pattern/flags`; any other string SHALL match when it contains the left operand's text; a null one SHALL make `=~` false and `!~` true. The trace SHALL say when a pattern came from a variable and when the containment rule was used.

#### Scenario: Pattern in a variable
- **WHEN** `P` is `/^v\d/` and the expression is `$CI_COMMIT_TAG =~ $P` for tag `v1`
- **THEN** it is true and the trace shows the pattern read from `P` (fixture `rules/expr-pattern-variable`)

#### Scenario: Not a pattern
- **WHEN** `P` is `main,dev` and the expression is `$CI_COMMIT_BRANCH =~ $P` on `main`
- **THEN** it is true, and the trace says that `P` is not a pattern and was searched as text (fixture `rules/expr-pattern-substring`)

#### Scenario: Null left operand
- **WHEN** `A` is not set
- **THEN** `$A =~ /^$/` is true (fixture `rules/expr-pattern-null-left`)

### Requirement: Limits and errors are GitLab's
An expression of 100 tokens or more, or with a syntax error, SHALL be reported where GitLab reports it, by the entry stage, as `invalid expression syntax`; GitLab's internal reason, such as `Too many tokens!`, SHALL NOT be part of that error. A construct the tool cannot evaluate SHALL be a `TOOL` diagnostic.

#### Scenario: Syntax error in a job rule
- **WHEN** a job has `rules: [{if: $A ==}]`
- **THEN** `check` and `simulate` report GitLab's `invalid expression syntax` error and exit 1 (fixture `rules/expr-syntax-error`)

#### Scenario: Token limit
- **WHEN** the `if` of a rule of the job `refused` has 100 tokens
- **THEN** the message is `jobs:refused:rules:rule if invalid expression syntax`, and an `if` of 99 tokens is accepted (fixtures `rules/expr-token-limit`, `rules/expr-token-limit-accepted`)

#### Scenario: Token limit in the other keywords
- **WHEN** an expression of `workflow:rules:if`, `only:variables` or `except:variables` has 100 tokens
- **THEN** the message ends in the same `invalid expression syntax` (fixtures `workflow-rules/expr-token-limit`, `only-except/variables-token-limit`)

### Requirement: An evaluation records what it read
Every evaluation SHALL yield, besides its value, the variables read in order of first read with their values and origins, and the result of each comparison evaluated, with its position in the expression.

#### Scenario: Two comparisons
- **WHEN** `$A == "x" && $B == "y"` is evaluated with `A` equal to `x` and `B` to `z`
- **THEN** the trace shows the first comparison true, the second false, and both values (golden `simulate-expr-trace`)

### Requirement: Only ASCII white space and null bytes make a string blank
For `present?`, a string SHALL be blank when it holds only ASCII white space and null bytes. A string that holds a Unicode space SHALL be present.

#### Scenario: No-break space
- **WHEN** `A` is one no-break space
- **THEN** `$A` is true and `!$A` is false (fixture `rules/if-nbsp-value`)

#### Scenario: Null byte
- **WHEN** `A` is one null byte
- **THEN** `$A` is false and `!$A` is true (fixture `rules/if-null-byte-value`)
