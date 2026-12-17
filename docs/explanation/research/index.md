---
title: "Phase 0 study"
description: "Summary and verdict of the Phase 0 study of GitLab's CI/CD configuration engine: findings, risks and open questions."
audience: contributors
---

# Phase 0 study: summary and verdict

> Research summary, Phase 0. Reference: `gitlab-org/gitlab` @ `0f651619c804` (19.8.0-pre,
> 2026-12-17). Detailed notes are linked from each section; the resulting design is in
> [architecture.md](../architecture.md) and the plan in
> [implementation-plan.md](../implementation-plan.md).

## 1. Verdict

**A faithful, offline Go reimplementation of GitLab's CI/CD configuration processing is
feasible**, if three conditions hold:

1. **A Ruby oracle is part of the project from day one.** GitLab's own configuration code
   runs outside Rails with about 70 stubs, in 0.7 s per configuration (134 templates in 2.8 s).
   Compatibility can therefore be measured, not asserted
   ([oracles-and-prior-art.md §2b](oracles-and-prior-art.md), [`tools/oracle-spike`](../../../tools/oracle-spike/)).
2. **The YAML layer reproduces Psych, not the YAML specification.** No Go library does this;
   47 of 90 tricky inputs diverge for at least one of them, and one (`goccy/go-yaml`) corrupts
   data. A vendored libyaml port with our own Psych-compatible constructor closes the gap
   ([yaml-and-interpolation.md](yaml-and-interpolation.md), [ADR-0004](../decisions/0004-yaml-parsing-layer.md)).
3. **External state is made explicit.** Includes from other projects, components, remote
   URLs and templates depend on server state. Offline means pinned in a lockfile, not
   re-derived ([includes.md](includes.md), [ADR-0005](../decisions/0005-explicit-external-resolution.md)).

The problem is bounded: about 10,700 lines of Ruby in 157 files for configuration processing,
plus about 6,000 for pipeline-creation simulation
([source-map.md](source-map.md)). Its hardest parts are not the largest ones. They are the
hidden dependencies (Psych, ActiveSupport `deep_merge`, ChronicDuration, `File.fnmatch`,
RE2 and Onigmo) and the exact error semantics.

**Reimplementing in Go beats both alternatives.** A line-by-line port inherits a data model
(anonymous Ruby hashes, positions discarded at parse time) that cannot carry provenance, so
every stage would have to be rewritten anyway. Embedding or shelling out to GitLab's Ruby gives
exact semantics but no provenance, a Ruby runtime dependency and entanglement with Rails.
The chosen design keeps GitLab's stage boundaries and Entry tree shape so that each Go file
maps to upstream files ([ADR-0002](../decisions/0002-traceable-go-reimplementation.md)).

## 2. Feasibility by area

| Area | Upstream size | Difficulty | Confidence we can match GitLab | Main risk |
|---|---|---|---|---|
| YAML loading | small, plus Psych and libyaml | high | high, except the parsed-size limit | Psych version on Ruby 3.4.13; libyaml error wording |
| Interpolation and inputs | 1,700 lines | medium | medium | Ruby `inspect` formatting, typing rules, feature flags |
| Local includes | part of 2,200 lines | medium | high | Merge order and the `include:` deletion rule |
| Other includes | part of 2,200 lines, plus the Catalog | medium | medium | Component version resolution (code and docs disagree) |
| `extends`, `!reference`, edge stages | 400 lines | low | high | – |
| Entry tree (validation, `default:`) | 5,500 lines, 69 classes | medium, large | high with the oracle | Gating and duplicated errors; JSON-schema-validated keys |
| Normalise and logical validation | 900 lines | medium | high | – |
| Expressions and rules | 2,000 lines | medium | high for `if`; medium for regexp clauses | Onigmo-only patterns; fail-open thresholds |
| Variables and precedence | 1,600 lines | medium | medium | Many sources are server state |
| EE | 1,300 lines | – | out of scope (server injection); EE keywords by black-box | EE licence: no code reuse |

## 3. Findings that change the design

1. **GitLab has eight ordered stages with three main error modes**: raise one error
   (load, include, extends, reference), collect all errors with gating (Entry tree), raise at
   the first error (logical validation). A tool that reports "all errors" cannot be compared
   with GitLab unless it separates the GitLab view from its own
   ([processing-pipeline.md](processing-pipeline.md), [ADR-0006](../decisions/0006-dual-diagnostics-model.md)).
2. **Validation and composition are one step.** `default:` inheritance happens inside the
   validated Entry tree, by sharing entry objects. Errors in `default:` are repeated per job,
   and `default:timeout` depends on a feature flag ([entries.md](entries.md)).
3. **`merged_yaml` is the only early observation point** GitLab exposes, after includes,
   `extends`, `!reference` and edge stages. It is where the first vertical slice ends.
4. **GitLab discards positions at the first step.** Provenance must be produced by every
   transformation, starting with the YAML parser ([provenance.md](../provenance.md)).
5. **The JSON schema is not a validity source.** GitLab's backend rejects 17 of the 35
   fixtures the schema accepts ([oracles-and-prior-art.md §3b](oracles-and-prior-art.md)).
