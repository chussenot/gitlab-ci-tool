---
title: "Source map"
description: "Where GitLab's CI/CD configuration engine lives in the gitlab-org/gitlab source tree."
audience: contributors
---

# GitLab CI/CD configuration engine: source map

> Research note, Phase 0. Reference: `gitlab.com/gitlab-org/gitlab` (CE+EE) @
> `0f651619c804` (`VERSION` 19.8.0-pre, 2026-12-17). The GitHub mirror
> `gitlabhq/gitlabhq` is CE-only and was at 19.6.0-pre (`d7b9a6176ab4`, 2026-10-23); see
> [ADR-0007](../decisions/0007-pin-upstream-gitlab-version.md).

This map lists every upstream area that takes part in CI/CD configuration processing. For
each one it gives the stage it belongs to and the Go package planned to reproduce it (see
[architecture.md](../architecture.md)). Line counts are Ruby source lines including
comments.

## 1. Configuration processing (the engine's scope)

| Area | Upstream path | Files / lines | Role | Stage | Go package |
|---|---|---|---|---|---|
| Facade | `lib/gitlab/ci/config.rb` | 1 / 325 | Builds the include context, runs `build_config` (load → includes → extends → references → edge stages), then `Entry::Root` compose; exposes `jobs`, `stages`, `normalized_jobs`, `metadata` (`includes`, `merged_yaml`) | orchestration | `engine` |
| Linter/processor | `lib/gitlab/ci/yaml_processor.rb`, `yaml_processor/{result,dag}.rb` | 3 / 507 | Runs `Config`, then logical validations (stage exists, `needs`/`dependencies`, `on_stop`, `pages:publish`, DAG cycles); `Result#build_attributes` projects jobs for seeding | validate-logic, project | `logic`, `engine` |
| Low-level YAML loader | `lib/gitlab/config/loader/{yaml,multi_doc_yaml,format_error}.rb` | 3 / – | Psych `safe_load` with aliases, size/depth limits, symbolised keys, multi-document split | load | `yamlx` |
| CI YAML loader | `lib/gitlab/ci/config/yaml/**` | 9 / 407 | Two-document files (`spec:` header + content), `!reference` tag class and resolver | load, reference | `yamlx`, `reference` |
| Interpolation | `lib/gitlab/ci/config/interpolation/**` | 17 / 1,291 | `$[[ inputs.x \| fn() ]]` templates, functions (`expand_vars`, `truncate`, `posix_escape`, …), input typing, size tracking, matrix interpolation for `needs:parallel:matrix` | load (interpolate), normalize | `interp` |
| Header | `lib/gitlab/ci/config/header/**` | 10 / 444 | `spec:` validation: `inputs`, `include` (inputs-only), `component`, `description` | load | `interp` |
| Includes | `lib/gitlab/ci/config/external/**` | 22 / 2,239 | `Processor`, `Mapper` (Normalizer → Filter → LocationExpander → VariablesExpander → Matcher → Verifier), file types (`local`, `project`, `remote`, `template`, `component`, `artifact`), `Context` (limits, expandset), include `rules` | include | `include`, `source` |
| Components | `lib/gitlab/ci/components/instance_path.rb` (+ `app/services/ci/components/fetch_service.rb`, `app/models/ci/catalog/**`) | 1 / 342 | Component address parsing, version resolution, template layout, bundles | include | `source` (component resolver) |
| Extends | `lib/gitlab/ci/config/extendable.rb`, `extendable/entry.rb` | 2 / 147 | `extends` resolution: deep-merge bases in order, nesting limit (11 `extends` accepted, 12 rejected), cycle/unknown/invalid-base errors | extends | `extends` |
| Edge stages | `lib/gitlab/ci/config/stages.rb` (+ EE `ee/lib/ee/gitlab/ci/config/stages.rb`) | 1 / 48 | Wraps `stages:` with `.pre` / `.post` (EE: reserved policy stages) | inject | `edgestages` |
| Entry framework | `lib/gitlab/config/entry/**` | 16 / ~1,500 | Generic validated config tree: `Node`, `Factory`, `Configurable`, `Attributable`, `Validatable`, `validators.rb`, `Simplifiable`, `ComposableHash/Array`, `Inheritable` | compose, validate | `entry` |
| CI entries | `lib/gitlab/ci/config/entry/**` (+ EE `ee/lib/ee/gitlab/ci/config/entry/**`, `ee/lib/gitlab/ci/config/entry/**`) | 69 / 4,004 (+ EE) | One class per keyword: `Root`, `Default`, `Workflow`, `Jobs`, `Job`, `Bridge`, `Processable`, `Hidden`, `Rules`, `Needs`, `Artifacts`, `Cache`, … ; `default:` inheritance, `inherit:` | compose, validate | `entry/keyword` |
| Normalizer | `lib/gitlab/ci/config/normalizer.rb`, `normalizer/**` | 5 / 372 | `parallel: N` and `parallel:matrix` job expansion, `needs`/`dependencies` rewriting, matrix aliases | normalize | `normalize` |
| Hidden dependencies | `gitlab_chronic_duration` gem, ActiveSupport `deep_merge`, Psych/libyaml, RE2 (`Gitlab::UntrustedRegexp`), `json_schemer` (`app/validators/json_schemas/**`) | – | Duration parsing, merge semantics, YAML 1.1, regexps, JSON-schema validation of some job keys | several | `rubycompat/duration`, `tree`, `yamlx`, `rubycompat/untrusted`, `entry` (JSON schema) |
| EE config post-processing | `ee/lib/ee/gitlab/ci/config_ee.rb`, `ee/lib/gitlab/ci/config/{required,security_orchestration_policies,security_scan_profiles,dependency_firewall}/**`, `stages_merger.rb` | 22 / ~1,300 | Server-side injection after `build_config`: required instance template, pipeline execution policy stages, scan execution policies, scan profiles, dependency-firewall wrappers | external (not reproducible offline) | – (recorded as `policy-inject`) |
| EE logical validation | `ee/lib/ee/gitlab/ci/yaml_processor.rb` | 1 / 64 | Reserved policy stages, `identity` (Google Cloud) checks | validate-logic | `logic` (partial) |

