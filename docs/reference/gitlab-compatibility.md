---
title: "GitLab compatibility"
description: "Compatibility matrix against the pinned GitLab version, behaviours to reproduce and known differences."
audience: users, contributors
---

# GitLab compatibility

> **Target:** GitLab `19.7.0-ee` (`e550935b1397`), pinned in `gitlab-pin.yaml`
> ([ADR-0007](../explanation/decisions/0007-pin-upstream-gitlab-version.md)). Phase 0 research read `0f651619c804` (19.8.0-pre).
> **v1.0.0 targets GitLab `19.7.0-ee`**, the latest stable release when it was prepared.
> **Status: slices 0 to 5.** Composition (stages 1–5) with interpolation, every include form (external ones through
> the [lockfile](lockfile.md)), the entries of every keyword (stage 6),
> normalisation (stage 7), the logical checks (stage 8) and GitLab's `Result#builds` are implemented and
> compared against recorded GitLab results at observation point O3: `valid`, `errors`, `warnings`, `merged`,
> `stages` and `jobs` are compared. Which pipeline GitLab would create ([`simulate`](cli.md)) is compared at
> O4. What the tool does not check yet is reported, not guessed
> ([What `check` does not check](cli.md#what-check-does-not-check)).

## How to read this page

A feature is in one of five states:

| State | Meaning |
|---|---|
| **Implemented** | Every compatibility fixture for the feature passes against recorded GitLab results; the feature has at least one valid and one invalid case; there is no known difference. |
| **Partial** | Some fixtures pass, or known differences exist (they are listed), or the feature holds something no recording can show (the reason is given). |
| **Composition matches, validation pending** | Every case's compared fields (`merged`, `includes`, `yaml_error`) match the recorded GitLab results, but the recordings hold fields that need keyword validation (`valid`, `errors`, `warnings`, `stages`, `jobs`), which the tool does not compare yet. Nothing compared differs; the feature is not complete. |
| **Not implemented** | The tool emits a `TOOL` diagnostic when it meets the feature and reports the analysis as incomplete (exit code 2). It never guesses. |
| **Out of scope** | Not reproducible offline, or not configuration processing (see the end of this page). |

The matrix below is **generated from fixture results** by `tools/compatgen` (`mise run compat-matrix`) and
cannot be edited by hand ([testing.md §2.4](../explanation/testing.md#24-the-compatibility-matrix-is-generated-not-asserted)).
`merged` is compared exactly, key order included. GitLab's typed entries rewrite some keys of a job in place
when its value is read (`artifacts:reports`, `allow_failure:exit_codes`, `retry:when`, `retry:exit_codes`):
the runner reproduces those rewrites from the entry stage, and masks one on both sides only where the entry
stage does not build the job or keyword yet; every other part of `merged` is still compared.

Every result is relative to one GitLab version, one edition (CE or EE) and one set of feature
flags and instance settings, recorded in each fixture's `stamp`.

## Matrix

<!-- BEGIN GENERATED: compat-matrix (tools/compatgen) -->

### Loading (stage 1)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `yaml.split` | `MultiDocYaml` regex split, header + content rule, piece-relative error lines | Implemented | slice 1 |
| `yaml.scalars` | Psych YAML 1.1 scalar resolution (`on`, `1:20`, `010`, `1,000`, `1.10`, …) | Implemented | slice 1 |
| `yaml.anchors` | Anchors and aliases, last definition wins, unknown anchor errors | Partial (13 of 15 cases pass) | slice 1 |
| `yaml.merge-keys` | Psych `<<` semantics | Implemented | slice 1 |
| `yaml.duplicate-keys` | Last value, first position | Implemented | slice 1 |
| `yaml.typed-keys` | Non-string keys, symbolisation, `a:` / `:a:` collision | Implemented | slice 1 |
| `yaml.tags` | Explicit tags, restricted classes (`Tried to load unspecified class`) | Partial (166 of 173 cases pass) | slice 1 |
| `yaml.reference-tag` | `!reference` construction and validation | Partial (17 of 18 cases pass) | slice 1 |
| `yaml.limits.raw-size` | `The provided YAML is too big` | Implemented | slice 1 |
| `yaml.limits.parsed-size` | `The parsed YAML is too big` (Ruby `memsize_of`) | Partial (1 of 4 cases pass) | slice 1 (Partial at best) |
| `yaml.limits.depth` | Depth limit | Implemented | slice 1 |
| `yaml.errors` | Psych syntax error messages | Partial (15 of 15 cases pass; needs a valid and an invalid case) | slice 1 (exact text since slice 6) |
| `yaml.encoding` | BOM, CRLF | Implemented | slice 1 |
| `header.spec` | `spec:` header validation | Partial (255 of 256 cases pass) | slice 4 |
| `inputs.types` | `string`, `number`, `boolean`, `array`, options, regex | Partial (155 of 158 cases pass) | slice 4 |
| `inputs.defaults` | Defaults, rules-selected defaults | Partial (65 of 66 cases pass) | slice 4 |
| `interp.blocks` | `$[[ inputs.x ]]` in values and keys, type preservation, splicing | Implemented | slice 4 |
| `interp.functions` | `expand_vars`, `truncate`, `posix_escape`, … | Implemented | slice 4 |
| `interp.limits` | Block count, node count, node size, interpolated size | Partial (7 of 8 cases pass) | slice 4 |
| `spec.include` | Header-level includes for inputs | Implemented | slice 4 |

### Includes (stage 2)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `include.local` | `include: path`, `{local:}`, lists | Partial (109 of 110 cases pass) | slice 1 |
| `include.local.nested` | Nested includes, per-file loading | Implemented | slice 1 |
| `include.merge-order` | `{}` ← includes in order ← own content; arrays replaced; `include:` deletion rule | Implemented | slice 1 |
| `include.limits` | 150 includes (no de-duplication), total size | Implemented | slice 1 |
| `include.modes` | Lint (raw content) vs pipeline (synthetic wrapper include) | Implemented | slice 1 |
| `include.local.wildcard` | `*`, `**` in local paths (GitLab's regexp translation, not `File.fnmatch`) | Implemented | slice 1 |
| `include.variables` | `$VAR` expansion in locations | Implemented | slice 4 |
| `include.rules` | `include:rules` (`if`, `exists`, `changes`) | Partial (76 of 83 cases pass) | slice 4 |
| `include.inputs` | `include:inputs` | Implemented | slice 4 |
| `include.template` | `template:` from the pinned version's bundle | Implemented | slice 4 |
| `include.project` | `project:` / `file:` / `ref:` through the lockfile | Implemented | slice 4 |
| `include.remote` | `remote:`, `integrity:`, `cache:` through the lockfile | Implemented | slice 4 |
| `include.component` | Components, version resolution through the lockfile | Implemented | slice 4 |
| `include.artifact` | `artifact:` + `job:` (child pipelines) | Implemented | slice 4 (recorded artifact only) |

### Composition before validation (stages 3–5)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `extends` | Single and multiple bases, order, nesting limit, error messages | Implemented | slice 1 |
| `extends.merge` | Deep merge of hashes, replacement of arrays and scalars | Partial (4 of 4 cases pass; needs a valid and an invalid case) | slice 1 |
| `extends.multiple` | Several bases, later base wins | Partial (2 of 2 cases pass; needs a valid and an invalid case) | slice 1 |
| `extends.chain` | A base that itself extends another | Partial (1 of 1 cases pass; needs a valid and an invalid case) | slice 1 |
| `extends.nesting` | Nesting limit of 10 | Implemented | slice 1 |
| `extends.default` | `extends` and `default:` | Implemented | slice 1 |
| `extends.errors` | Unknown, circular, invalid base; extends on non-jobs | Implemented | slice 1 |
| `reference` | `!reference` resolution, circular chains, not found | Implemented | slice 1 |
| `reference.nested` | A referenced value that itself holds `!reference` | Partial (1 of 1 cases pass; needs a valid and an invalid case) | slice 1 |
| `reference.errors` | Missing, circular and malformed references | Partial (10 of 10 cases pass; needs a valid and an invalid case) | slice 1 |
| `reference.extends-order` | `!reference` resolved after `extends` | Partial (4 of 4 cases pass; needs a valid and an invalid case) | slice 1 |
| `stages.edge` | `.pre` / `.post` | Implemented | slice 1 |

### Entry tree (stage 6)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `entry.framework` | Validation passes, gating, message format (lowercasing, locations) | Partial (1 of 1 cases pass; needs a valid and an invalid case) | slice 2 |
| `entry.classification` | Reserved keys, hidden jobs, `Job` / `Bridge` / unclassifiable | Partial (1 of 1 cases pass; needs a valid and an invalid case) | slice 2 |
| `entry.regexp` | RE2 syntax of a regular expression (`coverage`, `only` / `except` refs): `\C`, the Unicode groups of the pinned RE2, what the tool cannot decide | Partial (11 of 16 cases pass; 5 of 16 cases match so far, composed, errors, jobs, stages, valid, warnings not compared) | slice 3 |
| `default.inheritance` | Top-level → `default:`, shared-object inheritance, error duplication | Implemented | slice 2 |
| `inherit` | `inherit:default`, `inherit:variables` | Implemented | slice 2 |
| `implicit-defaults` | `stage: test`, implicit `only` | Not implemented | slice 2 |
| `keyword.core` | `script` family, `stage(s)`, `image`, `services`, `variables`, `cache`, `artifacts`, `tags`, `timeout`, `retry`, `interruptible`, `environment`, `when`, `allow_failure`, `needs`, `rules`, `workflow`, `only`/`except` (structure) | Implemented | slice 2 |
| `keyword.core.root` | `Root`: allowed top-level keys, non-hash and empty configurations, reserved keys | Implemented | slice 2 |
| `keyword.core.job` | `Job`: allowed keys, `script` presence, unknown keys, job classification | Implemented | slice 2 |
| `keyword.core.hidden-job` | Hidden jobs (`.name`): a hash, never a job, usable as a base | Implemented | slice 2 |
| `keyword.core.stages` | `stages:` structure | Implemented | slice 2 |
| `keyword.core.stage` | `stage:` structure | Implemented | slice 2 |
| `keyword.core.workflow` | `workflow:` structure (`rules`, `name`, `auto_cancel`) | Implemented | slice 2 |
| `keyword.core.variables` | `variables:` at the top level and in jobs: scalars, hashes with `value`, `options`, `description`, `expand` | Implemented | slice 2 |
| `keyword.core.image` | `image:` string and hash, `entrypoint`, `pull_policy`, `docker` | Implemented | slice 2 |
| `keyword.core.services` | `services:` string and hash, `alias`, `command`, `variables` | Implemented | slice 2 |
| `keyword.core.cache` | `cache:` single and list, `key` (`files`, `prefix`), `paths`, `policy`, `when`, `unprotect`, `fallback_keys` | Implemented | slice 2 |
| `keyword.core.artifacts` | `artifacts:` `paths`, `exclude`, `expire_in`, `name`, `untracked`, `when`, `reports`, `expose_as` | Implemented | slice 2 |
| `keyword.core.environment` | `environment:` string and hash, `name`, `url`, `action`, `on_stop`, `deployment_tier`, `kubernetes` | Implemented | slice 2 |
| `keyword.core.default` | `default:` allowed keys and structure | Implemented | slice 2 |
| `keyword.core.script` | `script`, `before_script`, `after_script` structure | Implemented | slice 2 |
| `keyword.core.tags` | `tags:` structure | Implemented | slice 2 |
| `keyword.core.timeout` | `timeout:` duration (ChronicDuration) | Implemented | slice 2 |
| `keyword.core.retry` | `retry:` number and hash, `when`, `exit_codes` | Implemented | slice 2 |
| `keyword.core.interruptible` | `interruptible:` boolean | Implemented | slice 2 |
| `keyword.core.when` | `when:` allowed values | Implemented | slice 2 |
| `keyword.core.allow-failure` | `allow_failure:` boolean and `exit_codes` | Implemented | slice 2 |
| `keyword.core.needs` | `needs:` structure (names, hashes with `job`, `artifacts`, `optional`, `pipeline`) | Implemented | slice 2 |
| `keyword.core.rules` | `rules:` structure (`if`, `changes`, `exists`, `when`, `variables`, `allow_failure`) | Implemented | slice 2 |
| `keyword.core.only-except` | `only:` / `except:` structure (refs, `variables`, `changes`, `kubernetes`) | Partial (65 of 66 cases pass; 1 of 66 cases match so far, composed, errors, jobs, stages, valid, warnings not compared) | slice 2 |
| `keyword.release` | `release:` (`tag_name`, `name`, `description`, `ref`, `released_at`, `milestones`, `assets`) | Implemented | slice 3 |
| `keyword.pages` | `pages:` job keyword and `publish:` | Implemented | slice 3 |
| `keyword.coverage` | `coverage:` regular expression | Partial (18 of 22 cases pass; 4 of 22 cases match so far, composed, errors, jobs, stages, valid, warnings not compared) | slice 3 |
| `keyword.hooks` | `hooks:` (`pre_get_sources_script`) | Implemented | slice 3 |
| `keyword.id-tokens` | `id_tokens:` | Implemented | slice 3 |
| `keyword.inputs` | Job `inputs:` | Implemented | slice 3 (structure), slice 4 (typing) |
| `keyword.trigger` | `trigger:` (`include`, `project`, `strategy`, `forward`) | Implemented | slice 3 |
| `keyword.parallel` | `parallel:` number and `matrix` entry validation | Implemented | slice 3 |
| `keyword.schema` | Keys GitLab checks against a JSON schema: `run`, `image:docker`/`kubernetes`, `services:docker`/`kubernetes`, `environment:kubernetes` | Implemented | slice 3 |
| `keyword.secrets` | EE `secrets:` (the `gitlab_secrets_manager` provider is not checked) | Implemented | slice 3 |
| `keyword.identity` | EE `identity:` | Implemented | slice 3 |
| `keyword.dast-configuration` | EE `dast_configuration:` | Implemented | slice 3 |
| `keyword.manual-confirmation` | `manual_confirmation:` | Implemented | slice 3 |

### Normalisation and logical validation (stages 7–8)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `normalize.parallel` | `parallel: N` | Implemented | slice 3 |
| `normalize.matrix` | `parallel:matrix`, `needs:parallel:matrix` | Implemented | slice 3 |
| `logic.stages` | Job stage must exist and not be a reserved policy stage | Implemented | slice 2 |
| `logic.needs` | `needs` and `dependencies` checks | Implemented | slice 2 (`dependencies` and `parallel`-expanded needs: slice 3) |
| `logic.environment` | `on_stop`, `pages:publish` checks | Implemented | slice 2 (`pages:publish`: slice 3) |
| `logic.dag` | Circular `needs` | Implemented | slice 2 |

### Pipeline-creation simulation (`simulate`, needs a context)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `simulate` | Outcome, messages and created jobs with stage, `when`, `allow_failure`, `failure_reason`, `needs`, `start_in` (O4) | Partial (246 of 265 cases pass; 17 of 265 cases match so far, composed, errors, jobs, pipeline, stages, valid, warnings not compared) | slice 5 |
| `rules.job` | Job `rules`: the first match decides `when`, `allow_failure` and `variables` | Partial (23 of 27 cases pass; 2 of 27 cases match so far, pipeline not compared) | slice 5 |
| `expr` | `rules:if` expression language | Implemented | slice 5 (`include.rules` needs part of it in slice 4) |
| `rules.changes` | `changes` with `File.fnmatch`, fail-open cases | Partial (74 of 78 cases pass; 4 of 78 cases match so far, composed, errors, jobs, pipeline, stages, valid, warnings not compared) | slice 5 |
| `rules.exists` | `exists`, three glob classes, fail-open cases | Partial (15 of 17 cases pass; 2 of 17 cases match so far, composed, errors, jobs, pipeline, stages, valid, warnings not compared) | slice 5 |
| `rules.regexp` | `changes:regexp`, `exists:regexp` (Onigmo) | Partial (17 of 22 cases pass; 3 of 22 cases match so far, composed, errors, jobs, pipeline, stages, valid, warnings not compared) | slice 5 (subset) |
| `workflow.rules` | `workflow:rules` | Partial (22 of 26 cases pass; 2 of 26 cases match so far, pipeline not compared) | slice 5 |
| `only-except` | `only` / `except` policies | Implemented | slice 5 |
| `variables.precedence` | Variable sources, precedence, expansion order | Partial (40 of 49 cases pass; 9 of 49 cases match so far, pipeline not compared) | slice 5 |
| `needs.pruning` | `needs` checked against the created jobs: missing, optional, over the limit | Partial (38 of 39 cases pass; 1 of 39 cases match so far, pipeline not compared) | slice 5 |
| `variables.runtime-facts` | `CI_PIPELINE_IID` in a job rule, and rules reading other facts of the running instance | Partial (no recording shows their value) | slice 5 |
| `variables.group-scope` | `environment_scope` of group variables | Partial (a licensed GitLab is needed to calibrate it) | slice 5 |
| `simulate.merged-results` | Merged results pipelines | Partial (a licensed GitLab is needed to calibrate it) | slice 5 |

### Real-world corpus

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `corpus.gitlab-templates` | GitLab's own CI templates (`lib/gitlab/ci/templates/**`, 134 files), linted as the entry file; `merged` is compared on 116 of them (on 36 with the paths GitLab's entries rewrite in place in their jobs masked until the entry stage builds those jobs); the other 18 are unsupported: 17 include another template (`include: template:`), 1 declares `spec:` inputs | Implemented | slice 1 |

<!-- END GENERATED: compat-matrix -->

## Recorded pipelines not compared

For these recorded pipelines `simulate` leaves something undecided, so the pipeline is not
compared with GitLab's. Either the context of the case leaves out a fact a decision reads
(several cases do so on purpose; giving the fact lets the tool decide), or the tool does not
reproduce the behaviour yet.

<!-- BEGIN GENERATED: pipelines-not-compared (tools/compatgen) -->

19 of 265 recorded pipelines are not compared.

| Case | Kind | Reason |
|---|---|---|
| `rules/compare-to-non-ascii-path.txtar` | the tool does not reproduce this yet | a regular expression, or a path it is matched against, that the tool does not evaluate (`rules.regexp`) |
| `rules/regexp-look-ahead.txtar` | the tool does not reproduce this yet | a regular expression, or a path it is matched against, that the tool does not evaluate (`rules.regexp`) |
| `rules/regexp-zero-bound.txtar` | the tool does not reproduce this yet | a regular expression, or a path it is matched against, that the tool does not evaluate (`rules.regexp`) |
| `simulate/error-markup-attribute.txtar` | the tool does not reproduce this yet | the tool does not check `simulate` |
| `variables/merge-request-changes.txtar` | the context leaves the fact out | the context does not give `CI_MERGE_REQUEST_DIFF_BASE_SHA` and `CI_MERGE_REQUEST_DIFF_ID` |
| `variables/merge-request-no-changes.txtar` | the context leaves the fact out | the context does not give `CI_MERGE_REQUEST_DIFF_BASE_SHA` and `CI_MERGE_REQUEST_DIFF_ID` |
| `variables/predefined-merge-request.txtar` | the context leaves the fact out | the context does not give `CI_MERGE_REQUEST_LABELS` |
| `variables/predefined-names-api.txtar` | the context leaves the fact out | the context does not give 49 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 47 more) |
| `variables/predefined-names-merge-request.txtar` | the context leaves the fact out | the context does not give 69 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 67 more) |
| `variables/predefined-names-pipeline.txtar` | the context leaves the fact out | the context does not give 52 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 50 more) |
| `variables/predefined-names-push-branch.txtar` | the context leaves the fact out | the context does not give 50 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 48 more) |
| `variables/predefined-names-push-tag.txtar` | the context leaves the fact out | the context does not give 52 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 50 more) |
| `variables/predefined-names-schedule.txtar` | the context leaves the fact out | the context does not give 50 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 48 more) |
| `variables/predefined-names-trigger.txtar` | the context leaves the fact out | the context does not give 50 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 48 more) |
| `variables/predefined-names-web.txtar` | the context leaves the fact out | the context does not give 49 facts (`AUTO_DEVOPS_EXPLICITLY_ENABLED`, `CI_API_GRAPHQL_URL` and 47 more) |
| `variables/trigger-payload-job-token.txtar` | the context leaves the fact out | an include or a rule reads a fact the context does not give (`RUL007`) |
| `variables/trigger-payload.txtar` | the context leaves the fact out | an include or a rule reads a fact the context does not give (`RUL007`) |
| `workflow-rules/trigger.txtar` | the context leaves the fact out | the context does not give `CI_TRIGGER_SHORT_TOKEN` |
| `workflow-rules/user-not-given.txtar` | the context leaves the fact out | the context does not give `GITLAB_USER_LOGIN` |

