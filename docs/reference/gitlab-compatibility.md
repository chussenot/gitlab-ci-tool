---
title: "GitLab compatibility"
description: "Compatibility matrix against the pinned GitLab version, behaviours to reproduce and known differences."
audience: users, contributors
---

# GitLab compatibility

> **Target:** GitLab `19.7.0-ee` (`e550935b1397`), pinned in `gitlab-pin.yaml`
> ([ADR-0007](../explanation/decisions/0007-pin-upstream-gitlab-version.md)). Phase 0 research read `0f651619c804` (19.8.0-pre).
> **Status: slice 2.** Composition of local files (stages 1–5), the entries of the core keywords (stage 6) and the logical
> checks of stage 8 are implemented and compared against recorded GitLab results at observation point O2: `valid`, `errors`,
> `warnings` and `merged` are compared; `stages` and `jobs` (GitLab's `Result#builds`) are compared from slice 3, so a
> passing case is at most **Implemented at O2**. What the tool does not check yet is reported, not guessed
> ([What `check` does not check](cli.md#what-check-does-not-check)).

## How to read this page

A feature is in one of six states:

| State | Meaning |
|---|---|
| **Implemented** | Every compatibility fixture for the feature passes against recorded GitLab results; the feature has at least one valid and one invalid case; there is no known difference. |
| **Implemented at O2** | As **Implemented**, but some cases pass at observation point O2 only: everything they record matches except `stages` and `jobs` (GitLab's `Result#builds`, compared from slice 3). |
| **Partial** | Some fixtures pass, or known differences exist. The differences are listed. |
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
| `yaml.split` | `MultiDocYaml` regex split, header + content rule, piece-relative error lines | Partial (24 of 27 cases pass, 15 at O2) | slice 1 |
| `yaml.scalars` | Psych YAML 1.1 scalar resolution (`on`, `1:20`, `010`, `1,000`, `1.10`, …) | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `yaml.anchors` | Anchors and aliases, last definition wins, unknown anchor errors | Partial (13 of 15 cases pass, 6 at O2) | slice 1 |
| `yaml.merge-keys` | Psych `<<` semantics | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `yaml.duplicate-keys` | Last value, first position | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `yaml.typed-keys` | Non-string keys, symbolisation, `a:` / `:a:` collision | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `yaml.tags` | Explicit tags, restricted classes (`Tried to load unspecified class`) | Partial (9 of 10 cases pass, 4 at O2) | slice 1 |
| `yaml.reference-tag` | `!reference` construction and validation | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `yaml.limits.raw-size` | `The provided YAML is too big` | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `yaml.limits.parsed-size` | `The parsed YAML is too big` (Ruby `memsize_of`) | Partial (1 of 3 cases pass) | slice 1 (Partial at best) |
| `yaml.limits.depth` | Depth limit | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `yaml.errors` | Psych syntax error messages | Partial (13 of 13 cases pass, 3 at O2; needs a valid and an invalid case) | slice 1 (category and position) |
| `yaml.encoding` | BOM, CRLF, invalid UTF-8 | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `header.spec` | `spec:` header validation | Not implemented | slice 4 |
| `inputs.types` | `string`, `number`, `boolean`, `array`, options, regex | Composition matches, validation pending (6 of 6 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 4 |
| `inputs.defaults` | Defaults, rules-selected defaults | Not implemented | slice 4 |
| `interp.blocks` | `$[[ inputs.x ]]` in values and keys, type preservation, splicing | Composition matches, validation pending (2 of 2 cases match so far, errors, jobs, stages, valid not compared yet) | slice 4 |
| `interp.functions` | `expand_vars`, `truncate`, `posix_escape`, … | Not implemented | slice 4 |
| `interp.limits` | Block count, node count, node size, interpolated size | Not implemented | slice 4 |
| `spec.include` | Header-level includes for inputs | Not implemented | slice 4 |

### Includes (stage 2)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `include.local` | `include: path`, `{local:}`, lists | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `include.local.nested` | Nested includes, per-file loading | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `include.merge-order` | `{}` ← includes in order ← own content; arrays replaced; `include:` deletion rule | Partial (10 of 10 cases pass, 10 at O2; needs a valid and an invalid case) | slice 1 |
| `include.limits` | 150 includes (no de-duplication), total size | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `include.modes` | Lint (raw content) vs pipeline (synthetic wrapper include) | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `include.local.wildcard` | `*`, `**` in local paths (`File.fnmatch`) | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `include.variables` | `$VAR` expansion in locations | Not implemented | slice 4 |
| `include.rules` | `include:rules` (`if`, `exists`, `changes`) | Not implemented | slice 4 |
| `include.inputs` | `include:inputs` | Not implemented | slice 4 |
| `include.template` | `template:` from the pinned version's bundle | Not implemented | slice 4 |
| `include.project` | `project:` / `file:` / `ref:` through the lockfile | Not implemented | slice 4 |
| `include.remote` | `remote:`, `integrity:`, `cache:` through the lockfile | Not implemented | slice 4 |
| `include.component` | Components, version resolution through the lockfile | Not implemented | slice 4 |
| `include.artifact` | `artifact:` + `job:` (child pipelines) | Not implemented | slice 4 (recorded artifact only) |

### Composition before validation (stages 3–5)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `extends` | Single and multiple bases, order, nesting limit, error messages | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `extends.merge` | Deep merge of hashes, replacement of arrays and scalars | Partial (4 of 4 cases pass, 4 at O2; needs a valid and an invalid case) | slice 1 |
| `extends.multiple` | Several bases, later base wins | Partial (2 of 2 cases pass, 2 at O2; needs a valid and an invalid case) | slice 1 |
| `extends.chain` | A base that itself extends another | Partial (1 of 1 cases pass, 1 at O2; needs a valid and an invalid case) | slice 1 |
| `extends.nesting` | Nesting limit of 10 | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `extends.default` | `extends` and `default:` | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `extends.errors` | Unknown, circular, invalid base; extends on non-jobs | Implemented at O2 (stages, jobs not compared yet) | slice 1 |
| `reference` | `!reference` resolution, circular chains, not found | Partial (25 of 26 cases pass, 16 at O2; 1 of 26 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 1 |
| `reference.nested` | A referenced value that itself holds `!reference` | Partial (1 of 1 cases pass, 1 at O2; needs a valid and an invalid case) | slice 1 |
| `reference.errors` | Missing, circular and malformed references | Partial (8 of 8 cases pass, 1 at O2; needs a valid and an invalid case) | slice 1 |
| `reference.extends-order` | `!reference` resolved after `extends` | Partial (4 of 4 cases pass, 4 at O2; needs a valid and an invalid case) | slice 1 |
| `stages.edge` | `.pre` / `.post` | Implemented at O2 (stages, jobs not compared yet) | slice 1 |

### Entry tree (stage 6)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `entry.framework` | Validation passes, gating, message format (lowercasing, locations) | Partial (1 of 1 cases pass, 1 at O2; needs a valid and an invalid case) | slice 2 |
| `entry.classification` | Reserved keys, hidden jobs, `Job` / `Bridge` / unclassifiable | Partial (1 of 1 cases pass, 1 at O2; needs a valid and an invalid case) | slice 2 |
| `default.inheritance` | Top-level → `default:`, shared-object inheritance, error duplication | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `inherit` | `inherit:default`, `inherit:variables` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `implicit-defaults` | `stage: test`, implicit `only` | Not implemented | slice 2 |
| `keyword.core` | `script` family, `stage(s)`, `image`, `services`, `variables`, `cache`, `artifacts`, `tags`, `timeout`, `retry`, `interruptible`, `environment`, `when`, `allow_failure`, `needs`, `rules`, `workflow`, `only`/`except` (structure) | Partial (743 of 777 cases pass, 741 at O2; 34 of 777 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.root` | `Root`: allowed top-level keys, non-hash and empty configurations, reserved keys | Partial (180 of 188 cases pass, 175 at O2; 8 of 188 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.job` | `Job`: allowed keys, `script` presence, unknown keys, job classification | Partial (220 of 234 cases pass, 218 at O2; 14 of 234 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.hidden-job` | Hidden jobs (`.name`): a hash, never a job, usable as a base | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.stages` | `stages:` structure | Partial (24 of 25 cases pass, 24 at O2; 1 of 25 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.stage` | `stage:` structure | Partial (35 of 37 cases pass, 35 at O2; 2 of 37 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.workflow` | `workflow:` structure (`rules`, `name`, `auto_cancel`) | Partial (22 of 30 cases pass, 22 at O2; 8 of 30 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.variables` | `variables:` at the top level and in jobs: scalars, hashes with `value`, `options`, `description`, `expand` | Partial (78 of 79 cases pass, 78 at O2; 1 of 79 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.image` | `image:` string and hash, `entrypoint`, `pull_policy`, `docker` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.services` | `services:` string and hash, `alias`, `command`, `variables` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.cache` | `cache:` single and list, `key` (`files`, `prefix`), `paths`, `policy`, `when`, `unprotect`, `fallback_keys` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.artifacts` | `artifacts:` `paths`, `exclude`, `expire_in`, `name`, `untracked`, `when`, `reports`, `expose_as` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.environment` | `environment:` string and hash, `name`, `url`, `action`, `on_stop`, `deployment_tier`, `kubernetes` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.default` | `default:` allowed keys and structure | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.script` | `script`, `before_script`, `after_script` structure | Partial (179 of 187 cases pass, 178 at O2; 8 of 187 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.tags` | `tags:` structure | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.timeout` | `timeout:` duration (ChronicDuration) | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.retry` | `retry:` number and hash, `when`, `exit_codes` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.interruptible` | `interruptible:` boolean | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.when` | `when:` allowed values | Partial (24 of 25 cases pass, 24 at O2; 1 of 25 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.allow-failure` | `allow_failure:` boolean and `exit_codes` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `keyword.core.needs` | `needs:` structure (names, hashes with `job`, `artifacts`, `optional`, `pipeline`) | Partial (19 of 20 cases pass, 19 at O2; 1 of 20 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.rules` | `rules:` structure (`if`, `changes`, `exists`, `when`, `variables`, `allow_failure`) | Partial (6 of 11 cases pass, 6 at O2; 5 of 11 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.core.only-except` | `only:` / `except:` structure (refs, `variables`, `changes`, `kubernetes`) | Partial (44 of 59 cases pass, 44 at O2; 15 of 59 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 |
| `keyword.release` | `release:` (`tag_name`, `name`, `description`, `ref`, `released_at`, `milestones`, `assets`) | Implemented at O2 (stages, jobs not compared yet) | slice 3 |
| `keyword.pages` | `pages:` job keyword and `publish:` | Implemented at O2 (stages, jobs not compared yet) | slice 3 |
| `keyword.coverage` | `coverage:` regular expression | Implemented at O2 (stages, jobs not compared yet) | slice 3 |
| `keyword.hooks` | `hooks:` (`pre_get_sources_script`) | Implemented at O2 (stages, jobs not compared yet) | slice 3 |
| `keyword.id-tokens` | `id_tokens:` | Implemented at O2 (stages, jobs not compared yet) | slice 3 |
| `keyword.inputs` | Job `inputs:` | Partial (11 of 17 cases pass, 11 at O2; 6 of 17 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 3 |
| `keyword.trigger` | `trigger:` (`include`, `project`, `strategy`, `forward`) | Partial (65 of 66 cases pass, 60 at O2; 1 of 66 cases match so far, errors, jobs, stages, valid not compared yet) | slice 3 |
| `keyword.parallel` | `parallel:` number and `matrix` entry validation | Partial (48 of 97 cases pass, 48 at O2; 49 of 97 cases match so far, errors, jobs, stages, valid not compared yet) | slice 3 |
| `keyword.schema` | Keys GitLab checks against a JSON schema: `run`, `image:docker`/`kubernetes`, `services:docker`/`kubernetes`, `environment:kubernetes` | Implemented at O2 (stages, jobs not compared yet) | slice 3 |
| `keyword.secrets` | EE `secrets:` | Composition matches, validation pending (9 of 9 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 3 |
| `keyword.identity` | EE `identity:` | Composition matches, validation pending (5 of 5 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 3 |
| `keyword.dast-configuration` | EE `dast_configuration:` | Not implemented | slice 3 |
| `keyword.manual-confirmation` | `manual_confirmation:` | Implemented at O2 (stages, jobs not compared yet) | slice 3 |

### Normalisation and logical validation (stages 7–8)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `normalize.parallel` | `parallel: N` | Partial (12 of 79 cases pass, 12 at O2; 67 of 79 cases match so far, errors, jobs, stages, valid not compared yet) | slice 3 |
| `normalize.matrix` | `parallel:matrix`, `needs:parallel:matrix` | Partial (19 of 59 cases pass, 19 at O2; 40 of 59 cases match so far, errors, jobs, stages, valid not compared yet) | slice 3 |
| `logic.stages` | Job stage must exist and not be a reserved policy stage | Implemented at O2 (stages, jobs not compared yet) | slice 2 |
| `logic.needs` | `needs` and `dependencies` checks | Partial (65 of 106 cases pass, 65 at O2; 41 of 106 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 2 (`dependencies` and `parallel`-expanded needs: slice 3) |
| `logic.environment` | `on_stop`, `pages:publish` checks | Implemented at O2 (stages, jobs not compared yet) | slice 2 (`pages:publish`: slice 3) |
| `logic.dag` | Circular `needs` | Implemented at O2 (stages, jobs not compared yet) | slice 2 |

### Pipeline-creation simulation (`simulate`, needs a context)

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `expr` | `rules:if` expression language | Not implemented (118 of 120 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 5 (`include.rules` needs part of it in slice 4) |
| `rules.changes` | `changes` with `File.fnmatch`, fail-open cases | Not implemented | slice 5 |
| `rules.exists` | `exists`, three glob classes, fail-open cases | Not implemented | slice 5 |
| `rules.regexp` | `changes:regexp`, `exists:regexp` (Onigmo) | Not implemented | slice 5 (subset) |
| `workflow.rules` | `workflow:rules` | Not implemented | slice 5 |
| `only-except` | `only` / `except` policies | Not implemented | slice 5 |
| `variables.precedence` | Variable sources, precedence, expansion order | Not implemented | slice 5 |

### Real-world corpus

| Feature id | Feature | Status | Planned |
|---|---|---|---|
| `corpus.gitlab-templates` | GitLab's own CI templates (`lib/gitlab/ci/templates/**`, 134 files), linted as the entry file; `merged` is compared on 116 of them (on 36 with the paths GitLab's entries rewrite in place in their jobs masked until the entry stage builds those jobs); the other 18 are unsupported: 17 include another template (`include: template:`), 1 declares `spec:` inputs | Partial (40 of 134 cases pass, 40 at O2; 76 of 134 cases match so far, composed, errors, jobs, stages, valid, warnings not compared yet) | slice 1 |

<!-- END GENERATED: compat-matrix -->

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
| Invalid UTF-8 content | GitLab raises an uncaught `ArgumentError` (a 500) | Internal-error diagnostic |
| `<<: !reference [...]` | GitLab raises an uncaught `NoMethodError` (a 500) | Internal-error diagnostic |
| Psych syntax error wording | The vendored libyaml port is not yet proven identical to libyaml 0.2.5 on every error path | Compared by category and position until a differential fuzz run is clean ([ADR-0004](../explanation/decisions/0004-yaml-parsing-layer.md)) |
| Remote includes | GitLab may serve them from an instance-wide cache, so even GitLab is not deterministic | Content pinned in the lockfile ([ADR-0005](../explanation/decisions/0005-explicit-external-resolution.md)) |
| `changes:regexp`, `exists:regexp` | GitLab uses Onigmo (Ruby regexps); Go has RE2 only | Patterns outside the common subset produce a `TOOL` diagnostic |

## Out of scope

| Area | Why | What the tool does instead |
|---|---|---|
| Running jobs | Not configuration processing | – |
| Server-side policy injection (pipeline execution policies, scan execution policies, required instance templates) | Depends on instance and group configuration | Accepts a recorded injection file; otherwise states that injections were not applied |
| Permission checks on `project` and `component` includes | Depend on the user and the instance | Assumed granted; recorded as an assumption |
| Choosing the root configuration (Auto DevOps, external project, compliance frameworks) | Server-side project settings | The root file is an explicit argument |
| Plan limits and instance settings other than defaults | Server configuration | Defaults of the pinned version; overridable with `--setting` |
