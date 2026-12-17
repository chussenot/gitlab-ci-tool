---
title: "Processing pipeline"
description: "The order of GitLab's configuration processing stages, read from source."
audience: contributors
---

# How GitLab processes a CI/CD configuration

> Research note, Phase 0. Reference: `gitlab-org/gitlab` (CE+EE) @ `0f651619c804`
> (19.8.0-pre, 2026-12-17). `path:line` citations refer to that commit. Behaviour marked
> *(verified)* was reproduced by running GitLab's own Ruby code locally
> ([tools/oracle-spike](../../how-to/run-the-oracle-spike.md)).

This is the end-to-end sequence, with the boundaries between parsing, composition,
validation and pipeline creation. Deep dives:
[includes](includes.md), [entries (validation tree)](entries.md),
[YAML and interpolation](yaml-and-interpolation.md),
[rules, expressions and variables](rules-expressions-variables.md).

## 1. Overview

```
                    ┌──────────────────────── Gitlab::Ci::Config#initialize ─────────────────────────┐
 content ──▶ [1 load+interpolate] ─▶ [2 includes] ─▶ [3 extends] ─▶ [4 !reference] ─▶ [5 edge stages]
            Yaml::Loader              External::      Extendable      Tags::Resolver    Stages
            (per file: Psych,         Processor       (deep_merge)                       (.pre/.post)
             spec header, inputs)     (recursive)                                          │
                                                                                            ▼
                                                                  ── merged_yaml snapshot (Lint) ──
                                                                                            │
            [5b EE: required template, policy stages/jobs, dependency firewall]  (EE only)  │
                                                                                            ▼
                                   [6 Entry::Root.new + compose!]  validation + default: inheritance
                    └────────────────────────────────────────────────────────────────────────────────┘
                    ┌──────────────────────── Gitlab::Ci::YamlProcessor#execute ─────────────────────┐
                    │  [7 Normalizer: parallel / matrix]  ─▶  [8 logical validation]  ─▶  Result      │
                    └────────────────────────────────────────────────────────────────────────────────┘
                    ┌──────────────────────── Ci::CreatePipelineService chain ───────────────────────┐
                    │  … Config::Process (= all of the above) ─▶ EvaluateWorkflowRules ─▶ Seed        │
                    │      (job rules/only/except, needs, variables) ─▶ Populate ─▶ … persistence     │
                    └────────────────────────────────────────────────────────────────────────────────┘
```

`lib/gitlab/ci/config.rb:216-254` (`build_config`) runs stages 1–5;
`config.rb:60-74` builds and composes the entry tree (stage 6);
`lib/gitlab/ci/yaml_processor.rb:21-76` runs stages 7–8.

## 2. Stages

