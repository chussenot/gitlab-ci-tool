# Proposal: entry validation and core keywords

## Why

After `merged_yaml`, GitLab's next observable result is what `Entry::Root#compose!`
produces: the entry errors and warnings, the stage list and the composed jobs
(observation point O2, `Config#errors`, `#warnings`, `#stages`, `#jobs`). Slice 2 makes the
tool produce exactly that for configurations that use the core keywords, with the
provenance of every composed value, including values inherited from `default:` and the
implicit defaults GitLab adds
([implementation-plan.md §4](../../../../docs/explanation/implementation-plan.md#4-later-slices)).

The main risk is exact reproduction of GitLab's error list: one message per failed
validator, in GitLab's order, lowercased, never de-duplicated, hidden behind an invalid
parent, and repeated once per job that inherits a broken `default:` entry
([research/entries.md §1.7, §9](../../../../docs/explanation/research/entries.md)). The
behaviour stated here was read from the Ruby at the pinned version (19.7.0-ee,
`e550935b1397`); a requirement counts as met only through recorded cases.

## What Changes

- An entry framework that reproduces GitLab's: nodes built by a factory with defaults,
  the `:new` validation at construction and the `:composed` validation after composition,
  gating (a node invalid at `:new` creates no children), message formatting and ordering,
  locations without indexes, warnings, shape-dispatched entries, and value composition
  that points back at tree nodes.
- The root entries: reserved keys, job classification (`Job`, `Bridge`, hidden,
  unclassifiable), `Jobs`, `Hidden`, `Stages`/`Stage`, `Workflow` (structure),
  `Variables` in each context.
- `Job` and `Bridge` (structure) with the core job-level keywords: `script`,
  `before_script`, `after_script`, `stage`, `when`, `allow_failure`, `tags`, `timeout`,
  `retry`, `interruptible`, `needs` (structure), `rules` (structure), `only`/`except`.
- `image`, `services`, `cache`, `artifacts`, `environment`.
- `default:` inheritance with shared-object semantics, `inherit:`, implicit defaults, and
  the derivations `default`, `inherit-variables`, `inject` and `normalize` for them.
- A port of `gitlab_chronic_duration` 0.13.0 for every duration the core keywords take.
- Stage 6 in the engine and the CLI: `dump --stage composed`, entry diagnostics (`KEY`) in
  `check`, `trace` covering inherited and implicit values, and `merged` reflecting the
  rewrites GitLab's entries make in place.
- O2 measurement: recordings gain the composed stages and jobs, the runner compares them,
  and tier-1 recordings are calibrated against a real GitLab (tier 2).
- Every keyword outside the core set, and every check that needs an engine the tool does
  not have yet (CI expressions, Onigmo regexps, JSON schemas), produces a `TOOL`
  diagnostic and an incomplete result. It is never approximated.

- The four logical (stage-8) checks GitLab runs on core keywords after a valid entry stage:
  the chosen stage exists, needed jobs exist in the same or an earlier stage, an `on_stop`
  job stops the same environment, and `needs` has no cycle. With them, `check` exits 0 on a
  configuration GitLab accepts when nothing out of scope was met (design D1).

## Capabilities

### New Capabilities

- `entry-framework`: how entries are built, validated, gated, composed, located and
  reported, and how unimplemented parts are reported.
- `durations`: parsing durations as `gitlab_chronic_duration` does.
- `entry-root`: the root, job classification, `jobs`, hidden jobs, `stages`, `stage`,
  `workflow` and `variables`.
- `entry-job`: `Job`, `Bridge` and the core job-level keywords.
- `entry-assets`: `image`, `services`, `cache`, `artifacts` and `environment`.
- `default-inheritance`: `default:`, `inherit:` and implicit defaults, with provenance.
- `entry-stage`: stage 6 in the engine, the CLI and the merged snapshot.
- `logical-validation`: the stage-8 checks of the core keywords, their order and messages.
- `entry-parity`: how O2 is recorded, compared and calibrated.

### Modified Capabilities

None in `openspec/specs/`, which is still empty. This change supersedes one requirement of
the unarchived change `add-local-composition`: `dump --stage composed` stops being a usage
error (`entry-stage` spec). It adds a field to the oracle protocol of `add-compat-harness`
(`entry-parity` spec).

## Impact

- New packages `internal/entry` (framework, layer L1) and `internal/entry/keyword`
  (entries, layer L2), `internal/rubycompat/duration` (L0) and `internal/logic` (stage 8, L2);
  `internal/archtest` gains them. `internal/engine` and `internal/cli` run and print stage 6.
- `internal/diag` registers the `KEY` and `LOG` codes; `docs/reference/diagnostics.md` is
  regenerated. `internal/entryrewrite` and its guard are replaced by the emulated rewrites.
- `tools/oracle` records `composed`; the compat runner compares it; new cases under
  `testdata/compat/entry/` and `testdata/compat/keyword/`, mined from GitLab's entry specs.
- `docs/upstream-map.yaml` gains one line per ported entry file. No new module dependency.