<!-- END GENERATED: pipelines-not-compared -->

## Behaviours that must be reproduced

A naive implementation gets each of these wrong. Each one will have dedicated fixtures. The
evidence column points at the research note that documents it, with upstream `path:line`
references and, where marked there, a verified run of GitLab's code.

| Behaviour | Evidence |
|---|---|
| The raw text is split on `/^---\s+/` into at most 3 pieces before parsing. With a header and two documents, the middle one is silently dropped. | [yaml-and-interpolation.md §A3](../explanation/research/yaml-and-interpolation.md) |
| `on`, `yes`, `off`, `no` are booleans in any case, including as keys: `ON: x` under `variables:` is a validation error. | [yaml-and-interpolation.md §A4](../explanation/research/yaml-and-interpolation.md), [oracle spike](../how-to/run-the-oracle-spike.md) |
| `1.10` is the float 1.1, so a variable written `V: 1.10` has the value `"1.1"`. `010` is 8, `1:20` is 4800. | [yaml-and-interpolation.md §A4](../explanation/research/yaml-and-interpolation.md) |
| An unquoted date is an error (`Tried to load unspecified class: Date`), not a string. | [yaml-and-interpolation.md §A4](../explanation/research/yaml-and-interpolation.md) |
| `<<: *base` overwrites keys written *above* it in the same mapping. | [yaml-and-interpolation.md §A5](../explanation/research/yaml-and-interpolation.md) |
| Duplicate keys are accepted silently: last value, first position. | [yaml-and-interpolation.md §A6](../explanation/research/yaml-and-interpolation.md) |
| Included files are merged first, in order, then the including file's own content; arrays are replaced, never concatenated. | [includes.md §1.2](../explanation/research/includes.md) |
| Includes are not de-duplicated; the limit of 150 counts repeats. | [includes.md §1.4](../explanation/research/includes.md) |
| `extends:` stays in the merged YAML; bases are deep-merged in order; nesting is limited to 10. | [processing-pipeline.md §3.3](../explanation/research/processing-pipeline.md) |
| `!reference` resolves values only, never keys; it cannot index arrays; it does not flatten (flattening happens per keyword later). | [yaml-and-interpolation.md §B3](../explanation/research/yaml-and-interpolation.md) |
| One unclassifiable job (for example a misspelled top-level keyword) hides every other job's validation errors. | [processing-pipeline.md §3.6](../explanation/research/processing-pipeline.md) |
| An invalid `default:` value is reported once for `default` and once more per job. | [processing-pipeline.md §3.6](../explanation/research/processing-pipeline.md), [entries.md](../explanation/research/entries.md) |
| Entry error messages are lowercased in full, including job names; array indexes are dropped from locations. | [entries.md §1.8–1.9](../explanation/research/entries.md) |
| `only: {refs: [branches, tags]}` is added to every job unless the job has `rules` or the configuration has `workflow:rules`. | [processing-pipeline.md §3.6](../explanation/research/processing-pipeline.md) |
| `default:timeout` is ignored unless the feature flag `ci_default_timeout_inheritance` is enabled. | [entries.md](../explanation/research/entries.md) |
| `image:ports` and `services:ports` are always rejected. | [entries.md](../explanation/research/entries.md) |
| `rules:if` reads variable values unexpanded. `=~` with a pattern that does not compile silently becomes a substring test. | [rules-expressions-variables.md §2.4](../explanation/research/rules-expressions-variables.md) |
| `changes` is true when there is no diff (tags, schedules, new branches); `changes` and `exists` return true above 50,000 comparisons. | [rules-expressions-variables.md §3.3](../explanation/research/rules-expressions-variables.md) |
| CI Lint and pipeline creation differ: pipeline creation wraps the root file in a synthetic include, which changes error prefixes and include counting. | [processing-pipeline.md §6](../explanation/research/processing-pipeline.md) |

