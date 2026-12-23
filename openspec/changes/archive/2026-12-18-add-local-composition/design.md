# Design: local composition with provenance

## Context

See proposal.md for the motivation. The design is already fixed in
[architecture.md](../../../../docs/explanation/architecture.md) (stages, packages, layers, data
model, diagnostics, CLI) and [provenance.md](../../../../docs/explanation/provenance.md); this
page records only the decisions this slice adds or the places where it narrows them. The
measuring instrument is the change `add-compat-harness`: a requirement here counts as met
when its compatibility cases pass against tier-1 recordings at 19.7.0-ee.

Constraints:

- Scope is exactly implementation-plan.md §3.1; work order is §3.2.
- Layers L0–L5 and the I/O boundary (only `source` and `cli` import `os`) are enforced by the
  layering test from slice 0.
- No new module dependency; the libyaml port is vendored (ADR-0004).
- Psych and `inspect` behaviour is Ruby 3.4.13's (settled by `gct-wjh` before any port).

## Goals / Non-Goals

**Goals:**

- `merged` identical to GitLab's `merged_yaml`, key order included, or GitLab's exact first
  fatal error, for local-file configurations.
- A derivation for every value, satisfying the four invariants on every fixture.
- Exit codes and diagnostics that never overstate what was checked.

**Non-Goals:**

- Stage 6 and later: keyword validation, `default:` inheritance, implicit defaults
  (`stage: test`), normalisation, logic. `check` therefore never exits 0.
- Interpolation and inputs, non-local includes, wildcards, `include:rules`, variables in
  locations: each is a `TOOL` diagnostic.
- `check --format gitlab`, `diff`, `lock`, `simulate`.
- Exact reproduction of `The parsed YAML is too big` (Ruby `memsize_of`).

## Decisions

### D1. Stages are pure functions orchestrated only by `engine`

`engine.Run` calls load → include → extends → reference → edge stages and keeps the
snapshots `dump --stage` needs. Load runs inside include's recursion, once per document,
as GitLab does. Stage packages do not import each other except `include` → `yamlx`.
Alternative rejected: a stage pipeline with plug-in registration, which hides GitLab's order.

### D2. Recovery is engine policy; GitLab view is computed, not tracked

Stages report diagnostics and a recovered tree; the engine marks the first fatal error of
stages 1–4 as the GitLab-view error and every later one as extended-only. `Certain` is
computed the same way from the first `TOOL` or `SRC` incompleteness. Keeping this in one
place makes "GitLab stops at the first fatal error" one rule instead of four.

### D3. Exit codes apply to every configuration command

architecture.md §7 defines 0/1/2/3 for `check` only. This change applies them to `dump`,
`includes`, `explain` and `trace` too, so a script can tell "printed, but incomplete"
from "printed and complete". Usage errors move from 2 (today's harness binary,
docs/reference/cli.md) to 3, freeing 2 for "incomplete"; that is the **BREAKING** item of
the proposal. A path that `explain` cannot find, or a job `trace` cannot find, is a usage
error (3), not a configuration error.

### D4. `check --format gitlab` is deferred

The CI Lint shape has a boolean `valid`, which cannot say "not validated". Rather than
print `valid: false` for a configuration GitLab would accept, the format answers
not-implemented until stage 6 exists. Bead `gct-0x1` mentions this shape; it moves to slice 2.

### D5. The trace golden omits implicit defaults

README's example ends with `stage test  GitLab implicit default`. Implicit defaults are
added in stage 6, so the slice-1 golden for `trace --job build` stops at the keys present in
`merged` (`extends`, `image`, `tags`, `script`). The `stage` line returns in slice 2.

### D6. Feature ids follow the generated matrix

Cases declare the ids of `tools/compatgen/features.txt` (seeded from today's matrix:
`yaml.*`, `include.local`, `include.local.nested`, `include.merge-order`,
`include.limits`, `include.modes`, `extends`, `reference`, `stages.edge`). Where the beads
say `extends.*` or `reference.*`, finer ids are added to the catalogue when the first case
needs them, not invented in a case.

### D7. Escaping local paths are refused, not resolved

GitLab resolves `include:local` inside the repository at a SHA, so a path such as
`../x.yml` cannot leave the repository there. Locally the tool reads a working tree; a
path escaping the root is refused with `SRC` and makes the result incomplete, instead of
guessing GitLab's message.

### D8. The parsed-size limit uses a calibrated estimate

`yamlx` estimates `memsize_of` with the table measured on Ruby 3.4.13 and flags any result
within the estimate's margin as uncertain. Aliases are counted per occurrence, as GitLab's
`DeepSize` does, but without materialising them, so an alias bomb is rejected cheaply.

## Risks / Trade-offs

- [The immutable tree is slow on large configurations] → baseline benchmarks (`gct-8ic`) on
  the template corpus and a 1,000-job synthetic configuration; builders and pointer sharing.
- [The vendored libyaml differs from libyaml 0.2.5 on error paths] → YAML errors are
  compared by category and line (harness D5) until a differential fuzz run is clean.
- [Include error order with nested raises is derived, not observed] → hand-written cases
  for two invalid siblings and a nested error in a later sibling, recorded before `include`
  is written.
- [`inspect` format of Ruby 3.4 in reference messages] → messages are taken from recordings,
  never from the research notes written on 3.3.
- [Extending exit codes to all commands surprises existing scripts] → only the harness
  binary exists today; the change is noted in docs/reference/cli.md and the changelog.

## Migration Plan

`docs/reference/cli.md` is rewritten (`gct-6ki`): new commands, the 0/1/2/3 table, and the
usage-error code moving from 2 to 3. No data to migrate.

## Open Questions

None that change the specs. Documentation contradictions found while writing this change
are reported to the orchestrator; the choices made here are D3–D7.
