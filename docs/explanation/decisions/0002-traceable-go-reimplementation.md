---
title: "ADR-0002: Reimplement GitLab's semantics in Go, stage by stage, with an explicit upstream map"
description: "Reimplement GitLab's semantics in Go, stage by stage, with an explicit map to the upstream Ruby."
audience: contributors
---

# ADR-0002: Reimplement GitLab's semantics in Go, stage by stage, with an explicit upstream map

- Status: accepted (2026-12-22, owner)
- Date: 2026-12-17

## Context

GitLab's CI/CD configuration engine is about 13,000 lines of Ruby under
`lib/gitlab/ci/config/**`, `lib/gitlab/config/**`, `lib/gitlab/ci/yaml_processor*`,
`lib/gitlab/ci/pipeline/expression/**` and `lib/gitlab/ci/variables/**`, plus EE overrides
under `ee/`. Its behaviour also depends on code outside that tree, which any reimplementation
must reproduce:

| Hidden dependency | Used for | Reproduction difficulty |
|---|---|---|
| Psych 5 / libyaml 0.2.5 (YAML 1.1 scalar resolution, aliases, merge keys, duplicate keys) | Everything | High: needs a compatibility layer (ADR-0004) |
| ActiveSupport `Hash#deep_merge!`, Ruby insertion-ordered hashes | Includes, `extends`, `default`, matrix expansion | Low, but must be exact |
| `ChronicDuration` (`gitlab-chronic-duration` gem) | `timeout`, `expire_in`, `start_in`, `include:cache` | Medium: its own natural-language grammar |
| `Gitlab::UntrustedRegexp` (RE2) | `rules:if` `=~`, `coverage`, wildcard includes | Low: Go `regexp` is RE2, but `/pattern/flags` parsing must be copied |
| Ruby `File.fnmatch` with `FNM_PATHNAME \| FNM_DOTMATCH \| FNM_EXTGLOB` | `rules:changes`, `rules:exists` | Medium: Go's `path.Match` differs (no `**`, no braces) |
| Gitaly (blob reads, wildcard search, ref resolution) | Includes | Out of scope offline (ADR-0005) |
| Feature flags, application settings, licence | Many branches | Explicit settings with version defaults |

Three strategies were possible: port the Ruby line by line, embed or run GitLab's Ruby, or
reimplement the semantics.

The decisive constraint is provenance ([provenance.md](../provenance.md)). GitLab works on
anonymous Ruby hashes. A line-by-line port would inherit a data model that cannot carry
positions, overrides or derivations. Every stage has to be rewritten around a
provenance-carrying value anyway, so a literal port saves little.

On the other hand, GitLab's *structure* matters for fidelity. Its observable behaviour,
including error ordering, which stage fails first, and error message prefixes, comes from
the stage order and the shape of its `Entry` class tree. Diverging structurally makes every
future upstream change expensive to follow.

## Decision

1. **Reimplement in Go, mirroring GitLab's stage boundaries and `Entry` tree shape**, not
   its data structures. Each Go stage corresponds to one GitLab stage (load, interpolate,
   includes, extends, references, edge stages, compose and validate, normalize, logical
   validation), and the keyword schema mirrors the `Entry` classes one-to-one (one Go
   definition per Ruby entry class, same allowed keys, same validations, same messages).
2. **Keep an explicit upstream map** (`docs/upstream-map.yaml`, introduced with the first
   code) listing, for every Go package or file, the Ruby files it reproduces and the upstream
   commit it was last reconciled against. A CI job diffs upstream at the pinned commit
   against upstream `master` for mapped files and reports drift (ADR-0007).
3. **Reproduce GitLab's exact error strings** (as a separate field from our own enriched
   message, see [architecture.md](../architecture.md#63-gitlab-message-fidelity)), because users and
   tooling compare them with GitLab.
4. **Do not embed Ruby at runtime.** GitLab's Ruby code is used *only* as a test oracle
   (ADR-0008).

## Alternatives considered

1. **Transliteration (line-by-line port).** Highest short-term fidelity per line, but
   inherits a data model that cannot carry provenance; produces un-idiomatic Go
   (`method_missing`-style DSLs such as `entry :script, ...`, memoisation, monkey-patched
   core types). Rejected as the primary strategy, though individual leaf algorithms
   (the expression lexer, `ExpandVariables`, wildcard-to-regexp translation) should be
   translated closely and cite their source.
2. **Run GitLab's Ruby (sidecar or embedded interpreter).** Exact semantics for free, but
   requires a Ruby runtime plus ActiveSupport, has no provenance, and is entangled with
   Rails, Feature flags and models (to be quantified by the oracle spike, see
   [research/oracles-and-prior-art.md](../research/oracles-and-prior-art.md)). It also
   contradicts "no unnecessary runtime dependencies". Kept as a *test oracle* only.
3. **Validate against GitLab's JSON schema (`ci.json`) instead of reproducing `Entry`
   validation.** Cheap, but the schema is a separate, looser specification maintained for
   the editor, not the validator GitLab runs. Useful as a cross-check, not as the
   specification.

## Consequences

- Fidelity is a testing problem, not a code-structure problem: we need a strong
  differential test suite (ADR-0008, [testing.md](../testing.md)).
- Following upstream changes is a mechanical review: the upstream map tells us which Go code
  to revisit when a Ruby file changes.
- Some behaviours that depend on Ruby runtime internals cannot be bit-exact. For example,
  the per-level total-size limit is measured with `ObjectSpace.memsize_of`. Each such case
  is listed in [gitlab-compatibility.md](../../reference/gitlab-compatibility.md) as a known difference.

## As built, 2026-12-22

The decision above stands as accepted; this section lists where what was built differs from the
text, without changing the decision.

Built differently:

- **One pin, not a commit per entry.** [Decision](#decision), point 2, has the upstream map name
  the commit each Go file was last reconciled against. `docs/upstream-map.yaml` holds no commit:
  every entry refers to the one commit in `gitlab-pin.yaml`
  ([Upstream map](../../reference/harness.md#upstream-map)).
- **EE entry classes are not ported.** [Decision](#decision), point 1, has one Go definition per
  Ruby entry class. No definition is taken from `ee/`: the EE keywords the tool supports are
  written from oracle recordings, and `tools/upstream/unsupported-entries.txt` lists each EE entry
  class with its state.

Not built:

- The CI job of [Decision](#decision), point 2, that compares the mapped files with upstream
  `master`. CI checks the map against the pinned commit only; `tools/upstream diff` lists the
  mapped files that changed between two commits, and is run by hand.
