---
title: "ADR-0003: A single immutable, provenance-carrying value tree is the core data model"
description: "A single immutable, provenance-carrying value tree is the core data model."
audience: contributors
---

# ADR-0003: A single immutable, provenance-carrying value tree is the core data model

- Status: accepted (2026-12-22, owner)
- Date: 2026-12-17

## Context

Every GitLab stage is a whole-document transformation of the same kind of data: nested
maps, sequences and scalars (Ruby hashes with symbol keys). Our stages must do the same
transformations *and* record, per value, where it came from and what happened to it
([provenance.md](../provenance.md)).

Options for the internal representation:

- reuse the YAML library's AST (`yaml.Node`) throughout;
- decode into typed Go structs per keyword (`type Job struct { Image *Image; ... }`) early;
- define our own generic value tree with provenance, and derive typed views only where
  needed.

## Decision

The engine's lingua franca is `tree.Node`: an immutable, ordered, generic value tree whose
nodes each carry a `*Derivation` (provenance) and, for keys, their own position. All stages
up to and including logical validation consume and produce `tree.Node`. Typed views
(for example `model.Job`) are *projections* computed from the tree for consumers that want
them (rule evaluation, the CLI), never the source of truth.

Properties:

1. **Immutable with structural sharing**: unchanged subtrees are shared between stage
   outputs, so keeping every stage's snapshot (`dump --after=<stage>`) is cheap.
2. **Ordered maps** (slice of entries plus an index), because Ruby hash order is
   observable in GitLab's output and merge semantics.
3. **Keys are strings plus position.** GitLab symbolises keys after loading
   (`deep_symbolize_keys`), so non-string YAML keys (`1:`, `true:`, `on:`) are converted
   exactly as Ruby's `to_sym` on the Psych-resolved key would do. That behaviour is
   recorded by the YAML layer (ADR-0004).
4. **Transient kinds** `Reference` (unresolved `!reference`) and `Template` (string with
   `$[[ ]]`) exist only before their resolving stage. A validator asserts that no
   transient node survives its stage.

## Amendment 2026-12-23: `inject` is allowed at stage `included` (accepted, owner)

**Accepted by the owner on 2026-12-23** (bead `gct-qd8t`). The [Decision](#decision) has every
node carry a derivation; the stages that may emit each operation are listed in
[provenance.md](../provenance.md#3-operations) and checked by `Derivation().Check()`.

What changes: the operation `inject` is allowed at stage `included`, as well as at `merged`,
`composed` and `normalized`.

Why: GitLab adds the keys `project` and `ref` of a project include's metadata, and the ref
`HEAD` when none is written, at the include stage. `inject` at `included` is the truthful
derivation there, and the rule table rejected it.

What does not change: the operations, the meaning of `inject` (terminal, no position), the
stage order, the value tree, and every output of the tool.

## Alternatives considered

1. **`yaml.Node` everywhere**: carries positions, but is mutable, has no derivation
   history, represents aliases and merge keys syntactically (which every stage would then
   have to handle), and ties the engine to one YAML library. Rejected.
2. **Typed structs early**: idiomatic Go, but GitLab validates *after* composing
   includes, `extends` and `!reference`. Before that, configuration is untyped and
   frequently invalid in ways that typed decoding would reject with the wrong error, in the
   wrong place, at the wrong time. Typed structs also make exact error parity with the
   `Entry` tree hard. Rejected as the core model; kept as projections.

## Consequences

- One merge implementation (`tree.DeepMerge`, ActiveSupport semantics plus provenance)
  serves includes and `extends` (see the correction below for `default:`).
- The keyword schema operates on `tree.Node`, which keeps validation messages aligned with
  GitLab's untyped `Entry` tree.
- JSON/YAML output is a straightforward walk; provenance output is a side table keyed by
  derivation id.

## Correction (2026-12-17)

Two statements above did not survive the first implementation. The decision stands; these
details do not.

- **Keys are typed nodes, not strings plus a position.** Property 3 says keys are strings.
  `tree` keeps each key as a node with its own kind, position and derivation: a Psych-resolved
  `1`, `true` or `on` stays an Int, Bool or Bool until GitLab's symbolisation, which the YAML
  layer records as a `coerce` derivation. Keys `1`, `"1"` and `:"1"` are distinct, and the
  provenance JSON shows the kind of every key (`{"$sym": "image"}`).
- **`default:` inheritance does not use `DeepMerge`.** The consequence listing `default:`
  was wrong: GitLab shares the `default:` entry by object and a job key replaces it whole
  ([processing-pipeline.md](../research/processing-pipeline.md)). Matrix expansion, like
  `default:`, is later work and its merge is not settled here.
  [Settled since: see [as built](#as-built-2026-12-22).]

## As built, 2026-12-22

The decision above stands as accepted; this section lists where what was built differs from the
text, without changing the decision.

Built differently:

- **Typed views.** [Decision](#decision) gives `model.Job` as an example. There is no `model`
  package: the typed views are the entry and keyword types of `internal/entry` and
  `internal/entry/keyword`.
- **The snapshot flag.** Property 1 of the [Decision](#decision) writes `dump --after=<stage>`; the
  flag is `dump --stage` ([Commands](../../reference/cli.md#commands)).
- **Transient kinds.** Property 4 of the [Decision](#decision) has two, checked by a validator.
  `internal/tree` defines both, but no stage produces a template node: interpolation works on the
  text of the string. There is no validator in the engine. A test in
  `internal/reference/reference_test.go` checks that no unresolved `!reference` is left among the
  values; one used as a mapping key stays, as in GitLab.
- **Matrix expansion is built.** The [Correction](#correction-2026-12-17) leaves its merge open. A
  generated job is `tree.DeepMerge` of the original job and the values of its instance
  (`internal/normalize/normalize.go`). `default:` is built as the correction describes.
