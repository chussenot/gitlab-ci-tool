---
title: "ADR-0006: Diagnostics distinguish \"what GitLab reports\" from \"what we can tell you\""
description: "Diagnostics distinguish what GitLab reports from what the tool can additionally tell you."
audience: contributors
---

# ADR-0006: Diagnostics distinguish "what GitLab reports" from "what we can tell you"

- Status: accepted (2026-12-22, owner)
- Date: 2026-12-17

## Context

GitLab's error behaviour is stage-dependent
([research/processing-pipeline.md](../research/processing-pipeline.md)):

- YAML, include, `extends` and `!reference` problems raise an exception: GitLab reports
  **exactly one** error and stops;
- `Entry` tree validation **collects all** errors (and warnings) for the composed
  configuration;
- logical validation (`YamlProcessor#run_logical_validations!`) raises on the **first**
  failing job check;
- messages use key paths, never file positions, and nested include errors do not name the
  include chain.

Users need two different things from us:

1. *Parity*: "Will GitLab accept this, and what exactly will it say?" CI gates and
   differential tests depend on this answer being identical to GitLab's.
2. *Help*: every problem we can find, with locations, related locations, the transformation
   history, and suggestions. This is the reason to use the tool instead of CI Lint.

These conflict: continuing after GitLab would stop finds more problems, but those problems
are not "GitLab errors".

## Decision

Each diagnostic carries:

- `code`: stable identifier: a stage mnemonic plus three digits (`YAML001`, `INC003`,
  `EXT002`, `KEY014`). The scheme is fixed in
  [architecture.md](../architecture.md#62-codes). Codes are never reused;
- `severity`: `error`, `warning`, `info`;
- `gitlab`: the exact GitLab message when GitLab reports this condition, else empty;
- `reported_by_gitlab`: `true` only for diagnostics GitLab would emit **given its
  stop-at-first-fatal behaviour** (the "GitLab view");
- `message`, `location`, `related[]`, `derivation`, `suggestions[]`: our enriched content.

The engine runs in **recovery mode**: after a fatal condition at a stage it records the
diagnostic, applies the narrowest recovery (skip the failing include, drop the broken
`extends` edge), and continues, marking later diagnostics `reported_by_gitlab: false`.

`check` exit status and `--format gitlab` output are computed from the GitLab view only.
Extended diagnostics are shown by default in human output, visually separated ("GitLab will
also report…" vs "Found after GitLab would have stopped…").

## Alternatives considered

1. *Stop where GitLab stops.* Trivially faithful, but forces the "fix one error, re-run"
   loop the project is meant to remove. Rejected.
2. *Report everything as equal errors.* Most helpful in isolation, but makes parity
   unverifiable and CI gating unpredictable. Rejected.

## Consequences

- Differential tests compare only the GitLab view (`reported_by_gitlab`), which keeps them
  precise.
- Recovery must never change the GitLab view. Tests assert that the GitLab view is identical
  with recovery on and off.
- Some extended diagnostics depend on recovery heuristics and are labelled as such.

## As built, 2026-12-22

The decision above stands as accepted; this section lists where what was built differs from the
text, without changing the decision.

Built differently:

- **The exit status.** [Decision](#decision) computes it from the GitLab view only. It also depends on
  whether the analysis was complete: `check` exits 2 when something was not checked and the view
  holds no certain error, even if the view is empty
  ([Exit codes](../../reference/cli.md#exit-codes)).
- **Names in the JSON output.** [Decision](#decision) lists the fields of a diagnostic. In JSON,
  `gitlab` is `gitlab_message` and `reported_by_gitlab` is `reported`; the derivation and the
  suggestions exist in `internal/diag` but are not printed
  ([Diagnostic](../../reference/output-formats.md#11-diagnostic)).
- **Headings.** The two headings quoted in the [Decision](#decision) are `GitLab view` and
  `Extended view`, and the second lists every diagnostic, those of the first included.
- **No label for recovery.** [Consequences](#consequences) has the diagnostics that depend on recovery
  labelled. They carry only `reported: false`, like every other diagnostic outside the GitLab
  view.

Not built:

- The tests of [Consequences](#consequences) that compare the GitLab view with recovery on and off.
  The engine has no switch for recovery (`Options` in `internal/engine/engine.go`).
