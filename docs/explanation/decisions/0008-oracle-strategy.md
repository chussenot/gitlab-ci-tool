---
title: "ADR-0008: Differential testing uses GitLab's own Ruby code as the primary oracle"
description: "Differential testing uses GitLab's own Ruby code as the primary oracle."
audience: contributors
---

# ADR-0008: Differential testing uses GitLab's own Ruby code as the primary oracle

- Status: accepted (2026-12-22, owner; amended 2026-12-22 and 2026-12-23)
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
  [Made since: see [as built](#as-built-2026-12-22).]
- A dependency on Docker Hub access (authenticated or mirrored) and, for tier 3, on a
  gitlab.com token and scratch project, which only the project owner can provide.

## Access (2026-12-18)

How tiers 2 and 3 get what they need. Tier 1 needs nothing beyond the repository.

| Tier | Runs | Needs | State |
|---|---|---|---|
| 2 | GitHub Actions, hosted runner | `gitlab/gitlab-ee:19.7.0-ee.0`, pinned by digest in `tools/oracle/tier2` | The image is public on Docker Hub and pulls without credentials; `.github/workflows/oracle-tier2.yml` (which replaced the pull probe) runs it on a runner |
| 3 | GitHub Actions, scheduled | A gitlab.com project access token and a scratch project | Not arranged: only the repository owner can create them [arranged since: see [as built](#as-built-2026-12-22)] |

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

## Amendment 2026-12-22: O4 is recorded outside Rails and calibrated on a real GitLab (accepted, owner)

**Accepted by the owner on 2026-12-22** (bead `gct-ojw`): the decision below, calibration
through `gitlab-rails runner` although it is an internal interface of GitLab, the shape of a
recorded case, and what stays Partial. The recorder is bead `gct-djd`; until it lands,
nothing below is built except the two prototypes in
[`tools/oracle/spike-o4`](../../../tools/oracle/spike-o4/README.md).

O4 is what a pipeline would create: the outcome, the jobs, each job's `when`
([implementation plan](../implementation-plan.md)). The decision above makes tier 2 the only
oracle for it. The spike compared two routes on 14 configurations in 41 contexts:

- **A, tier 1 extended.** GitLab's own `Chain::Sequence` with the nine steps that decide which
  jobs exist (`Build` to `StopDryRun`), on the tier-1 boot and stubs. Small stand-ins replace
  the models; the model methods that decide something are GitLab's own bodies, read from the
  pinned checkout at run time.
- **B, tier 2.** The same contexts as real state in the 19.7.0-ee container, asked three ways:
  `lint` (the CI Lint API with `dry_run`), `service` (`Ci::CreatePipelineService` with `dry_run`,
  called in `gitlab-rails runner`) and `real` (the pipeline GitLab created for the event).

### What the spike found

The [side-by-side table](../../../tools/oracle/spike-o4/results.md) has every answer.

| Compared with route A | Contexts it can be asked | Same answer | Different |
|---|---|---|---|
| B `lint` | 25 of 41 | 21 | 4 |
| B `service` | 41 of 41 | 41 | 0 |
| B `real` | 39 of 41 (no event was made for two sources) | 39, of which 3 are "no pipeline kept" | 0 |

- **The four differences are limits of the lint API, not errors of route A.** The API always
  simulates a push without a previous commit (`lib/gitlab/ci/lint.rb:131-134`), so every
  `changes` holds (two contexts); it lists the `.pre` job of a pipeline it refused (one); it
  cannot say that a job failed at creation (one).
- **Route A's stand-ins can be wrong without failing.** One configuration prints 126 predefined
  variables and compares which are unset, empty or set. The first run showed two mistakes of
  the prototype that no other configuration had shown: `CI_OPEN_MERGE_REQUESTS` was unset in a
  merge request pipeline, and `CI_MERGE_REQUEST_DESCRIPTION` empty instead of unset. Both are
  fixed. A stand-in that lacked a method, on the other hand, stopped the run with an error every
  time the spike met one.
- **Three variables still differ in every way of asking, because no context decides them:**
  `CI_PAGES_DOMAIN` and `CI_PAGES_HOSTNAME` (an instance setting), and
  `CI_PROJECT_REPOSITORY_LANGUAGES` (written by a background job).
- **A dry run is not quite a created pipeline.** `CI_PIPELINE_IID` is empty in every dry run and
  set in a created one (`lib/gitlab/ci/pipeline/chain/seed.rb:26`), so a rule that tests it is
  answered wrongly by A, `lint` and `service` alike.

### Decision

1. **Route A records O4**, into the committed fixtures, with the recorder and the Rubies tier 1
   has.
2. **Route B `service` calibrates it**, in the tier-2 job, on every recorded O4 case the
   container can be put in. It is not the lint API: only the service takes a source, a previous
   commit, a schedule, a trigger or a merge request. A difference fails the run, as for the
   other tier-2 comparisons.
3. **The 126-variable probe stays a recorded case** in each kind of context, since it is what
   catches a wrong stand-in.
4. The sentence of the decision above that makes tier 2 "the only oracle for … dry-run rule
   evaluation" no longer holds; it stays the only one for permissions and chain limits.

*Rejected: B alone.* Every new case would need the container, and seconds instead of
milliseconds, too slow for differential tests; and `mise run oracle-check` could not re-check
the recordings. *Rejected: A alone.* A case that reads one of the two variables above would
have recorded the prototype's mistake as GitLab's answer. *Rejected: the lint API as calibration.* It can be asked 25 of
the 41 contexts, none of them a merge request, a schedule or a trigger.

### Cost

Measured on 2026-12-22 on a 4-CPU machine shared with other work (load 7 to 33), so an upper
bound rather than a benchmark.

| | Route A | Route B |
|---|---|---|
| Once per run | 0.4 s | The container's boot (minutes; not measured here), 30 s waiting for its queues, 68 to 80 s for `gitlab-rails runner` |
| Per context | 0.03 s (median) | 2.5 s to create its project, commits and events (22 contexts in 54 s), then 0.12 to 0.24 s for the answer (medians, `lint` and `service`) |
| All 41 contexts | 3 s | 3 to 4 minutes, the container already up (sum of the lines above; the contexts were built in three runs) |

### Which context facts each route can honour

The names are those of the `--context` file as specified for slice 5
(`openspec/changes/add-pipeline-simulation`). "Yes" was run and agreed on both sides; "not
tried" says what it would take.

| Fact | Route A | Route B `service` | Route B `lint` |
|---|---|---|---|
| `source: push`, `branch` or `tag` | yes | yes | yes |
| `source: web`, `api`, `trigger`, `schedule` | yes | yes | no |
| `source: pipeline`, `webide` | yes | yes (dry run only, no event made) | no |
| `source: chat` | not tried: GitLab keeps only the job the chat command names (`chain/remove_unwanted_chat_jobs.rb`), and the context has no field for that command | not tried, same reason | no |
| `merge_request`, `event_type: detached`, `title`, `labels` | yes | yes | no |
| `event_type: merged_result` | not tried: a stand-in for the merge ref | not tried: merged results are a Premium feature (`ee/app/models/gitlab_subscriptions/features.rb:339-350`) and the container has no licence | no |
| `changed_paths`: a list, or `null` | yes | yes, as real commits | `null` only |
| `diffs`, an unresolved ref included | yes | yes, as real branches | yes |
| `existing_files` | yes | yes | yes |
| `variables`, origin `project`, `group` | yes | yes | yes |
| `variables`, origin `pipeline`, `schedule` | yes | yes | no |
| `variables`, origin `instance` | not tried: a list in the stand-in | not tried: changes the whole instance | not tried |
| `protected`, `environment_scope`, a `ref_protected` other than GitLab's default, another `default_branch`, `kubernetes_active` | not tried: the prototype's variable rows ignore protection and scope | not tried: settable through the API, except a cluster; a group variable's scope is Premium | not tried |

### What stays Partial

`simulate` cannot be shown to match GitLab, whichever route is chosen, for:

- a rule that reads `CI_PIPELINE_IID`, or a predefined variable no context decides (the three
  above): the tool should call them not determined;
- merged results pipelines and Premium-only variable scopes, until a licensed instance
  calibrates them: route A alone would answer, uncalibrated. The owner accepted that they
  stay Partial unless such an instance is provided;
- `chat`, until the context names the command;
- what the recorder's steps leave out: `[skip ci]`, permissions (the user may set pipeline
  variables, for one), rate and size limits, the plan's limits on the number and the size of
  pipeline variables, external validation, EE policies. A real GitLab may refuse a pipeline that
  O4 says is created. The keys of the pipeline variables are not left out: since 2026-12-22 the
  recorder runs a tenth step, `Build::Associations`, in which GitLab refuses an invalid or
  repeated key.

### What a recorded case would look like

One case is one configuration in one context, as every case is today. `case.yaml` gets only the
mode; the context is a `--context` file, `context.json`, which like `external.yaml` is not a
repository file, so the tool and the recorder read the same bytes. In this mode `variables` of
`case.yaml` and `changes`/`compare_to` of `external.yaml` are refused: the context file has them.

```
A push that changed only documentation creates the docs job.
area: rules
features: [rules.changes]
source: hand-written
-- case.yaml --
mode: dry_run
-- context.json --
{"schema": "gitlab-ci-tool/context/v1",
 "pipeline": {"source": "push", "branch": "main"},
 "changed_paths": ["docs/index.md"]}
-- .gitlab-ci.yml --
go: {script: "true", rules: [{changes: ["src/**/*.go"]}]}
docs: {script: "true", rules: [{changes: ["docs/*"]}]}
-- expected/gitlab-src@v19.7.0-ee.json --
{"stamp": {}, "valid": true, "errors": [], "pipeline": {
  "outcome": "created", "errors": [],
  "jobs": [{"name": "docs", "stage": "test", "when": "on_success",
            "allow_failure": false, "failure_reason": null}]}}
```

(The recording is abridged: it keeps every field of a `pipeline` mode case.) `outcome` is
`created` or GitLab's failure reason (`filtered_by_workflow_rules`, `filtered_by_rules`,
`config_error`), which both routes read as a value, not from the message. `failure_reason` tells
a job that GitLab creates already failed. The [fixture format](../../reference/fixture-format.md)
and [testing](../testing.md) pages say today that `dry_run` is not a mode; they change with the
recorder, not before.

## Amendment 2026-12-23: the tier-3 probe set waits for the first bump of the pin (accepted, owner)

[Decision](#decision), point 3, has a small probe set run on a schedule against gitlab.com. It
is not built, and it is not built now (decision `gct-01d`). It is built when the pinned GitLab
version ([ADR-0007](0007-pin-upstream-gitlab-version.md)) is first bumped: 10 to 20 cases, their
results stored as observations, as point 3 says (bead `gct-vsc.1`).

Why wait:

- gitlab.com runs ahead of the pin: it answered version `19.8.0-pre` on 2026-12-22, and the pin
  is 19.7.0. A scheduled comparison would report the changes of the coming version on every
  run, and none of them is something to fix at the current pin.
- What the probes are for is to say early what a bump of the pin will change. That is worth
  having when a bump is being prepared; the re-record and drift job (bead `gct-utl`, slice 6)
  is planned for the same moment.

Until then:

- Tier 3 is the access check alone: `.github/workflows/oracle-tier3.yml`, started by hand,
  prints the version gitlab.com runs and lints one configuration.
- Tier 2, at the pinned version, is the only comparison with a real GitLab. The pinned version
  is the one the tool states it reproduces.
- Which Ruby gitlab.com runs stays unknown, so the answers of the Ruby 3.4.13 profile stay
  checked by tier 1 only ([ADR-0011](0011-ruby-version-is-a-profile-setting.md)).
- The token of the scratch project expires and nothing scheduled will notice. Run the access
  check when a bump is being prepared, and replace the secret if it fails.

## As built, 2026-12-22

The decision above stands as accepted; this section lists where what was built differs from the
text, without changing the decision.

Changed by a later decision:

- **The Ruby of tier 1.** [Decision](#decision), point 1, takes the one in GitLab's `.ruby-version`.
  [ADR-0011](0011-ruby-version-is-a-profile-setting.md) has tier 1 record with Ruby 3.3.14, the
  default, and add a second expected file where Ruby 3.4.13 answers differently.
- **Content from `doc/` and `ee/`.** [Consequences](#consequences) waits for a licensing decision. It
  was taken on 2026-12-17 (bead `gct-czm`): nothing from either directory is committed
  ([What may be read and committed](../../how-to/record-compatibility-fixtures.md#what-may-be-read-and-committed-from-ee)).

Built differently:

- **Component includes.** [Decision](#decision), point 2, makes tier 2 their only oracle and has it
  cover the whole corpus. Tier 1 records them, from projects the case declares, except for
  versions resolved through the catalog; the tier-2 comparison skips remote, project and
  component includes
  ([Calibrate against a real GitLab](../../how-to/record-compatibility-fixtures.md#calibrate-against-a-real-gitlab-tier-2)).
  Catalog versions were observed on a tier-2 instance for
  [ADR-0013](0013-component-version-resolution.md).
- **Match policies.** [Decision](#decision) has each comparison declare one per field. They are fixed
  for all cases in `internal/compat/compare.go`: `exact`, or `category` for YAML syntax errors.
  [Since 2026-12-23 tier 1 compares YAML syntax errors by exact text too; `category` remains for
  tier 2 only: see [ADR-0004](0004-yaml-parsing-layer.md), As built, 2026-12-23.]
  There is no `set` policy ([Comparison](../../reference/fixture-format.md#comparison)).
- **The tier-1 container exists.** [Consequences](#consequences) has the spike record until then. It
  is `tools/oracle/Dockerfile`; the committed recordings are those of the EE code at the pin and
  include repository-backed includes.
- **Tier 3 access is arranged.** The table under [Access](#access-2026-12-18) says it is not. The
  GitHub environment `gitlab` holds the token as a secret and the project id as a variable, not a
  secret (bead `gct-sdk`;
  [Arrange tier-3 access](../../how-to/record-compatibility-fixtures.md#arrange-tier-3-access-gitlabcom)).
- **The O4 recorder is built.** The amendment above was written before it landed. Cases with
  `mode: dry_run` are in `testdata/compat`, `tools/oracle/tier2 calibrate` compares them with a real
  GitLab, and the [fixture format](../../reference/fixture-format.md) describes them.

Not built:

- The scheduled probe set of tier 3 ([Decision](#decision), point 3).
  `.github/workflows/oracle-tier3.yml` is started by hand and lints one fixed configuration to
  prove that the access works. The
  [amendment of 2026-12-23](#amendment-2026-12-23-the-tier-3-probe-set-waits-for-the-first-bump-of-the-pin-accepted-owner)
  has the probe set wait for the first bump of the pin.
- The differential fuzzing of [Decision](#decision), point 1.