## Known differences (by design)

These differences are deliberate. Each will have an entry in
`testdata/compat/known-differences.yaml` when its fixtures exist.

| Difference | Reason | Our behaviour |
|---|---|---|
| `The parsed YAML is too big` | Depends on Ruby's `ObjectSpace.memsize_of`, which varies by Ruby version and object layout | Approximated; results near the limit are marked uncertain |
| A file that is not valid UTF-8: the entry file, a `local` or `project` include, a component | GitLab converts it before it parses it (`Gitlab::EncodingHelper#encode!`): from the encoding the ICU library guesses when its confidence is above 50, otherwise by removing the invalid bytes; a file with a null byte is kept as it is. The guess cannot be reproduced without ICU, a dependency the tool does not take. Read in GitLab's source, not observed | Not checked (`YAML010`, exit 2), in both modes. No recorded case covers it, because the oracle does not run the conversion: `TestFileNotUTF8` in `internal/engine` |
| A `remote` include that is not all ASCII, served with a `charset` other than `UTF-8`, `ISO-8859-1`, `US-ASCII` and `ASCII-8BIT`, or any `remote` include served with one that is not ASCII-compatible, such as `utf-16` | GitLab labels the file with the `charset` of the response, and Ruby reads it in that encoding. The conversion needs tables the Go standard library does not have | Not checked (`TOOL001`, `include.remote`, exit 2). Under those four, under none and under a name Ruby does not know, the file is read as GitLab reads it (fixtures `include-forms/remote-charset-*`): [charset of a remote file](lockfile.md#charset-of-a-remote-file) |
| A `remote` include that is not all ASCII, in a lockfile written before it recorded the `charset` | GitLab's reading depends on the `charset` | Not checked (`TOOL001`, `include.remote`, exit 2) until `lock --allow-network` resolves it again |
| A `remote` include whose bytes are invalid in its `charset` (`utf-8` or `us-ascii`) | GitLab crashes: splitting the file into documents raises an `ArgumentError` that nothing rescues | `pipeline` mode: the catch-all error (`INC031`). `lint` mode: not checked (`TOOL001`, exit 2) |
| A message that holds a `!!binary` string that is not valid UTF-8, on which GitLab does not crash (`needs: [!!binary "//5B"]`, for example) | The CI Lint cannot write its answer as JSON and answers HTTP 500, unless the message is a warning after the 25th, which it leaves out. With `dry_run`, which simulates pipeline creation, it answers with the message and shows each invalid byte as the character of that number (`\xFF` as `ÿ`) | `lint` mode: not checked (`TOOL001`, exit 2). `pipeline` mode: the message, with the bytes as they are. No recorded case covers it, because recordings are JSON too: `TestMessageNotUTF8` in `internal/engine` holds what GitLab 19.7.0-ee answered |
| `release` that is not a hash, or whose `released_at` or `ref` is not a string (a symbol included) | GitLab crashes: Ruby raises a `TypeError` or a `NoMethodError` that nothing rescues. Seen on GitLab 19.7.0-ee: the CI Lint answers HTTP 500, and with `dry_run`, which simulates pipeline creation, the catch-all error alone | `pipeline` mode: the catch-all error (`KEY018`). `lint` mode: not checked (`TOOL001`, exit 2) |
| An include location, of any type but `component`, that holds a null byte | GitLab crashes: `File.basename` raises an `ArgumentError` that nothing rescues, before any file of the list is read | `pipeline` mode: the catch-all error (`INC029`). `lint` mode: not checked (`TOOL001`, exit 2) |
| A null rule in an include's `rules`, or in `workflow:rules` | GitLab crashes: a `NoMethodError` that nothing rescues, even when a rule before it matches. For `workflow:rules` that is outside the code that gives the catch-all error, so there is no error message at all | `include:rules` in `pipeline` mode: the catch-all error (`INC030`); in `lint` mode: not checked (`TOOL001`, exit 2). `workflow:rules` in `simulate`: not checked |
| Input `options` that are a decimal, a boolean or, in `spec:inputs`, a `!reference` | GitLab crashes when it counts them: a `NoMethodError` that nothing rescues | `pipeline` mode: the catch-all error (`INP017`, in a job `KEY019`). `lint` mode: not checked (`TOOL001`, exit 2) |
| Non-ASCII `!!binary` path in `include:rules:exists` | GitLab crashes when the path names a variable with a non-ASCII value, or when a `**/*.<ext>` or `<dir>/` path is compared with a non-ASCII file name | `pipeline` mode: the catch-all error (`YAML011`) when the variable's own value is not ASCII. Not checked (`TOOL001`, exit 2) for the comparison, for a value that is not ASCII only through another variable, for a `regexp`, and for any path in `lint` mode |
| Non-ASCII `!!binary` item in an array input | GitLab crashes when one message joins it with other non-ASCII text, such as another item that is not an option or the input's name; otherwise it is an ordinary value | As GitLab: in `pipeline` mode the catch-all error (`YAML011`) for the crash. Not checked (`TOOL001`, exit 2) when the crash is met in `lint` mode, or when an interpolation block inserts the item itself in a larger string |
| Non-ASCII `!!binary` location of an include, with a masked variable whose value is not ASCII | GitLab masks the variables in the location of each message about the file, and crashes there. Only a raw variable can be masked with such a value | `pipeline` mode: the catch-all error (`YAML011`). `lint` mode: not checked (`TOOL001`, exit 2). A [context file](cli.md#context-file) refuses such a value, and so does the recorder, so no recorded case covers it: `TestMaskedBinaryLocation` in `internal/engine` holds what GitLab's code answered |
| `include` entry with no known subkey that holds a `!!binary` string that is not valid UTF-8 | GitLab writes the entry as JSON in its message and crashes (`JSON::GeneratorError`) | `pipeline` mode: the catch-all error (`YAML011`). `lint` mode: not checked (`TOOL001`, exit 2) |
| A valid configuration with a job whose name, script or other key of `jobs` is a `!!binary` string that is not valid UTF-8 | The CI Lint with `include_jobs=true` cannot write its answer as JSON and answers HTTP 500 | `check --format gitlab`: not checked (`TOOL001`, exit 2), no `jobs`; in `lint` mode no message either. The other formats do not print the jobs and report it valid. No recorded case covers it: `TestLintJobsNotUTF8` in `internal/cli` |
| A valid configuration whose pipeline has a job that holds a `!!binary` string that is not valid UTF-8 (`script: !!binary "//5B"`, for example), in any keyword but its name, its `stage` and its `needs` in the same pipeline | GitLab writes the definition of each job it creates as JSON and raises: the CI Lint with `dry_run` answers HTTP 500, after the errors of the jobs and before it sees that a pipeline is empty. It does the same for a `workflow:name` beside such a global variable, and, before the errors of the jobs, where non-ASCII `!!binary` text meets other non-ASCII text in a tag, a variable or `cache:key:files`. A few invalid strings (an overlong form, a surrogate, a code point above U+10FFFF) do not make it crash. What a real pipeline shows was not observed | `simulate`: not checked (`TOOL001`, exit 2), the job undecided, for every string that is not valid UTF-8. With the job left out by its rules, GitLab's answer. `check` reports the configuration valid, as the CI Lint without `dry_run` does. No recorded case covers it: `TestCrashOnInvalidUTF8` and `TestInvalidUTF8` in `internal/simulate` hold what GitLab 19.7.0-ee answered |
| A valid configuration whose pipeline has a text that is not valid UTF-8 (a `!!binary` string) and that GitLab saves in a column of its own: the name of a job, its `stage`, the name of a job it `needs` in the same pipeline (a dropped optional need included), or the `workflow:name` once its variables are expanded | The CI Lint with `dry_run` accepts it, but it does not save the pipeline. The database of GitLab 19.7.0-ee is in UTF-8 and refuses each of these in a query (`invalid multibyte character`), and the step that saves the pipeline does not rescue that error. This rests on the database's refusal: no saved pipeline was observed | `simulate`: not checked (`TOOL001`, exit 2), and the job undecided when the text is one of a job. With the job left out by its rules, GitLab's answer. No recorded case covers it: `TestNameNotUTF8` in `internal/simulate` |
| `<<: !reference [...]` | GitLab raises an uncaught `NoMethodError` (a 500) | Internal-error diagnostic |
| A key `production` (a job of that name, for example) in the merged YAML | Some GitLab processes write it `!ruby/string:ActiveSupport::EnvironmentInquirer production:` in the CI Lint's `merged_yaml`, until they are restarted; others, of the same version, write `production:` ([cause](../explanation/research/yaml-and-interpolation.md#a10-a-tagged-key-in-merged_yaml)). The key is the same text, and the jobs and their `needs` do not change. GitLab refuses the tag when that output is used as a configuration (`Tried to load unspecified class`) | Always `production:`. In an input file the tag is an error, as in GitLab (`YAML006`) |
| Remote includes | GitLab may serve them from an instance-wide cache, so even GitLab is not deterministic | Content pinned in the lockfile ([ADR-0005](../explanation/decisions/0005-explicit-external-resolution.md)) |
| `changes:regexp`, `exists:regexp` | GitLab uses Onigmo (Ruby regexps); Go has RE2 only | Patterns outside the common subset produce a `TOOL` diagnostic |
| `changes:regexp` with `compare_to` | GitLab matches the bytes of the paths Gitaly returns, not their characters: `^.t./` does not match `été/a`, and a pattern that is not ASCII raises a Ruby error. Read in the code and run on Ruby, not on a GitLab instance | When a compared path is not ASCII, the clause produces a `TOOL` diagnostic |
| An expression (`rules:if`, `only:variables`) whose 100th token is `true` or `false` directly followed by a non-ASCII letter, as in `trueé` | Both refuse the expression, for another reason: GitLab stops on the unknown lexeme, because `\b` of a Ruby regular expression knows non-ASCII letters, the tool on the limit of 99 tokens | None visible: the message is GitLab's, `invalid expression syntax`. Only the reason kept inside `internal/expr` differs |
| Regular expression timeouts | GitLab stops a Ruby regular expression after 40 s (`Regexp.timeout`), or a `changes:regexp` / `exists:regexp` match after 0.05 s; the outcome depends on the server's speed | Never times out: Go's RE2 semantics run in linear time, so the tool gives the answer GitLab would give without the limit. A `changes:regexp` or `exists:regexp` whose work could come near its limit is not evaluated (`TOOL001`) |

## Out of scope

| Area | Why | What the tool does instead |
|---|---|---|
| Running jobs | Not configuration processing | – |
| Server-side policy injection (pipeline execution policies, scan execution policies, required instance templates) | Depends on instance and group configuration | Accepts a recorded injection file; otherwise states that injections were not applied |
| Permission checks on `project` and `component` includes | Depend on the user and the instance | Assumed granted; recorded as an assumption |
| Choosing the root configuration (Auto DevOps, external project, compliance frameworks) | Server-side project settings | The root file is an explicit argument |
| Plan limits and instance settings other than defaults | Server configuration | Defaults of the pinned version; overridable with `--setting` |
