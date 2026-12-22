---
title: "ADR-0010: A derivation separates where a value was written from the route it took"
description: "A derivation separates where a value was written from the route it took."
audience: contributors
---

# ADR-0010: A derivation separates where a value was written from the route it took

- Status: accepted (2026-12-22, owner)
- Date: 2026-12-18

## Context

[ADR-0003](0003-provenance-carrying-value-tree.md) gives every value a derivation. The
first implementation left three questions open, and the slice 1 invariants and exit review
found a defect behind each:

1. **A merged key reported the wrong line.** `tree.merge` kept the base's key node, as Ruby's
   `Hash#merge!` keeps the existing key object. After an include or `extends`, `job.image`
   pointed at the key in the base, and `trace` labelled the entry file as the include.
2. **A value overrode itself.** `<<: *a` plus `extends:` of the same template brings one
   written value to a key twice. The merge recorded the second arrival as overriding the
   first, with a winner and a loser written at the same place.
3. **A `!reference` lost its route.** The resolved value took only the target's derivation.
   When the key holding the tag had been inherited through `extends` or `<<`, nothing said
   so: `explain` showed the same answer for the job as for the template, and `where-used`
   on the `extends` line did not list the key.

All three come from the same missing distinction. A user asks two different questions of a
value: *where was this written?* and *how did it get here?* The model answered both with
"every leaf reachable through the inputs".

## Decision

A derivation distinguishes **origins** from **routes**.

- An **origin** is a place where the value's content was written: a parse, or an inject
  for a synthesised value. `Derivation.Origins()` returns exactly these.
- A **route** is an operation that moved the value without writing it: an include merge,
  `extends`, a `<<` merge, a `!reference`. Routes are the non-leaf derivations between the
  value and its origins, plus the site of each.

Three rules follow.

1. **A merged key follows the winning side.** When a key is present on both sides of a
   merge, the result keeps the base's position in the map (GitLab's order, which is
   observable) and takes the winning side's key node. The key's position is where the
   winning value's key was written.
2. **One value arriving twice overrides nothing, and keeps both routes.** A merge records an
   `override` only when winner and loser have different origins. When their origins are the
   same, nothing is shadowed: the result gets a *join*, a derivation of the merging op with
   no position and no detail whose inputs are the winner's derivation, then the loser's
   (`Derivation.IsJoin`). `Origins()` is unchanged, the single place the value was written;
   `explain` and `trace` show each input's route and skip the join itself; `where-used` lists
   the key from either route's line. When the loser is a leaf it took no route, and the
   winner is kept as it is.
3. **A resolved reference has two inputs.** The first is the target value's derivation. The
   second is the `!reference` node's own derivation, which carries the route by which the
   tag reached its position. `Origins()` follows only the first input of a `reference`:
   the tag did not write the value. A failed reference keeps its single input, the tag.

The merged values and their order do not change. Only provenance does.

## Alternatives considered

1. **Keep the base's key node (Ruby parity).** Exact for object identity, which no GitLab
   output shows, and wrong for the one thing the key node is used for here: its position.
   Rejected.
2. **Record the self-override and exempt it in the spec.** Keeps the merge simple, but every
   consumer of `Shadowed` would have to filter out entries that shadow nothing. Rejected.
3. **Record the reference route in `ReferenceDetail` instead of as an input.** Keeps
   `reference` at one input, but hides the route from every generic walk (`Walk`, `Leaves`,
   `where-used`), which would each need a special case. Rejected.
4. **Keep only the winner's route on a same-origin merge.** No new derivation, but the
   other route disappears: for `<<: *t` plus `extends: .t`, `explain job.image` showed only
   the `<<`, and `where-used` on the `extends:` line did not list `job.image`, although it
   does when `extends` is the only route. That breaks the `where-used` requirement (every
   value whose derivation reaches the line). Rejected for rule 2.
5. **A second input, with `Origins()` following every input.** Simplest change, but the
   tag's own parse becomes an origin: `explain` prints "written at" the `!reference` line,
   and rule 2 compares the wrong sets. Rejected.

## Consequences

- `explain`, `trace` and `where-used` list origins as "written at" and routes as "via".
  A value inherited with its `!reference` shows both the reference and the `extends` or
  `<<` that carried it.
- On an include merge, a key now reports the including file's position where the including
  file wins. Output that showed the included file's key position changes.
- `Origins()` is no longer "all input leaves". Code that needs every leaf uses `Leaves` or
  `Walk`. `OpReference` is the only op whose inputs are not all origins-bearing; a new op
  with a route-only input must be added to `Origins()` and to this ADR.
- Three invariants enforce the rules on every fixture and on generated configurations:
  `monotonic-key`, `override-same-source` and `reference`
  ([testing.md §4](../testing.md#4-provenance-testing)).
- A join is the one non-leaf derivation that is not a step. Code that walks the main line of
  a derivation (first inputs) looks through it, as it does through `override`.
- A reference whose target is itself a resolved reference needs no extra rule: rule 3 makes
  the target's derivation the inner `reference`, which carries its own tag route. `explain`
  shows both tags and any `extends` that carried the inner one, and `where-used` lists the
  value from each of those lines (fixtures `two-routes` and `nested-reference`,
  `internal/cli/testdata`).
