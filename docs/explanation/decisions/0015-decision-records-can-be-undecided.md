---
title: "ADR-0015: A decision record can be undecided, gives its reasons, and names shadowed variables"
description: "Additions to the Decision record that pipeline simulation needs: undecided and failed outcomes, a reason per clause, and the sources a variable shadowed."
audience: contributors
---

# ADR-0015: A decision record can be undecided, gives its reasons, and names shadowed variables

- Status: accepted (2026-12-22, owner: with three-valued results; amended 2026-12-22)
- Date: 2026-12-22
- Extends: [ADR-0003](0003-provenance-carrying-value-tree.md), [provenance.md §5](../provenance.md#5-decision-records)

## Context

Rule evaluation produces a `Decision`, not a value: the subject, the outcome, the rule that
matched, a trace of each clause and the variables it read. The type is defined
(`internal/prov/decision.go`) and nothing builds or reads one yet: `include:rules` (slice 4)
returns the matching rule's index, its `when`, and an error for a clause it does not
evaluate. Slice 5 simulates a pipeline against an explicit context file and must say why
each job is created or not. The record as defined cannot say four things:

1. **"The context does not say."** The tool never guesses, so a rule that reads a fact missing
   from the context has no result. `Outcome` has no such value, and `ClauseTrace.Result` is a
   boolean.
2. **"GitLab fails here."** A `changes:compare_to` naming a ref that does not exist raises an
   error in GitLab while the rule is evaluated. That is neither inclusion nor exclusion.
3. **Why a clause is true without a match.** `changes` is true when GitLab has no diff, and
   beyond 50 000 comparisons. An empty `Files` with `Result: true` looks like a bug.
4. **Which definitions a variable hid.** `VarRead` names one source. The criterion for the
   variable work (bead `gct-lup`) is that a variable names the source that won *and those it
   shadowed*. Variables from the context file have no position in a document, so derivations
   cannot carry this.

The provenance model is binding, so these additions need a decision.

## Decision

Accepted by the owner on 2026-12-22, in the form the slice review recommended: the record
gains fields, and the two booleans that could not say "not known" become three-valued.

- `Decision.Outcome` gains `undecided` and `failed`. Both leave `Matched` nil, and the last
  clause traced is the one that caused them.
- `Decision.Default` (boolean) says that nothing was written to decide: no `rules`, no
  `workflow:rules`, or the default `only`.
- `ClauseTrace.Result` is `true`, `false` or `undecided`. It was a boolean; an undecided
  clause now has no result that could be read by mistake.
- `ClauseTrace.Reason` (string) explains a result that the variables and files do not: no diff,
  empty diff, comparison limit, the missing fact, or GitLab's error message.
- `VarRead.State` is `defined`, `undefined` or `unknown`. It replaces the boolean `Defined`:
  `unknown` is a variable GitLab sets and the context does not give, `undefined` is certain.
- `VarRead.Shadowed` lists the definitions that lost, highest precedence first, each with its
  source label, and its derivation when it is written in the configuration.

Both three-valued types have "not known" as their zero value, so a result nobody set reads
as undecided, never as false.

No operation is added to the derivation graph, no stage changes, and the value tree does not
change. Three-valued describes what a record can hold, not how rules are evaluated: the
first clause that reads a missing fact still ends the decision (design D4 of the OpenSpec
change `add-pipeline-simulation`).

## Alternatives considered

1. **A separate record type for simulation.** `internal/prov` stays as it is, but
   `include:rules`, which also gains the undecided state, would need both types, and the
   output two shapes for one question. Rejected.
2. **A flag beside each boolean** (`ClauseTrace.Undecided` next to `Result`, `VarRead.Unknown`
   next to `Defined`), the form first proposed: it adds fields and changes none. It costs one
   rule that nothing enforces: read the flag before the boolean. A reader that forgets it
   takes an undecided clause for one that did not match, and reports a job as certainly
   created or certainly absent: the silent wrong answer this tool exists to prevent. The two
   booleans had no reader or writer yet, so changing their type cost nothing at the time and
   would have cost more with every user added later. Rejected by the owner, on the slice
   review's recommendation.
3. **Give context variables derivations** (a new terminal operation `context`, and `override`
   in the simulate stage). Then `explain` could follow a variable like a value. It adds an
   operation without a position and extends the graph beyond the engine's result, for a
   question the list above answers. Rejected for now.
4. **Report missing facts only as diagnostics.** The record of the job would then show nothing,
   and `explain --why-not` could not answer from it. Rejected.

## Consequences

- `simulate`, `explain --why-not` and the include graph show one kind of record.
- A clause's result cannot be used as a boolean, so a reader meets the undecided state
  where it reads the result. A test over every simulated fixture checks that an undecided
  clause is always the last.
- `internal/prov/decision.go` and [provenance.md §5](../provenance.md#5-decision-records)
  hold the record as decided here, and the `provenance` delta of the OpenSpec change
  `add-pipeline-simulation` states it as requirements. The beads that write these fields
  (`gct-lup`, `gct-8pl`, `gct-q5k`, `gct-dqc`) build on them.

## Amendment 2026-12-22: the trace of an `if` lists its comparisons (accepted, owner)

Found while the expression evaluator was built (`gct-8pl`, decision `gct-b43.2`). The record
as accepted says which variables an `if` read and what the clause came to, but not which
comparison of a compound expression was false. For `$A == "x" && $B == "y"` that is the
reader's question, and the evaluator already knows the answer.

- `ClauseTrace.Comparisons` lists the comparisons (`==`, `!=`, `=~`, `!~`) an expression
  evaluated, in order of evaluation. One that `&&` or `||` skipped is not listed.
- Each `Comparison` gives the operator, its byte offset in the expression, both operands,
  whether the right operand of `=~` or `!~` was a string searched as text and not a pattern,
  and the result.
- An `Operand` gives its kind (`nil`, `string`, `bool`, `regexp` or `number`), its value as
  read, and the variable it was read from, if any. A pattern that comes from a variable is
  the string that was read, with the variable's name.
- A comparison is listed only once evaluated, so its result is a boolean. The three-valued
  rule above is for results that may not exist: an expression that reads a missing fact
  stops there, and the comparison that needed it is not listed.
- Operand values are as read, like `VarRead.Value`: whatever renders a record masks them.

The alternative was to leave the record as accepted: `explain --why-not` would show the
clause's text, the variables read and the clause's result, and leave the reader to work out
which half failed. Rejected, because that is the question the record exists to answer.

The amendment adds one field and two plain types. No operation, stage or existing field
changes. `internal/rules` returned these comparisons in a list beside its decision until
now; that list is removed, and the clause trace is the only place.
