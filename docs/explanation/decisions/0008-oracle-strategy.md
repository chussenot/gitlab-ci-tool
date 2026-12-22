---
title: "ADR-0008: Differential testing uses GitLab's own Ruby code as the primary oracle"
description: "Differential testing uses GitLab's own Ruby code as the primary oracle."
audience: contributors
---

# ADR-0008: Differential testing uses GitLab's own Ruby code as the primary oracle

- Status: proposed
- Date: 2026-12-17

## Context

"Never claim exact compatibility without evidence" requires an oracle: something that says
what GitLab does for a given input. Phase 0 evaluated four candidates
([research/oracles-and-prior-art.md](../research/oracles-and-prior-art.md)):

| Candidate | Fidelity | Observability | Cost / availability |
|---|---|---|---|
| GitLab CI Lint API (gitlab.com or self-managed) | Authoritative for its code path | Validity, errors, `merged_yaml`, include list, 12 job fields. No normalized jobs, no `default:`/`inherit` effects, no rules beyond dry-run push | Needs a token and a project with Developer access. 400 req/min on gitlab.com. gitlab.com flags differ from self-managed. Not reproducible over time |
| GitLab EE in Docker, pinned tag | Authoritative, including components, permissions and dry-run | Everything, through `gitlab-rails runner` | 1.4–1.7 GB image, 8 GB RAM, minutes to boot. Docker Hub rate limits |
| **GitLab's Ruby source run in-process, no Rails** | Same code as the server for every path that does not need DB, Gitaly or catalog | Everything, including `build_attributes`, `merged_yaml`, intermediate stage outputs | Spike works: about 70 stubs, 0.7 s per run including boot, 134 templates in 2.8 s ([tools/oracle-spike](../../how-to/run-the-oracle-spike.md)) |
| GitLab's JSON schema `ci.json` | **Not an oracle**: Ruby rejects 17 of its 35 positive fixtures | Validity only | Free |

GitLab already supports running most of this code without Rails: 77 of 145 config spec
files use `spec/fast_spec_helper.rb`. GitLab has also begun extracting CI config into the
standalone gem `gems/gitlab-ci-config`.

## Decision

Three oracle tiers, each recorded into version-stamped golden fixtures that the Go test
suite replays **offline**:

1. **Tier 1, primary — "source oracle"**: a container with Ruby at GitLab's
   `.ruby-version`, the GitLab source at the pinned release tag, gems from GitLab's
   `Gemfile.lock`, and a bootstrap derived from `spec/fast_spec_helper.rb` (EE injection,
   in-memory settings, Psych patch). It has fixture-backed fake repository and HTTP layers
   and a long-lived JSONL request/response loop. It is used for YAML, interpolation,
   `local`/`template`/`project`/`remote` includes, `extends`, `!reference`, `default`,
   validation, normalization, logical validation, and differential fuzzing.
2. **Tier 2, calibration — GitLab EE Docker at the same tag**, run on a schedule (weekly
   and on re-pin). It proves tier 1 equals real GitLab on the whole corpus, and is the only
   oracle for components, permissions, dry-run rule evaluation and pipeline-chain limits.
3. **Tier 3, sentinel — gitlab.com Lint API**, a small probe set on a schedule. It detects
   behaviour gitlab.com enables via feature flags ahead of self-managed. Results are stored
   as observations, never as goldens.

Fixtures (`testdata/compat/**`) contain inputs and one expected file per oracle id. Each
expected file is stamped with GitLab version, commit, edition, Ruby/Psych/libyaml versions,
feature-flag states and settings. Comparisons declare a match policy per field: `exact`,
`set`, or `category` (for libyaml syntax-error wording; see
[ADR-0004](0004-yaml-parsing-layer.md)). The test format is defined in
[testing.md](../testing.md).

## Alternatives considered

1. *Lint API only*: authoritative but cannot observe normalized jobs, needs credentials and
   network, and drifts with gitlab.com flags. Demoted to sentinel.
2. *Docker only*: authoritative, but too slow and heavy for per-PR use and fuzzing.
   Demoted to calibration.
3. *Hand-written expectations from documentation*: the docs are CC BY-SA, are sometimes
   wrong (e.g. the documented component version precedence differs from code, and the
   `**/` wildcard matches the top level despite the docs), and give no error texts.
   Used only to choose test inputs.

## Consequences

- Phase 3 includes building the tier-1 container; until then, the Phase 0 spike records
  fixtures for the subset it supports (CE, no repository-backed includes), and each fixture
  stamps that limitation.
- Go CI never needs Ruby, Docker or a network: it compares against committed goldens. A
  separate scheduled pipeline re-records them.
- Fixture licensing: inputs harvested from GitLab `spec/` and `lib/` are MIT. Inputs from
  `doc/` (CC BY-SA 4.0) or `ee/` (EE licence) are not committed until the licensing
  decision is made (see open questions in the [study](../research/index.md)).
- A dependency on Docker Hub access (authenticated or mirrored) and, for tier 3, on a
  gitlab.com token and scratch project, which only the project owner can provide.

## Access (2026-12-18)

How tiers 2 and 3 get what they need. Tier 1 needs nothing beyond the repository.

| Tier | Runs | Needs | State |
|---|---|---|---|
| 2 | GitHub Actions, hosted runner | `gitlab/gitlab-ee:19.7.0-ee.0`, pinned by digest in `tools/oracle/tier2` | The image is public on Docker Hub and pulls without credentials; `.github/workflows/oracle-tier2.yml` (which replaced the pull probe) runs it on a runner |
| 3 | GitHub Actions, scheduled | A gitlab.com project access token and a scratch project | Not arranged: only the repository owner can create them |

- **No Docker Hub account and no mirror.** One pull a week stays far under the anonymous
  limit (100 pulls an hour per address). If hosted runners start hitting it, add
  `docker/login-action` with a read-only token in the secrets `DOCKERHUB_USERNAME` and
  `DOCKERHUB_TOKEN`; a mirror is not worth running for one image.
- **Tier 3 secrets**, in the GitHub Actions environment `gitlab` (2026-12-22; first planned
  as repository secrets), never in the repository:
  `GITLAB_COM_TOKEN`, a project access token on the scratch project with the `api` scope
  and the Developer role (what `POST /projects/:id/ci/lint` requires), with the shortest
  expiry the owner will renew; and `GITLAB_COM_PROJECT`, the project's numeric id. The
  project is private and empty apart from the probe files the run commits.
- **Re-pin.** The image digest changes with the GitLab pin
  ([ADR-0007](0007-pin-upstream-gitlab-version.md)): update it with the tag.
- Scheduled and manual workflows run from the repository's default branch only.