6. **Pipeline creation is a separate world.** `rules`, `workflow:rules`, `only/except` and
   variable precedence are evaluated against runtime context (branch, diff, variables,
   project settings). They belong to an explicit `simulate` command, not to validation
   ([rules-expressions-variables.md](rules-expressions-variables.md), [ADR-0009](../decisions/0009-scope-config-processing-vs-pipeline-simulation.md)).
7. **The source repository named in the brief lags behind.** `github.com/gitlabhq/gitlabhq` is
   a CE-only mirror at 19.6.0-pre; the canonical repository (`gitlab.com/gitlab-org/gitlab`)
   was at 19.8.0-pre and includes EE. All research used the canonical repository
   ([ADR-0007](../decisions/0007-pin-upstream-gitlab-version.md)).

## 4. Prior art

Every faithful tool today needs a GitLab server, a token and a project (`glab ci lint`, the
VS Code extension, `gitlab-ci-verify`). Every offline tool documents semantic shortcuts and
has no compatibility evidence (`gitlab-ci-local`, `gitlab-ci-ls`). None has value-level
provenance; `plumber` tracks which include a job came from, through GitLab's API. GitLab
has started extracting CI configuration code into `gems/gitlab-ci-config` (only the
expression lexer so far): if that extraction grows, the oracle becomes simpler to maintain
([oracles-and-prior-art.md §4](oracles-and-prior-art.md)).

## 5. Risks, ranked

| # | Risk | Effect | Mitigation |
|---|---|---|---|
| 1 | Upstream drift: GitLab changes this code every month | Goldens go stale; behaviour diverges silently | One pinned version per release line; `docs/upstream-map.yaml` drift check; scheduled re-recording ([ADR-0007](../decisions/0007-pin-upstream-gitlab-version.md)) |
| 2 | The oracle needs more than stubs for includes and pipeline creation | Cannot record those fixtures | In-memory repository stub (slice 0); tier-2 Docker calibration for what stubs cannot reach ([ADR-0008](../decisions/0008-oracle-strategy.md)) |
| 3 | Psych and Ruby 3.4 behaviour differ from what was measured on Ruby 3.3 | Re-recording, constructor changes | Move the oracle to Ruby 3.4.13 before recording anything |
| 4 | Provenance makes the engine slow or memory-hungry | Unusable on large monorepo configurations | Structural sharing; benchmarks from slice 1; budget < 2× |
| 5 | Scope creep into pipeline simulation | Delays the core | `simulate` is a separate command and a later slice |
| 6 | Licensing of fixtures and ported logic | Legal exposure | MIT notice for GitLab CE logic; no `ee/` code; no `doc/` content in fixtures |

## 6. Open questions

| Question | How it will be answered | When |
|---|---|---|
| Which Psych version ships with Ruby 3.4.13, and does Ruby 3.4's `Hash#inspect` change any message we reproduce? | Oracle on Ruby 3.4.13 | slice 0 |
| Do the vendored libyaml port's error texts and marks match libyaml 0.2.5 on every path? | Differential fuzz against the oracle | slice 1 |
| Do production callers ever pass invalid UTF-8 to the loader? | Read the callers; record behaviour on the Docker oracle | slice 1 |
| Some include behaviours are derived from code, not observed (Entry-level include validation bypass, wildcard with variables in hash form, per-level total size check) | Oracle fixtures with the in-memory repository | slices 1 and 4 |
| Component version precedence: the documentation and the code disagree | Docker oracle with a local catalogue | slice 4 |
| What `rules:needs` changes downstream | Oracle or Docker fixtures | slice 5 |

## 7. Decisions needed from the project lead

| Decision | Recommendation | Needed by |
|---|---|---|
| Repository licence | Apache-2.0, with GitLab's MIT notice in `NOTICE` | slice 0 |
| Target GitLab version | Latest stable minor release; re-pin each minor | slice 0 |
| `doc/` (CC BY-SA 4.0) and `ee/` (EE licence) content in fixtures | Exclude; derive EE behaviour from black-box oracle output | slice 0 |
| libyaml error wording | Compare by category and position until fuzzing proves the port exact | slice 1 |
| Docker Hub access (or a mirror) for GitLab EE images | Needed for tier-2 calibration | slice 2 |
| A gitlab.com token and scratch project | Needed for the tier-3 sentinel | slice 2 |

## 8. Phase 0 deliverables

| Document | Content |
|---|---|
| [source-map.md](source-map.md) | Every upstream file involved, its stage and the Go package that will reproduce it |
| [processing-pipeline.md](processing-pipeline.md) | Stage order, error semantics, observation points, lint vs pipeline |
| [yaml-and-interpolation.md](yaml-and-interpolation.md) | Loader, Psych dialect, `!reference`, interpolation; Go library experiment |
| [includes.md](includes.md) | Include resolution, merge order, file types, components, error catalogue |
| [entries.md](entries.md) | Entry framework and every keyword entry: validations, messages, composition |
| [rules-expressions-variables.md](rules-expressions-variables.md) | Pipeline creation, expression language, rules, variables |
| [oracles-and-prior-art.md](oracles-and-prior-art.md) | Oracle options, the Ruby spike, test corpora, prior art, limits |
| [`tools/oracle-spike`](../../../tools/oracle-spike/), [`tools/yaml-divergence`](../../../tools/yaml-divergence/) | Reproducible experiments behind the claims above |