| # | Stage | GitLab code | Input → output | Error mode | Classification |
|---|---|---|---|---|---|
| 1 | Load and interpolate | `Config::Yaml::Loader#load` (`lib/gitlab/ci/config/yaml/loader.rb`), `Gitlab::Config::Loader::{MultiDocYaml,Yaml}`, `Interpolation::Interpolator` | text → Ruby Hash (symbol keys) | **raise, single error** | parsing |
| 2 | Includes | `Config::External::Processor` + `Mapper` + `File::*` | Hash → Hash without `include:` | **raise, single error** (first invalid file's first error; nested errors raise eagerly) | composition (+ I/O) |
| 3 | `extends` | `Config::Extendable` | Hash → Hash (bases deep-merged under each job; `extends:` key kept) | **raise, single error** | composition |
| 4 | `!reference` | `Config::Yaml::Tags::Resolver` | Hash with tag objects → plain Hash | **raise, single error** | composition |
| 5 | Edge stages | `Config::Stages#inject_edge_stages!` | wraps `stages:` with `.pre` / `.post` when `stages` is an array | none | composition |
| 5b | EE post-processing | `EE::Gitlab::Ci::ConfigEE#build_config` (`ee/lib/ee/gitlab/ci/config_ee.rb:29-38`) | required instance template, policy stages, scan-execution and scan-profile jobs, dependency-firewall wrappers | raise | server-side injection |
| 6 | Entry tree | `Entry::Root.new(config).compose!` (`lib/gitlab/ci/config/entry/**`, `lib/gitlab/config/entry/**`) | Hash → validated node tree; `jobs_value`, `stages_value`, `variables`, `workflow` | **collect all** errors and warnings (with gating, see §4) | validation **and** composition (`default:` inheritance, value normalisation, implicit defaults) |
| 7 | Normalize | `Config::Normalizer` (`lib/gitlab/ci/config/normalizer.rb`) | jobs → jobs with `parallel` instances expanded, `needs`/`dependencies` rewritten | errors joined into one message | composition |
| 8 | Logical validation | `YamlProcessor#run_logical_validations!` (`yaml_processor.rb:64-76`) | stage exists, `dependencies`/`needs` defined and in prior stages, duplicate needs, `on_stop`, `pages:publish`, DAG cycles; EE: reserved policy stages, `identity` | **raise at first error** | validation |
| – | Result | `YamlProcessor::Result` (`yaml_processor/result.rb`) | `build_attributes`/`build_options` per job | – | projection for seeding |

After stage 8 the configuration is fully processed. Everything else (workflow rules, job
rules, `only`/`except`, variable precedence, `needs` pruning, seeding) happens during
**pipeline creation** ([rules-expressions-variables.md §1](rules-expressions-variables.md#1-pipeline-creation-chain)),
against runtime context.

## 3. What each stage really does (essentials)

### 3.1 Load and interpolate (per file, including every included file)

- Content is split into at most two documents by the regular expression `/^---\s+/`
  *before* Psych sees it (`lib/gitlab/config/loader/multi_doc_yaml.rb`). A first document
  containing a `spec:` key is a header; the last document is the content
  (`yaml/result.rb`).
- Each document goes through `YAML.safe_load(…, permitted_classes: [Symbol, Reference],
  permitted_symbols: [], aliases: true)` (`lib/gitlab/config/loader/yaml.rb:30-35`). That
  means Psych's YAML 1.1 scalar rules: `on`, `yes`, `off`, `no` → booleans; `1.10` → `1.1`;
  aliases and `<<` merge keys allowed. Then `deep_symbolize_keys` runs. Integer and boolean
  keys stay non-symbols, and validators later react to those types *(verified:
  `variables: {ON: on}` → `jobs:…:variables:true key must be an alphanumeric string`)*.
- Size limits: raw bytes > `max_yaml_size_bytes` (2 MiB) → "The provided YAML is too big";
  parsed deep size or depth (`max_yaml_depth` 100) → "The parsed YAML is too big"; non-Hash →
  "Invalid configuration format".
- If a header exists, `spec:inputs` are validated and `$[[ inputs.* ]]` blocks are
  interpolated with the `include:inputs` (or pipeline inputs) of *this* file.
  `spec:include` (inputs-only files) is resolved first. Without a header, `$[[ ]]` is left
  untouched, and passing inputs is an error.
- **All source positions are lost here.** Everything downstream is plain hashes. GitLab
  errors therefore carry key paths, never lines (except Psych syntax errors, whose line
  numbers are relative to the split document).

### 3.2 Includes (recursive, depth-first, per file)

- The `include:` list goes through Normalizer → `include:rules` Filter → wildcard/`file:`
  expansion → variable expansion → type Matcher → Verifier (limits, fetch, **recursive**
  load+interpolate+include of each file).
- Merge: `{}` ← each included file's fully expanded hash in list order ← the including
  file's own content, using ActiveSupport `deep_merge!`. Hashes merge recursively;
  arrays, scalars and `null` replace. A key keeps the position of its **first** insertion,
  but its value comes from the **last** writer. `include:` is then deleted, *except* when
  the list resolved to zero files.
- No de-duplication: the same file can be included many times (each counts toward the
  150-include limit). No depth limit; cycles end at the include limit.
- Nested context depends on the include type: `remote`/`template` reset project, sha,
  user and variables; `project` switches repository but keeps the pipeline's variables.

### 3.3 `extends`

- Runs once over the merged document, top-level key by key in hash order. For each value
  that is a Hash with `extends:`, bases are resolved recursively, deep-merged in the
  listed order, then the job's own hash is merged on top
  (`extendable/entry.rb:89-116`). The `extends:` key itself remains in the result.
- Errors (`ExtensionError`, single): `"<key>: unknown keys in `extends` (<list>)"`,
  `"<key>: invalid base hashes in `extends` (<list>)"`, `"<key>: nesting too deep in
  `extends`"` (a chain of 12 `extends`: 11 are accepted, 12 rejected, measured on the binary), `"<key>: circular dependency detected in `extends`"`.
- Because it runs after includes, `extends` can reference jobs from any file. Because it
  runs before `!reference`, `!reference` tags are copied by `extends` as opaque values.

### 3.4 `!reference`

- Resolves `!reference [job, key, …]` tags against the post-`extends` document. Nested
  sequences produced by a reference stay nested in `merged_yaml` *(verified:
  `script: [!reference [.setup, script], make]` appears as `[[echo setup, echo more], make]`)*.
  Flattening happens later, in entries such as `Commands` (stage 6).
- Details, limits and errors: [yaml-and-interpolation.md](yaml-and-interpolation.md).

### 3.5 Edge stages

- Only when `stages:` is an array: remove `.pre`/`.post`, prepend `.pre`, append `.post`.
  When `stages:` is absent, the default list `[.pre, build, test, deploy, .post]` comes
  from the `Stages` entry default in stage 6 instead *(verified)*.

**Observation point:** CI Lint's `merged_yaml` is `@config.deep_stringify_keys.to_yaml`
taken *here*: after stages 1–5 (and EE 5b), before the entry tree. It keeps `extends:` keys
and hidden jobs, and it is `null` when stages 1–4 fail.

### 3.6 Entry tree: validation and composition are one step in GitLab

The project brief separates a *Composer* (`default`, inheritance, normalisation) from a
*Validator*. In GitLab both happen inside `Entry::Root#compose!`, and their interleaving is
observable:

- **Job classification** (`Root#filter_jobs!`, `Jobs.find_type`): reserved global keys
  (`include before_script image services after_script variables stages cache`) are never
  jobs. `default` and `workflow` **become jobs** if their value looks like one. Every other
  key is a job: hidden (`.name`), `Job` (has `script`/`run`), `Bridge` (has
  `trigger`/`needs`), or unclassifiable. A misspelled global keyword is therefore reported
  as a job: `jobs foo config should implement the script:, run:, or trigger: keyword`.
- **Two validation passes per node** (`:new` in the constructor, `:composed` after
  children). A node invalid at `:new` **never creates its children**. One unclassifiable
  job therefore hides every other job's errors *(verified)*. The `:composed` pass still runs
  on invalid nodes and can add spurious errors.
- **`default:` inheritance is shallow and by shared object.** Top-level `image`,
  `services`, `cache`, `before_script`, `after_script` are moved into `default`; a key set in
  both places aborts with one error. Each job then reuses the *same* `default` entry
  object for inheritable keys it does not specify. That object is not re-validated in the
  job's context, so its errors are reported once per path: an invalid `default:image` with
  two jobs yields every message three times *(verified)*. `key: null` in a job still
  inherits; `[]` blocks inheritance.
- **Values are normalised** (`image: x` → `{name: x}`, `needs` → `{job: [{name, artifacts,
  optional}]}`, `script` flattened, variables stringified, `environment` string → hash with
  `action: start`). **Implicit defaults** are injected: `stage: test`, `only: {refs:
  [branches, tags]}` unless `rules` or `workflow:rules` exist, `when: on_success`.
- **Messages** are `"<location> <message>"`, then **the whole string is lowercased**,
  including job names and user values. Locations drop array indexes (`jobs:a:rules:rule`).
  `retry` errors have no job path. Errors and warnings are never de-duplicated.

Full catalogue: [entries.md](entries.md).

### 3.7 Normalize and logical validation

- `parallel: N` → jobs `name i/N`; `parallel:matrix` → jobs `name: [v1, v2]` with matrix
  variables. `needs`/`dependencies` on a parallel job are rewritten to all instances (or a
  subset via `needs:parallel:matrix`).
- Logical checks raise on the **first** failure, in job order: stage existence, dependencies,
  needs (including duplicates and name length after expansion), dynamic child pipeline
  dependencies, `environment:on_stop`, `pages:publish`, then the DAG cycle check
  (`"The pipeline has circular dependencies: …"`).

## 4. Error semantics summary

| Stage | How many errors GitLab reports | Format |
|---|---|---|
| 1–4 (YAML, includes, extends, references) | exactly one; processing stops | Free text. Include errors name the file location, never the chain. Psych errors keep libyaml wording. |
| 6 (entries) | all, in tree order (own validators, then children in **declaration** order, jobs in hash order), with gating and duplication | `location message`, lowercased |
| 7 (normalize) | all normalizer errors joined with `, ` as one | free text |
| 8 (logical) | the first only | `"<job> job: …"` |
| Pipeline creation | `Config::Process` shows only `errors.first`; unexpected exceptions become `Undefined error (<correlation id>)` | – |

Different surfaces show different subsets: CI Lint shows every stage-6 error; a failed
pipeline shows only the first.

## 5. Inputs from outside the configuration

| Fact | Used by | Source in GitLab |
|---|---|---|
| Files of the project at the pipeline SHA | `include:local`, wildcards, `rules:exists` | Gitaly |
| Other projects, refs, permissions | `include:project`, `include:component`, `rules:exists:project` | DB + Gitaly |
| Remote URLs | `include:remote` | HTTP (with instance cache) |
| Templates | `include:template` | GitLab installation files |
| CI/CD Catalog | `include:component` | DB |
| CI/CD variables (`config_variables`) | include path expansion, `include:rules:if`, `expand_vars()` | DB + predefined |
| Pipeline inputs | `spec:inputs` of the root file | API / UI / trigger |
| Application settings | size, depth, include and cache limits | DB |
| Feature flags | ~15 branches across stages 1–7 | DB / defaults |
| Edition and licence | EE keys (`secrets`, `identity`, `dast_configuration`), policies | installation |

The tool reproduces these as explicit inputs ([ADR-0005](../decisions/0005-explicit-external-resolution.md),
[ADR-0007](../decisions/0007-pin-upstream-gitlab-version.md)).

## 6. Two entry points, two slightly different behaviours

- **CI Lint (static)** passes the file content directly.
- **Pipeline creation** wraps the root file in a synthetic
  `include: [{local: .gitlab-ci.yml, inputs: …}]` (`lib/gitlab/ci/project_config/**`), so the
  root file is processed as an included `File::Local`: its YAML and interpolation errors get a
  `` `.gitlab-ci.yml`: `` prefix, the wrapper is excluded from the include list and count, and
  pipeline inputs travel on the wrapper include ([includes.md §9](includes.md#9-where-include-processing-is-entered)).

The tool must let the user choose which one to emulate (`--mode lint|pipeline`), and fixtures
record which one they were recorded with.