## 2. Pipeline creation (simulation scope, [ADR-0009](../decisions/0009-scope-config-processing-vs-pipeline-simulation.md))

| Area | Upstream path | Files / lines | Role | Go package |
|---|---|---|---|---|
| Service | `app/services/ci/create_pipeline_service.rb` | 1 | Defines the 38-step chain | `simulate` |
| Chain | `lib/gitlab/ci/pipeline/chain/**` | 42 / 2,769 | `Config::Content` → `Config::Process` (**`YamlProcessor` runs here**) → `EvaluateWorkflowRules` → `Seed` → `Populate`… | `simulate` |
| Seeds | `lib/gitlab/ci/pipeline/seed/**` | 7 / 732 | Per-job rule evaluation, `needs` checks, variable expansion, stage emptiness | `simulate` |
| Expression language | `gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/**` (lexer, lexemes, token; extracted gem) + `lib/gitlab/ci/pipeline/expression/{parser,statement}.rb` | 26 / 839 + 2 / 149 | `rules:if` grammar and evaluation | `expr` |
| Rules | `lib/gitlab/ci/build/rules.rb`, `build/rules/**` | 7 / ~700 | Rule matching, `if`/`changes`/`exists` clauses, `when`, attributes | `rules` |
| only/except | `lib/gitlab/ci/build/policy/**` | 5 / 160 | `refs`, `variables`, `changes`, `kubernetes` | `rules` |
| Variables | `lib/gitlab/ci/variables/**`, `lib/expand_variables.rb` | 18 / ~1,630 | Collections, precedence builder, `config_variables`, sorting and expansion | `vars` |
| Project config sources | `lib/gitlab/ci/project_config.rb`, `project_config/**` | 8 / ~330 | Chooses the root config (repository, Auto DevOps, remote, other project, bridge) and **wraps it in a synthetic include** | `simulate` |
| Lint | `lib/gitlab/ci/lint.rb`, `lib/api/lint.rb`, `app/graphql/resolvers/ci/config_resolver.rb`, `app/graphql/mutations/ci/lint.rb` | – | Static lint vs `dry_run` vs the new chain-based lint | (oracle surfaces) |

## 3. Reference material (not executed by the engine)

| Area | Upstream path | Use for us |
|---|---|---|
| JSON schema | `app/assets/javascripts/editor/schema/ci.json` (130 KB) + `spec/frontend/editor/schema/ci/yaml_tests/**` (35 positive, 49 negative) | Keyword descriptions, editor hints. **Not a validity oracle**: GitLab's Ruby validator rejects 17 of the 35 positive fixtures. |
| Templates | `lib/gitlab/ci/templates/**` (134 files) | `include:template` content (vendored per GitLab version), and a valid real-world corpus |
| Specs | `spec/lib/gitlab/ci/config/**`, `spec/lib/gitlab/config/**` (145 files, ~30.5 kLOC), `spec/lib/gitlab/ci/yaml_processor_spec.rb` (4,369 lines) | Mined dynamically for test inputs ([testing.md](../testing.md)) |
| Feature flags | `config/feature_flags/**`, `ee/config/feature_flags/**` | Defaults for the settings table ([ADR-0007](../decisions/0007-pin-upstream-gitlab-version.md)) |
| Limits | `db/structure.sql` (application settings and plan limits defaults), `app/models/plan_limits.rb`, `doc/administration/instance_limits.md` | Default limits ([oracles-and-prior-art.md §5](oracles-and-prior-art.md#5-instance-limits-relevant-to-config-processing)) |
| Docs | `doc/ci/yaml/**`, `doc/ci/inputs/**`, `doc/ci/components/**`, `doc/ci/variables/**` | Intended behaviour. Sometimes diverges from code (component version precedence, `**/` wildcard). CC BY-SA 4.0. |
| Extracted gem | `gems/gitlab-ci-config/` | GitLab's own extraction of CI config code into a Rails-free gem (expression lexer so far). Watch it: it may become a ready-made oracle. |

## 4. Size of the problem

The configuration-processing scope (§1, CE) is about **10,700 lines of Ruby in 157 files**,
plus about 1,300 lines of EE code, of which most is server-side policy injection outside our
scope. The simulation scope (§2) adds about 6,000 lines. The parts that are hardest to
reproduce are not the largest. They are the hidden dependencies (Psych YAML 1.1 behaviour,
`ChronicDuration`, Ruby `File.fnmatch`, Onigmo regexps for `changes:regexp`) and the
server-state lookups (Gitaly, catalog, permissions).
