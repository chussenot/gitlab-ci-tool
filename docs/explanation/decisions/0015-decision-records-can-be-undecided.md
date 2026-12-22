---
title: "ADR-0015: A decision record can be undecided, gives its reasons, and names shadowed variables"
description: "Additions to the Decision record that pipeline simulation needs: undecided and failed outcomes, a reason per clause, and the sources a variable shadowed."
audience: contributors
---

# ADR-0015: A decision record can be undecided, gives its reasons, and names shadowed variables

- Status: proposed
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

Proposed: add to the record, and change nothing that exists.

- `Decision.Outcome` gains `undecided` and `failed`. Both leave `Matched` nil, and the last
  clause traced is the one that caused them.
- `Decision.Default` (boolean) says that nothing was written to decide: no `rules`, no
  `workflow:rules`, or the default `only`.
- `ClauseTrace.Undecided` (boolean) says that the clause has no result; `Result` is then false
  and must not be read.
- `ClauseTrace.Reason` (string) explains a result that the variables and files do not: no diff,
  empty diff, comparison limit, the missing fact, or GitLab's error message.
- `VarRead.Unknown` (boolean) says that the variable is one GitLab sets and the context does not
  give, as opposed to `Defined: false`, which is certain.
- `VarRead.Shadowed` lists the definitions that lost, highest precedence first, each with its
  source label, and its derivation when it is written in the configuration.

No operation is added to the derivation graph, no stage changes, and the value tree does not
change.

The slice review (2026-12-22) recommends alternative 2 below for the two pairs of booleans
(`Result` with `Undecided`, `Defined` with `Unknown`). The other additions are the same in
both forms. The owner chooses.

## Alternatives considered

1. **A separate record type for simulation.** `internal/prov` stays as it is, but
   `include:rules`, which also gains the undecided state, would need both types, and the
   output two shapes for one question. Rejected.
2. **Replace `Result bool` by a three-valued type** (true, false, undecided), and
   `Defined bool` likewise (defined, not defined, unknown). The record then cannot hold a
   result that must not be read. It changes two fields, which no code builds or reads today,
   so it costs nothing now and more with every user added later. The additive form costs one
   rule that nothing enforces: read `Undecided` before `Result`, and `Unknown` before
   `Defined`. A reader that forgets it takes an undecided clause for one that did not match,
   and reports a job as certainly created or certainly absent: the silent wrong answer this
   tool exists to prevent. Recommended by the slice review.
3. **Give context variables derivations** (a new terminal operation `context`, and `override`
   in the simulate stage). Then `explain` could follow a variable like a value. It adds an
   operation without a position and extends the graph beyond the engine's result, for a
   question the list above answers. Rejected for now.
4. **Report missing facts only as diagnostics.** The record of the job would then show nothing,
   and `explain --why-not` could not answer from it. Rejected.

## Consequences

- `simulate`, `explain --why-not` and the include graph show one kind of record.
- Whoever reads a clause's `Result` must read `Undecided` first; a test over every simulated
  fixture checks that an undecided clause is always the last.
- [provenance.md §5](../provenance.md#5-decision-records) is updated when the code lands.
- If this is refused, the `provenance` delta of the OpenSpec change `add-pipeline-simulation`
  changes, and so do the beads that write these fields (`gct-lup`, `gct-q5k`, `gct-dqc`). The
  rest of the change does not depend on it.
