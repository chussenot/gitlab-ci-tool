---
title: "Oracles and prior art"
description: "Candidate oracles, test corpora and existing tools, and what each can prove."
audience: contributors
---

# Oracles, test corpora and prior art

> Research note, Phase 0. Reference: `gitlab-org/gitlab` @ `0f651619c804` (19.8.0-pre, 2026-12-17).
> Confidence markers: **[H]** read in code or executed; **[M]** docs or inference with support; **[L]** plausible, unverified.


- GitLab source examined: `gitlab-org/gitlab` at `0f651619c804` (2026-12-17, `VERSION` = `19.8.0-pre`, `.ruby-version` = `3.4.13`). All `file:line` references point at that commit.
- Spike code (Ruby oracle): [`tools/oracle-spike/`](../../../tools/oracle-spike/) in this repository.
- Confidence: **[H]** = read in code or run here; **[M]** = docs or inference with some support; **[L]** = plausible but not verified.

---

## 0. Summary of findings

1. **I ran GitLab's real `Gitlab::Ci::YamlProcessor` locally, without Rails, a database or Docker.** It took about 20 minutes of stub work: Zeitwerk loads the read-only checkout's `lib/`, plus about 70 stub definitions. The harness ran 134 of GitLab's own CI templates, **including `include: template:` resolution**, in **2.8 s in one process**. None crashed. 111 came out valid and 23 invalid; every invalid one is a fragment that expects a host config to supply stages or jobs. It produces the *same* `builds` / `stages` / `errors` / `merged_yaml` that CI Lint exposes, plus the full normalized job hash that the API does not expose. **[H]** This makes a pinned, in-process Ruby oracle the cheapest high-fidelity option.
2. **GitLab already supports running this code without Rails.** 77 of 145 config spec files use `spec/fast_spec_helper.rb`, which sets up Zeitwerk outside Rails (`spec/rails_autoload.rb`), injects EE modules and turns on `IN_MEMORY_APPLICATION_SETTINGS`. A production harness should reuse that bootstrap rather than my hand-written stubs. **[H]**
3. **CI Lint's `merged_yaml` is post-include, post-`extends`, post-`!reference` and post-`.pre`/`.post` injection, but it keeps the `extends:` keys and hidden jobs** (`lib/gitlab/ci/config.rb:190-195`, `216-254`; confirmed in the spike output and in the doc example at `doc/api/lint.md:72`). The API's `jobs` list has only 12 fields. Rules, variables, image, cache, artifacts and so on are missing. To see normalized job attributes, a Ruby-side oracle is required. **[H]**
4. **There are four API code paths, and they are not equivalent.** REST POST, REST GET and GraphQL `ciConfig` use `legacy_validate` (static `YamlProcessor`). The newer GraphQL `ciLint` mutation uses `validate`, which runs `CreatePipelineService` with `linting: true` and stops at `StopLinting`. That path includes security-policy and pipeline-execution-policy steps. `dry_run` runs the chain until `StopDryRun` (`lib/gitlab/ci/lint.rb:57-69,131-158`; `app/services/ci/create_pipeline_service.rb:13-50`). **[H]**
5. **Docker:** the daemon is not running by default, but `dockerd` is installed. I started it as root (cgroup v1, overlayfs) and `hello-world` ran. The GitLab image is about 1.4 to 1.7 GB compressed. Docker Hub answered **429** once to an anonymous manifest request. This host has 4 vCPU and 15.7 GiB of RAM; GitLab's baseline is 8 vCPU and 16 GB, with 8 GB as the memory-constrained minimum. **A pinned GitLab EE container is feasible here but heavy.** It is worth running as a periodic calibration oracle, not as the per-test oracle. **[H]/[M]**
6. **No existing tool both reimplements GitLab semantics and shows fidelity, and none offers node-level provenance.** Tools that are faithful (glab, the VS Code extension, gitlab-ci-verify, plumber) send the config to a GitLab server. Tools that run offline (gitlab-ci-local, gitlab-ci-ls, gitlab-ci-verify's "virtual YAML") approximate the semantics and have documented deviations. **[H]** for the tools I read; **[M]** for the ones I only searched.
7. **Corpus licensing differs by directory.** `lib/` and `spec/` are MIT. `doc/` is **CC BY-SA 4.0**. `ee/` is under the **EE licence** (`LICENSE`, `ee/LICENSE`). Fixtures copied from `doc/` or `ee/spec` need a decision before they go into the repo. **[H]**

---

## 1. CI Lint as an oracle

### 1.1 Surfaces

| Surface | Entry point | Lint method | Engine |
|---|---|---|---|
| `POST /projects/:id/ci/lint` | `lib/api/lint.rb:107-116` | `legacy_validate(content, dry_run:, ref:)` | static: `YamlProcessor` (`lib/gitlab/ci/lint.rb:160-186`); dry_run: `CreatePipelineService(dry_run: true)` (`:131-144`) |
| `GET /projects/:id/ci/lint` (lints the repo's own `.gitlab-ci.yml`) | `lib/api/lint.rb:57-80` | `legacy_validate`, with `sha` set to the commit, so `verify_project_sha` applies | same |
| GraphQL `ciConfig` query (legacy) | `app/graphql/resolvers/ci/config_resolver.rb:43-58` | `legacy_validate(content, dry_run:)`. It has a `sha` argument and an experimental `skipVerifyProjectSha` argument (`:35-41`) | same |
| GraphQL `ciLint` mutation (new, `CiConfigV2`) | `app/graphql/mutations/ci/lint.rb:39-55` | `validate(content, dry_run:, ref:)` | static: `CreatePipelineService(linting: true)` stops at `Chain::StopLinting` (`lib/gitlab/ci/lint.rb:146-158`, `create_pipeline_service.rb:26`); dry_run: same as above |
| Pipeline editor (web): Validate / Full configuration / Visualize tabs | uses `ciConfig` / `ciLint` | — | — |
| `glab ci lint`, `glab ci config compile` | `internal/commands/ci/config/compile/compile.go:104-128` (glab repo) | REST POST; prints `merged_yaml` | — |

The comment at `lib/gitlab/ci/lint.rb:55-56` says `legacy_validate` is scheduled for removal (issue 543727). In the long run, the `ciLint` mutation's pipeline-chain path is GitLab's intended semantics. **[H]**

### 1.2 What each surface returns

`Gitlab::Ci::Lint::Result` (`lib/gitlab/ci/lint.rb:10-33`) has `jobs, merged_yaml, errors, warnings, includes, timed_out`. `valid?` means `errors.empty?`.

- **REST entity** (`lib/api/entities/ci/lint/result.rb:8-18`): `valid`, `errors[]`, `warnings[]`, `merged_yaml` (string), `includes[]`, and `jobs[]` only when `include_jobs=true`.
  - `includes[]` items (`lib/api/entities/ci/lint/result/include.rb:9-28`): `type`, `location`, `blob`, `raw`, `extra`, `context_project`, `context_sha`. The internal `:project` type is renamed to `file` in REST output.
- **Static `jobs[]`** (`lib/gitlab/ci/lint.rb:206-232`): `name, stage, before_script, script, after_script, tag_list, only, except, environment` (the name only), `when, allow_failure, needs` (= `needs_attributes`). Jobs come out grouped by stage, and the list is empty unless the config is valid.
- **dry_run `jobs[]`** (`:188-204`) has fewer fields: `name, stage, before_script, script, after_script, tag_list, environment, when, allow_failure`. There is **no `only`/`except`/`needs`**. The list contains only the jobs whose rules matched for the simulated push on `ref`.
- **GraphQL** (`config_resolver.rb:62-108`, `mutations/ci/lint.rb:59-105`, `app/graphql/types/ci/config/job_type.rb`): `status, errors, warnings, mergedYaml, includes, stages{name, groups{name, size, jobs{name, groupName, stage, needs, allowFailure, before/script/afterScript, only, except, when, tags, environment}}}`. Jobs are grouped with `Gitlab::Utils::Job.group_name`, so you can see how `parallel` and `matrix` jobs are grouped.
- **Warnings** are capped at `Gitlab::Ci::Warnings::MAX_LIMIT = 25` (`lib/gitlab/ci/warnings.rb:4`).
- **`merged_yaml`** is `@config.deep_stringify_keys.to_yaml` (`lib/gitlab/ci/config.rb:190-195`). `@config` is the hash after YAML load and inputs interpolation, `External::Processor` (includes), `Extendable`, `Tags::Resolver` (`!reference`), and `Stages#inject_edge_stages!` (`:216-254`). Details:
  - Included content is deep-merged **under** the local file (`external/processor.rb:51,57`), and the `include` key is removed (`:60-61`).
  - The `extends:` key **stays** on each job, and hidden jobs stay too (confirmed in the spike output and in `doc/api/lint.md:72`).
  - `.pre` and `.post` are added only when `stages:` is an array (`config/stages.rb:24-29`).
  - Formatting is Ruby Psych's emitter, e.g. `- ".pre"` and `".base":`.
  - When YAML loading, includes, `extends` or `!reference` raise, `@config` is nil, so **`merged_yaml` is null** (`yaml_processor.rb:35-40`, `config.rb:76-80`).
- **Error cardinality:** Entry validation reports *all* entry errors (`Entry::Root#errors`). The logical validations in `YamlProcessor` (stage exists, needs and dependencies, environment `on_stop`, cycles) **raise on the first error only** (`yaml_processor.rb:21-41,64-93`). `ConfigError`s (YAML syntax, includes, extends, `!reference`) are also single-message.

### 1.3 Parameters (`lib/api/lint.rb:43-54,99-104`, `doc/api/lint.md`)

- POST takes `content` (required), `dry_run` (default false), `include_jobs` (default false) and `ref` (the dry-run ref; defaults to the default branch).
- GET takes `content_ref` (deprecated alias `sha`; default is the HEAD SHA of the default branch), `dry_run`, `dry_run_ref` (deprecated alias `ref`) and `include_jobs`.
- Static POST resolves `include:local` against `project.repository.commit` (the HEAD of the default branch) (`lint.rb:52`). To test local includes, push the files to the default branch of a scratch project.
- `doc/api/lint.md:24,53` still shows `?include_merged_yaml=true`. That parameter no longer exists; `merged_yaml` is always returned. Stale docs. **[H]**

### 1.4 Authentication and permissions

- **POST**: `authorize! :create_pipeline` (`lib/api/lint.rb:108`), which means Developer or higher on the project. A token with scope `api`, or `ai_workflows` for POST (`:8-10`), works. An anonymous POST to a public project gets 403 (`spec/requests/api/lint_spec.rb:950-970`).
- **GET**: `authorize_read_code!`. Anonymous access works only if `ci_lint_api_require_authentication` is false (the default, `app/models/application_setting.rb:660`) or the ops flag `ci_lint_allow_unauthenticated_override` is on for the root namespace (`lib/api/lint.rb:20-23,60-62`). An authenticated web session without an API token gets 401 (`:66`). The doc says CI job tokens are rejected when the setting is on (`doc/api/lint.md:205-208`).
- **GraphQL `ciConfig`** requires an API token (`config_resolver.rb:46`), and both GraphQL surfaces require `create_pipeline`.
- **Practical consequence:** using gitlab.com as an oracle needs a PAT and a project where we are Developer or higher. We do not have a token, so gitlab.com cannot be used from here at all.

### 1.5 Rate limits

- Rule `ci_lint`: per user, per minute, limit = `ci_lint_limit_per_user` (`lib/gitlab/application_rate_limiter/labkit_adapter/supported_rate_limits.rb:242-248`). The self-managed default is **0, meaning unlimited** (`application_setting.rb:1692`). **GitLab.com: 400 requests per minute per user** (`doc/user/gitlab_com/rate_limits.md:237`). When throttled, REST returns 429 with `retry_after` (`lib/api/lint.rb:12-17`).
- All anonymous callers share one counter (`application_rate_limiter.rb:16,432`).
- Pipeline creation is limited separately (25/min per project, user and SHA on .com). That only matters for dry_run, and `RateLimit` skips the check when linting (`chain/limit/rate_limit.rb:56`). **[M]**

### 1.6 Is the API enough for each comparison?

| Comparison | Sufficient? | Notes |
|---|---|---|
| (a) validity and error messages | **Mostly yes** | Messages are exact strings. Caveats: logical validation stops at the first error. YAML syntax messages are libyaml/Psych text, e.g. `(<unknown>): did not find expected ',' or ']' while parsing a flow sequence at line 2 column 11`, which a Go YAML parser will not reproduce byte-for-byte. The 2 s/30 s timeouts and include fetch errors depend on the environment. Static and dry_run give different error sets, and `ciLint` adds policy-chain errors. |
| (b) merged YAML after includes, `extends` and `!reference` | **Yes, structurally** | Compare the *parsed* `merged_yaml`, not the text. Watch for: the leftover `extends` keys, hidden jobs, injected `.pre`/`.post`, anchors already expanded, Psych typing of scalars, symbol keys stringified, and key order (Ruby hash insertion order after `deep_merge`). Null on fatal errors. |
| (c) per-job normalized attributes | **No** | Only 12 fields are exposed. You cannot see rules, variables, image, services, cache, artifacts, retry, parallel, timeout, interruptible, `inherit` effects, `default:` propagation, `scheduling_type`, `needs` artifacts/optional flags in dry_run, or `id_tokens`. The full structure is `YamlProcessor::Result#build_attributes` / `build_options` (`lib/gitlab/ci/yaml_processor/result.rb:152-206`), which only a Ruby-side oracle can dump. |

### 1.7 Not observable through any API

- `default:` and `inherit:` application, `only`/`except` defaults (the spike shows `only: {refs: [branches, tags]}` injected when there are no rules), normalization of `needs` (`{name, artifacts, optional}`), `image` and `services` hash forms, root-variable inheritance, matrix variable injection into `job_variables`, and `parallel` totals and instance numbers.
- `extends` resolution is visible **only** through `merged_yaml`, and the `extends:` key remains. The *order* of `extends` merging is visible only through the merged values.
- `!reference` resolution and anchors: merged only. Interpolation (`$[[ inputs ]]`): merged only. The `spec:` header is stripped.
- Provenance: the API reports which files were included (`includes[]`), but not which node came from which file, `extends` parent or `!reference`.
- Static lint does not evaluate rules, workflow or seeds. dry_run does, but for push events on one ref only.

---

## 2. Local authoritative oracles

### 2a. GitLab CE/EE in Docker

- **Host:** `docker` CLI 29.9.3 with no daemon running (`/var/run/docker.sock` was missing). `dockerd`, `containerd` and `runc` are installed and we are root. I started `dockerd` with an isolated `--data-root`. It came up (cgroup v1, overlayfs, 4 CPUs, 15.71 GiB) and `docker run hello-world` worked. Then I stopped it. **[H]**
- **Image size** from the Docker Hub tag API: `gitlab/gitlab-ce:19.6.4-ce.0` is 1.40 GB compressed, 19.5.11 is 1.67 GB and 19.4.13 is 1.53 GB (tags dated 2026-12-15). Uncompressed is about 3.5 to 4 GB **[M]**. An anonymous `HEAD` on the `gitlab/gitlab-ce:latest` manifest returned **429 Too Many Requests**, so pulls should be authenticated or mirrored. **[H]**
- **Requirements:** 8 vCPU / 16 GB baseline, and at least 8 GB in a memory-constrained setup (`doc/install/requirements.md:30-43`, read with `git show`); `--shm-size 256m`. Initialization "may take a long time" (`doc/install/docker/installation.md:308-316`); typically 3 to 6 minutes before it is healthy **[M]**. This host has 4 vCPU and about 15.7 GiB, enough in memory-constrained mode (Puma single mode, low Sidekiq concurrency, Prometheus off). Expect slow first boot. CI runners would need about 8 GB or more.
- **How to drive it** (recommended): use **`gitlab-rails runner` with a batch script** rather than HTTP only. Rails boots once (30 to 60 s **[M]**), then the script processes N fixtures and calls `Gitlab::Ci::YamlProcessor.new(content, project:, user:, sha:).execute` and `Ci::CreatePipelineService#execute(:push, dry_run: true, content:)`. It dumps the full `build_attributes`, which is more than REST gives. Bootstrap by seeding root, a PAT and a scratch project through the runner. Use REST POST `/ci/lint` as a cross-check of the public surface.
- **Edition:** use **`gitlab/gitlab-ee` without a licence**; it behaves as Free tier. gitlab.com runs EE code, and EE adds job keys such as `secrets`, `identity`, `dast_configuration` and pages `path_prefix` (`ee/lib/ee/gitlab/ci/config/entry/job.rb` and others). With CE semantics the spike rejected the schema's positive `secrets.yml` fixture with `config contains unknown keys: secrets`. **[H]**
- **What only this oracle covers:** `include:project`, `include:component` and `include:remote` against real repositories and permissions, `rules:exists` and `changes` against real trees, dry_run seeding, limits enforced in the chain, and the real libyaml shipped with omnibus.
- **Version alignment:** the latest stable on Hub is 19.6.4, but the checkout is `19.8.0-pre` (master). Pin the source checkout and the image to the **same release tag**.

### 2b. Running GitLab's Ruby directly (the spike)

#### How entangled the code is (`lib/gitlab/ci/config/**`, `lib/gitlab/config/**`, `lib/gitlab/ci/config.rb`: 157 files, about 10.7 kLOC; plus 22 EE files)

| Dependency | Where | Impact on a pure harness |
|---|---|---|
| ActiveRecord models | `::Ci::Pipeline.new` in `config.rb:44` (only for predefined variables and context); `::Ci::Build.failure_reasons` (`entry/retry.rb:61`); `::Ci::PipelineMetadata.auto_cancel_*` enums (`entry/auto_cancel.rb:12-13`); `::Ci::JobArtifact::EXPOSED_PATH_REGEX` (`entry/artifacts.rb:38-41`); `::Ci::BuildNeed::MAX_JOB_NAME_LENGTH` (`yaml_processor.rb:157`); `Project::MAX_BUILD_TIMEOUT` (`entry/timeout.rb:14`) | Constants and enums only, so they can be stubbed. The enums should be *generated* from `app/models/concerns/enums/**` to stay exact. |
| `::Ci::Inputs::Builder` / `RulesEvaluator` | `entry/job.rb:77`, `entry/base_input.rb:27`, `interpolation/inputs.rb:9`, `header/inputs/validator.rb:9` | `app/` code, but plain Ruby. Load it via Zeitwerk on `app/services` or `app/models`. Not exercised in the spike. |
| Feature flags | 8 call sites (`interpolation/interpolator.rb:110`, `feature_flags.rb:31`, `external/file/{local:187,base:161,project:161}`, `config/entry/validators.rb:176`, `config.rb:68,306`), about 15 distinct flags | Stub from `config/feature_flags/**/*.yml` `default_enabled`. **Behaviour-changing flags default to off on self-managed but may be on for gitlab.com** (`gitlab_com_derisk`/`beta`): `ci_parallel_matrix_value_alias`, `ci_inputs_default_interpolation`, `ci_default_timeout_inheritance`, `ci_limit_spec_inputs_count`, `ci_validate_spec_input_rules`, `increase_ci_cache_key_files_limit`, `ci_check_limits_during_job_normalization`, `ci_config_skip_unneeded_composed_validation`, … Flag state must be part of every fixture stamp. |
| `Gitlab::CurrentSettings` | `config/loader/yaml.rb:87-96`, `external/context.rb:69-71`, cache count limit | Stub with the defaults from `db/structure.sql` (§5). GitLab has an official `IN_MEMORY_APPLICATION_SETTINGS=true` mode (`spec/fast_spec_helper.rb`). |
| `Rails.cache`, Redis, `SafeRequestStore` | `external/file/remote.rb:67-69`, `external/cached_content_fetcher.rb:73`, `external/file/project.rb:93,105`, `validators.rb:175` | Only on `include:remote` and `include:project` paths, or pass-through. |
| Gitaly / repository | `external/context.rb:80,86`, `external/file/local.rb`, `project.rb`, `component.rb:94` (`::Ci::Components::FetchService`) | Needs a fake `project.repository` (blob_data_at, tree, ls_files) for `include:local`/`include:project`/`rules:exists`. Components need the catalog: hard. |
| `Gitlab::HTTP` | `external/file/remote.rb` | Stub, or serve fixtures through a local HTTP server. |
| JSON schema validator | `entry/job.rb:37-42` → `app/validators/json_schema_validator.rb` | Load the app file and the `json_schemer` gem. |
| `ChronicDuration`, RE2, `UntrustedRegexp` | duration and regexp validators | Real gems: `gitlab_chronic_duration`, `re2`. |
| Rails URL helpers | `entry/reports.rb:88` (one error message) | Stub. |
| Psych monkey-patch | none at v19.7.0: `config/initializers/psych_parser.rb` and `lib/gitlab/patch/psych_parser.rb` (the `%TAG` guard) no longer exist | Nothing to load. Older GitLab releases had it. |
| EE overrides | `prepend_mod_with` in 9 places; `ee/lib/ee/gitlab/ci/config/{entry/job,needs,need,stages,external/...}.rb`, `ee/lib/ee/gitlab/ci/yaml_processor.rb` | Load `config/initializers/0_inject_enterprise_edition_module.rb`, as `spec/rails_autoload.rb` does. My spike no-ops it, i.e. CE. |

#### Spike: what I did and what happened (about 20 minutes, now in `tools/oracle-spike/`)

1. `gem install --user-install` of activesupport/activemodel 8.0.5.2 (Gemfile.lock pins 8.0.5.2), zeitwerk 2.6.18, re2 2.29.0, actionview, oj, nokogiri, toml-rb, yajl-ruby, batch-loader (the `gitlab-utils` dependencies), json_schemer (2.5.0; the lock pins 2.4.0), gitlab_chronic_duration 0.13.0 and gitlab-chronic 0.10.6. All installed in about 35 s.
   - Pitfall: the rubygems package **`gitlab-safe_request_store` 0.0.0 is a placeholder that raises `"Reserved for GitLab"`**. I uninstalled it. Use the in-tree `gems/gitlab-safe_request_store` instead.
2. `boot.rb`: requires `gems/gitlab-utils/lib/gitlab/utils/all`, then sets up a Zeitwerk loader on `lib/` and `gems/gitlab-ci-config/lib`. `stubs.rb` (149 lines, about 70 definitions) holds the stubs from the table above.
3. `harness.rb` drives the pipeline by hand: Loader, Extendable, Resolver, Stages, `Entry::Root#compose!`, Normalizer.
4. `harness2.rb` and `masstest.rb` drive **the real `Gitlab::Ci::YamlProcessor.new(content, logger:).execute`** with a fake `::Ci::Pipeline` (no project). Results:
   - `cases/basic.yml` (stages, variables, `extends`, `!reference`, `needs`, `parallel:matrix`, `rules`) is valid and produces full `builds`, e.g. `"test: [linux]"` with `job_variables:[{OS:linux}]`, `needs_attributes:[{name:build,artifacts:true,optional:false}]`, `scheduling_type: dag` and `options.parallel.total=2`. One run, boot included, takes 0.86 s.
   - Error cases reproduce GitLab messages: `job2: unknown keys in \`extends\` (.nope)`, `retry max must be less than or equal to 2`, `job1 job: chosen stage nostage does not exist; available stages are .pre, build, .post`, and the Psych syntax error text.
   - **All 134 `lib/gitlab/ci/templates/**/*.yml`** ran with no crashes after the stubs were added: 111 valid and 23 invalid (17 with a missing stage, 6 with no visible job; all are fragments). That includes `Auto-DevOps.gitlab-ci.yml` with nested `include: template:`. Total wall time was **2.78 s** in one process.
   - The 35 positive JSON-schema fixtures gave 16 valid, 17 invalid and 2 crashes. The crashes are long-tail stubs: `Enums::Ci::CommitStatus` for `retry`, and `project.commit` for `include:project`.
5. **What blocked or remains:** EE injection (not attempted); `include:local`/`project`/`component` need a fake repository and catalog; flag state is only `default_enabled`; my `failure_reasons` list is hand-copied and abridged; the Psych patch is not loaded; the installed Ruby is 3.3.6 with psych 5.1.2, while GitLab pins 3.4.13, whose psych is 5.2.x. The `Psych` and `libyaml` versions both matter for edge cases and messages. This host links the system `libyaml-0.so.2`; omnibus ships its own libyaml.

#### Verdict

**Feasible and cheap** **[H]**. The no-include and template-include paths already work. `include:local` with a fake repository is a small addition **[M]**. `include:project`/`remote` can be served from a fixture-backed fake repository and HTTP stub **[M]**. `include:component` (catalog and DB) and dry_run (pipeline chain, seeds, DB) are **not** practical without Rails and Postgres. Use Docker for those.

The productionised form should be:

- a container with **Ruby 3.4.13**, a **GitLab source checkout at a release tag**, and `bundle install` from GitLab's own Gemfile.lock (exact gem versions);
- a runner bootstrapped the way `spec/fast_spec_helper.rb` and `spec/rails_autoload.rb` are (Zeitwerk, EE injection, in-memory settings);
- the needed initializers (the Psych patch);
- a fake repository and HTTP layer;
- a long-lived process that reads fixtures as JSONL. Throughput is tens to hundreds of configs per second, enough for differential fuzzing.

---

## 3. Test corpora

### 3a. GitLab's own specs

| Set | Size | Style |
|---|---|---|
| `spec/lib/gitlab/ci/yaml_processor_spec.rb` | 4,369 lines; about 301 `it`/`it_behaves_like`/`include_examples`; 312 contexts; 127 `YAML.dump(...)` calls and 32 heredocs; 110 uses of `it_behaves_like 'returns errors', '<exact message>'` | Configs are Ruby hashes assembled through nested `let` overrides, then passed to `YAML.dump`. Expectations are `eq(...)` on `builds` hashes, exact strings, regexes, and strings interpolated from Ruby constants (e.g. `Gitlab::Regex.environment_name_regex_message`). 35 lines use `create(`, `let_it_be` or `project`. |
| `spec/lib/gitlab/ci/config/**` and `spec/lib/gitlab/config/**` | 145 files, 30.5 kLOC, about 2,559 example lines, 58 `where` tables. By directory: entry 64, external 22, interpolation 16, header 10, yaml 7, normalizer 3 | Mostly entry-level unit tests: `described_class.new(config)` then `entry.errors`. **77 files use `fast_spec_helper` (no Rails)**; 68 use full `spec_helper`. About 115 of 145 have no obvious factory or DB use. |
| Distinct validation messages appearing in those specs | about 236 (regex estimate) | Useful as a message catalogue to check our wording against. |

**Can it be extracted mechanically?** Static extraction is **poor**, because inputs are composed across nested `let`s and many outputs are Ruby expressions. **Dynamic harvesting is good:**

1. Run the `fast_spec_helper` specs, plus `yaml_processor_spec` where possible, under the Ruby oracle bootstrap.
2. Prepend a recorder to `Gitlab::Ci::YamlProcessor#execute`, `Gitlab::Ci::Config#initialize`, `Extendable#to_hash` and `Tags::Resolver#to_hash` that writes every (input, output, error) tuple to JSONL.
3. Re-label those tuples as fixtures; the outputs are GitLab's actual results.

This turns about 2.5k examples into thousands of fixtures without hand translation. Entry-level specs, e.g. `Entry::Job.new(hash)`, map to our per-node validators but need a node-level API on our side. Spec files are MIT.

### 3b. The JSON schema and its fixtures

- `app/assets/javascripts/editor/schema/ci.json`: 130 KB, draft-07, 58 definitions, 130 `markdownDescription`s. Its `NOTICE` says Apache-2.0 (Mads Kristensen / SchemaStore origin). Client-side assets are MIT per `LICENSE`.
- Fixtures under `spec/frontend/editor/schema/ci/`:
  - YAML: **35 positive and 49 negative** `.yml` files, several in subdirectories (`needs/parallel_matrix`, `project_path/include`, `spec`, `variables`, `workflow/...`);
  - JSON: 9 positive and 6 negative (legacy);
  - all run with AJV in `ci_schema_spec.js`, which has 82 imports.
- **Usefulness:** low as a validity oracle, moderate as a test-input source. The schema is a separate and looser spec. Ruby rejects 17 of the 35 schema-*positive* fixtures. Most of those are fragments without `script`, but there are real disagreements:
  - `cache:key:files` with more than 2 items: Ruby says `has too many items (maximum is 2)` unless the flag `increase_ci_cache_key_files_limit` is on;
  - `secrets` is unknown in CE;
  - `rules: null` jobs.

  All 49 negatives are rejected by Ruby too, but often for different reasons. Use the schema for IDE hover text and keyword descriptions, and as a "schema says X, GitLab says Y" divergence list.

### 3c. Templates (`lib/gitlab/ci/templates/**`)

- **134 `.yml` templates** (MIT): top level plus `AWS/`, `Jobs/`, `Pages/`, `Security/`, `Terraform/`, `Verify/`, `Workflows/`, `OpenTofu/`, and so on. `ee/lib/gitlab/ci/templates` is empty at this commit.
- `spec/lib/gitlab/ci/templates/templates_spec.rb` defines the intended semantics: each template is included into a host config that has `concrete_build_implemented_by_a_user`, and must be valid with the default stages. The exceptions are listed in that spec, and excluded patterns come from `GitlabCiYmlTemplate.excluded_patterns`.
- The templates use real `include: template:` chains (Auto-DevOps), `rules`, `!reference` and `spec:inputs` (some `.latest`), so they make a strong, real-world, **valid** corpus. Fixtures should wrap each template the same way `templates_spec.rb` does.

### 3d. Other public corpora

- **GitLab monorepo itself:** `.gitlab-ci.yml`, 82 files under `.gitlab/ci/**.yml` and 52 nested `.gitlab-ci.yml` files (gems/*, qa, etc.). Heavy use of `include:local`, `rules`, `!reference`, `workflow`, `needs` and matrices. MIT, outside `ee/`. This is the best "hard" real-world fixture. It needs `include:local` support and some `include:project` stubs.
- **GitLab docs:** `doc/ci/yaml` has 300 ```yaml blocks; `doc/ci/jobs` 78; `inputs` 56; `pipelines` 46; `variables` 39; `components` 28. These document the intended behaviour, but they are **CC BY-SA 4.0**. Store them as references, or keep them in a separate, share-alike-licensed corpus.
- Template ecosystems that are widely included: **to-be-continuous** (Orange; more than 50 template projects, also in the CI/CD Catalog) <https://gitlab.com/to-be-continuous>, <https://to-be-continuous.gitlab.io/doc/intro>; **Salsa CI** (Debian) <https://wiki.debian.org/SalsaCI>; **freedesktop ci-templates** <https://gitlab.freedesktop.org/freedesktop/ci-templates>; Drupal `gitlab_templates` (cited in the gitlab-ci-ls README); **gitlab.com/components/*** (the official CI/CD Catalog components; they use `spec:inputs`). Licences vary, so record each one.
- **Research datasets:** none is a dedicated public `.gitlab-ci.yml` dataset **[M]**.
  - A 2026 cache-smells study built a 228-project GitLab dataset (<https://arxiv.org/pdf/2604.17890>).
  - A multi-CI study of 135k GitHub repositories detects `.gitlab-ci.yml` (<https://arxiv.org/pdf/2609.26181>).
  - The Android CI study found only 88 GitLab files out of 4,295 (<https://arxiv.org/pdf/2411.06077>).
  - Doc2CI has 841 GitLab description-to-YAML pairs (<https://arxiv.org/pdf/2608.01451>).
  - Practical bulk sources: GitHub code search for `path:.gitlab-ci.yml` (mirrors), Software Heritage, The Stack v2 YAML subset **[L]**.
  - Mined configs are **unlabelled**. They are only useful together with an oracle, which is exactly the differential-testing model.

---

## 4. Prior art

| Tool | Language / licence / status | What it does with GitLab semantics | Fidelity / provenance |
|---|---|---|---|
| **GitLab CI Lint, Pipeline editor** (official) | Ruby, server | Authoritative | — |
| **glab** `ci lint`, `ci config compile` (official CLI) <https://docs.gitlab.com/cli/ci/config/compile> | Go, MIT, active (HEAD 2026-12-17) | `compile` = REST POST `/ci/lint` and prints `merged_yaml`. `--job` uses `include_jobs` to print one job's script (`internal/commands/ci/config/compile/compile.go:104-128`). | Server-side; needs network, token and project. |
| **GitLab Workflow VS Code extension** (official) <https://docs.gitlab.com/editor_extensions/visual_studio_code/cicd/> | TS | "Validate GitLab CI/CD Configuration" and "Show Merged GitLab CI/CD Configuration" (`.gitlab-ci (Merged).yml`). Both call the server lint API (issue 383: <https://gitlab.com/gitlab-org/gitlab-vscode-extension/-/issues/383>). | Server-side |
| **gitlab-ci-local** (firecow) <https://github.com/firecow/gitlab-ci-local> | TypeScript/Node, MIT, about 4.2k stars, active (2026-12-09), 167 test-case dirs | Main purpose is *running* jobs locally. Reimplements includes (local, project, remote; `template:` → raw-URL fetch from gitlab.com; component), `extends` (its own deep merge, depth cap 11, then deletes `extends`; `src/data-expander.ts:7-43`), `!reference` (`:47-73`), `rules` (its own evaluator using re2js), `parallel:matrix`, `needs`, inputs. Interpolation functions are no-ops; multi-project triggers are no-ops (`src/parser.ts:440`, `parser-includes.ts:74`). Validation is AJV with a copy of GitLab's `ci.json` (`src/validator.ts`). | No differential testing against GitLab; its own messages; no provenance. Good reference for ordering (includes, extends, `!reference`, normalize). |
| **gitlab-ci-verify** (timo-reymann) <https://github.com/timo-reymann/gitlab-ci-verify> | Go (and a PyPI wrapper), **GPL-3.0** (LICENSE in the clone), active (2026-12-11) | Uses the Lint API (REST and the GraphQL `ciLint` mutation, `internal/gitlab/api/graphql.go:12-27`), plus ShellCheck and Rego policies. It builds a "virtual CI YAML" by inlining local includes, with documented limits: **no deep merge, duplicate keys, conditional includes always resolved, no remote includes** (`docs/how-it-works/include-resolution.md`). Has file:line `Location` for its own findings. | Semantics delegated to the server; its own approximation is documented as lossy. |
| **gitlab-ci-ls** (alesbrelih) <https://github.com/alesbrelih/gitlab-ci-ls> | Rust, MIT, tree-sitter-yaml + serde_yaml, v1.4.0, last commit 2026-08-17 | LSP: go-to-definition and references for jobs, `extends`, `needs`, stages, includes and components; "hover with merged definitions" (its own `extends` merge); diagnostics for unknown `extends`/stage/`needs`; downloads remote includes through git. | Position-aware (useful UX prior art for provenance), but no claim of semantic fidelity. |
| **plumber** (getplumber) <https://pkg.go.dev/github.com/getplumber/plumber/gitlab> | Go, MPL-2.0, v0.7.x (Dec 2026) | Compliance scanner. Resolves `include:local` itself; other includes, `extends` and `!reference` are resolved by GitLab's GraphQL `ciConfig` merged YAML (`FetchGitlabMergedCIConf`). Tracks **job origin** (which include or component a job came from; `GitlabPipelineOriginData*`, `CollectOverriddenJobs`). | Job-level provenance; it is the closest prior art for provenance, but coarse and server-dependent. **[M]** (pkg.go.dev only) |
| **poutine** (BoostSecurity) <https://github.com/boostsecurityio/poutine> | Go, Apache-2.0, active (2026-12-14) | Supply-chain security scanner. yaml.v3 models of GitLab CI with line numbers (`models/gitlab.go`); `!reference` kept as opaque text (`:247,281`); no `extends`/include semantics evaluation **[M]**. | Lines only |
| gitlab-ci-linter (orobardet), gitlab-ci-validate (Code0x58/sebiwi) | Go / Python | Thin Lint API clients | Server-side; mostly stale |
| possumco/gitlabci <https://pkg.go.dev/gitlab.com/possumco/gitlabci> | Go | Typed read/write/build model; include/`extends` resolution not confirmed **[L]** | — |
| gitlab_ci_parser (Rust, alpha, 2020), pipechecker (Rust, multi-CI) | Rust | Structural parsing | Dead or partial |
| GitLab CI Local Visualizer (VS Code, Python), gitlab-job-exec (PyPI) | Python | Offline local/project includes; the visualizer states that it uses Python `re` rather than RE2 | Approximate **[M]** |
| **GitLab `gems/gitlab-ci-config`** (in-tree) | Ruby, MIT | Currently **only the expression lexer** (`gems/gitlab-ci-config/README.md`, `lib/gitlab_ci_config.rb`). GitLab has started extracting CI config code into a gem with no Rails dependency. | Watch it: if it grows to cover Config/Entry, it becomes a ready-made oracle. |

**The gap gitlab-ci-tool fills:**

- an *offline*, *version-pinned* implementation of include, `extends`, `!reference`, `default`, `inherit`, normalization and validation;
- its *GitLab-compatibility is demonstrated* by differential testing;
- it carries **node-level provenance** (which file, `extends` ancestor, `!reference` or `default:` produced each value);
- it is usable as a Go library.

Every existing faithful tool needs a GitLab server, a token and a project. Every offline tool documents semantic shortcuts and has no compatibility evidence.

**What to reuse or learn from:**

- `ci.json` (Apache-2.0/MIT) for keyword docs and hover text.
- gitlab-ci-local's include-fetch cache layout and test-case structure (one directory per scenario, with expected output).
- gitlab-ci-ls's tree-sitter positions for LSP-style provenance UX.
- gitlab-ci-verify's documentation of its limitations, a model for an honest "known divergences" page.
- plumber's job-origin model as a coarse-grained provenance baseline.
- GitLab's own `fast_spec_helper` and `rails_autoload` as the oracle bootstrap.
- **Do not** port `ee/` code verbatim; it is under the EE licence. Derive EE-keyword behaviour from black-box oracle outputs and public docs. **[H]** on the licence text; the legal interpretation is out of scope.

---

## 5. Instance limits relevant to config processing

| Limit | Self-managed default | GitLab.com | Source |
|---|---|---|---|
| `max_yaml_size_bytes` (per file, measured on the parsed object's deep size) | 2 MiB (2097152) | Default (not listed as different) **[M]** | `db/structure.sql:14529`; `lib/gitlab/config/loader/yaml.rb:87-96`; `doc/administration/cicd/limits.md:1359-1385` |
| `max_yaml_depth` | 100 | Default **[M]** | `db/structure.sql:14530` |
| `ci_max_includes` (error message: "Maximum of N nested includes are allowed!") | 150 | Default **[M]** | `db/structure.sql:14664`; `external/mapper/verifier.rb:59-62`; `limits.md:1035-1049` |
| `ci_max_total_yaml_size_bytes` (all includes; also bounds a single job's compiled config) | 314572800 (2 MiB × 150) | Default **[M]** | `db/structure.sql:14684`; `limits.md:1387-1413` |
| `ci_max_caches_per_job` | 4 | — | `app/models/application_setting.rb:649`; `limits.md:1072-1095` |
| `ci_max_job_candidates_per_pipeline` (counts jobs including matrix expansions and rule-excluded jobs; feature flag `ci_pipeline_job_candidates_limit`, 19.7) | 0 (off) | **3000** | `application_setting.rb:650`; `limits.md:213-254`; `doc/user/gitlab_com/_index.md` CI/CD table |
| `ci_pipeline_size` (jobs in a pipeline; error `size_limit_exceeded`, checked in the chain, dry_run only) | 0 (off) | 500 Free / 1000 trial / 1500 Premium / 2000 Ultimate | `db/structure.sql:29001`; `gitlab_com/_index.md:79` |
| `ci_needs_size_limit` ("job can only need N others") | 50 | Default **[M]** | `db/structure.sql:29036`; enforced in `pipeline/seed/build.rb:212`, and in the Normalizer only with flag `ci_check_limits_during_job_normalization` (`lib/gitlab/ci/config.rb:297-301`), so static lint and dry_run can differ |
| `pipeline_hierarchy_size` | 1000 | 1000 | `db/structure.sql:29075`; `gitlab_com/_index.md:119` |
| `ci_pipeline_inputs_count` | 20 (0 to 500) | 20 | `db/structure.sql:29117`; `limits.md:332-355` |
| `ci_active_jobs` | 0 | 500 / 1000 / 20000 / 60000 | `db/structure.sql:29002`; `gitlab_com/_index.md:81` |
| `ci_job_variables_count` | 0 | 200 | `db/structure.sql:29112`; `gitlab_com/_index.md` |
| `dotenv_variables` | 20 | 50 / 100 / 150 | `db/structure.sql:29062` |
| Downstream trigger rate per project, user and SHA | 0 (off) | 350/min | `application_setting.rb:1693`; `gitlab_com/_index.md:98` |
| CI Lint requests | unlimited (0) | 400/min per user | §1.5 |

**Hard-coded limits in code** (identical on every instance; the Go tool must replicate them exactly):

- YAML documents: 2 (`yaml/loader.rb:9`).
- `extends` nesting: `MAX_NESTING_LEVEL` 10 in `extendable/entry.rb:14`; the check counts the job's own `extends`, so a chain of 11 `extends` is accepted and 12 rejected.
- Nesting of `script`, `stages` and `processable` arrays: 10 (`entry/commands.rb:13`, `entry/stages.rb:13`, `entry/processable.rb:20`).
- `parallel`: 200 (`entry/product/parallel.rb:15`).
- Matrix duplicate job names: 3 (`entry/product/matrix.rb:16`).
- `tags`: 50 (`entry/tags.rb:13`).
- `rules:exists` paths: 50 (`rules/rule/exists.rb:10`).
- `cache:key:files`: 2, or 10 with a flag (`entry/key.rb:36-37`; `entry/files.rb:13`).
- Trigger include files: 3 (`entry/trigger.rb:67`).
- Cross-pipeline `needs`: 5 (`entry/needs.rb:13`; EE cross-project `needs`: 5).
- Description length: 128 (`entry/processable.rb:21`).
- Inputs:
  - spec inputs: 500 (`header/inputs.rb:10`);
  - input options: 50 (`entry/base_input.rb:14`);
  - interpolation blocks: 10,000 (`interpolation/template.rb:10`);
  - functions per block: 3 (`interpolation/block.rb:16`);
  - access objects, bytes and array depth: 5, 1024 and 5 (`interpolation/access.rb:10-12`);
  - context depth: 3 (`interpolation/context.rb:15`);
  - nodes: 500k, node size: 1 MiB (`interpolation/config.rb:36-37`).
- Include fetch timeout: 30 s by default, clamped 0 to 60 via environment, 90 s with the ops flag (`lib/gitlab/ci/config.rb:13-20,303-311`).
- Lint slow-log threshold: 2 s (`lint.rb:35`).

---

## 6. Recommendation: oracle strategy (ranked)

### 6.1 Oracle tiers

1. **Primary: a pinned "GitLab-source oracle" (in-process Ruby, no DB).** **[H] feasible, demonstrated**
   - Build: a container image with Ruby `3.4.x` matching `.ruby-version`, GitLab source at release tag `vX.Y.Z-ee` (shallow clone), and `bundle install` from GitLab's own Gemfile.lock (only the gems this path needs, or the full lock for simplicity).
   - Bootstrap: modelled on `spec/fast_spec_helper.rb` and `spec/rails_autoload.rb`, including EE injection, `IN_MEMORY_APPLICATION_SETTINGS`, the Psych patch initializer, generated enum stubs and a fixture-backed fake repository and HTTP layer.
   - Interface: a long-lived process reading JSONL requests and emitting the canonical result in §6.3.
   - **Authoritative for:** YAML loading (Psych/libyaml typing and errors), the `spec`/inputs header and interpolation, `include:local`, `include:template`, `include:project` and `include:remote` (fake backends), `extends`, `!reference`, `Entry::*` validation and messages, `default`/`inherit`, the Normalizer (`parallel`/`matrix`), logical validations (stages, `needs`, dependencies, environments, cycles), `build_attributes`, warnings and hard-coded limits.
   - Cheap enough (milliseconds per case) for **differential fuzzing** of mutated configs.
2. **Calibration and authority: GitLab EE Docker at the same tag** (memory-constrained, run nightly or weekly, not per-PR).
   - Drive it through a `gitlab-rails runner` batch script, plus REST `/ci/lint` for the public surface.
   - **Use for:**
     - checking that tier 1 equals real GitLab on the whole corpus (expect zero diffs; any diff is a harness bug);
     - `include:component` (catalog), project and permission errors with real repositories;
     - dry_run semantics: `rules` and `workflow` evaluation, seeds, chain limits such as `ci_pipeline_size` and `needs` limits;
     - the GraphQL `ciLint` mutation path.
   - Needs about 8 GB RAM and at least 4 vCPU; authenticated or mirrored image pulls.
3. **Sentinel: the gitlab.com Lint API** (needs a PAT and a scratch project; 400 req/min; non-reproducible).
   - Use a small, curated probe set, run on a schedule, to detect behaviour that **.com enables through feature flags before self-managed** (e.g. `gitlab_com_derisk` flags) and version drift.
   - Never use it as a golden source for replay; store results only as "observed on gitlab.com at <date>".
   - Cannot be done now: no token. Someone with a gitlab.com account must create the PAT and project.
4. **Not oracles:**
   - the `ci.json` schema: use it for docs and hints, and keep a list of where it diverges from GitLab;
   - spec assertions themselves (use spec *inputs* harvested and re-run through tier 1);
   - other tools (none is faithful).

### 6.2 Oracle per feature area

| Area | Oracle |
|---|---|
| YAML parsing, tags, anchors, Psych typing, syntax-error categories | T1. Compare the error **category** and location, not the libyaml wording byte-for-byte, unless we decide to emulate libyaml messages. |
| `spec:inputs` / interpolation | T1 (record flag state) |
| `include:local`, `template` | T1, calibrated by T2 |
| `include:project` / `remote` | T1 with fake backends; T2 for permission and fetch errors |
| `include:component` | T2 only (later: T1 with a fake catalog) |
| `extends`, `!reference`, merge order, `default`/`inherit` | T1 (`merged` + `build_attributes`) |
| Validation messages (Entry) | T1, cross-checked by T2 REST errors |
| Logical validations (stages, needs, cycles; single-error) | T1 |
| Normalization (`parallel`, `matrix`, `needs` expansion) | T1 (`build_attributes`, `job_name_mappings`) |
| `rules`/`workflow` evaluation, dry_run job set | T2 (dry_run); T1 is possible later through `Gitlab::Ci::Build::Rules` with fake variables |
| Instance and plan limits | T1 for settings-based limits (settings injected per fixture); T2 for plan and chain limits |

### 6.3 Golden fixture format (replayable offline in Go CI)

```
testdata/oracle/<area>/<case>/
  case.yaml            # inputs: entry file name, files{path: content} (fake repo @ default branch),
                       # remote{url: body}, project_files{project@ref: {path: content}},
                       # settings overrides, feature_flags overrides, variables, mode: static|dry_run, ref
  .gitlab-ci.yml, ...  # (or inline in case.yaml)
  expected/<oracle-id>.json
```

`expected/*.json`, with key order canonicalised:

```json
{
  "stamp": { "oracle": "gitlab-src-harness@3", "gitlab_version": "19.6.4-ee", "gitlab_sha": "…",
             "edition": "ee", "ruby": "3.4.13", "psych": "5.2.x", "libyaml": "0.2.5",
             "feature_flags": {"ci_parallel_matrix_value_alias": false, "...": "..."},
             "settings": {"max_yaml_size_bytes": 2097152, "ci_max_includes": 150, "...": "..."},
             "recorded_at": "2026-12-17T…Z", "calibrated_against": "docker gitlab/gitlab-ee:19.6.4-ee.0" },
  "valid": false,
  "errors": ["…"], "warnings": ["…"],
  "merged": { /* JSON of @config — parsed, not text */ },
  "merged_yaml_text": "---\n…",            // optional: only if we promise byte-compatible output
  "stages": [".pre","build","test",".post"],
  "jobs": [ /* YamlProcessor::Result#builds, keys sorted */ ],
  "workflow": {"rules": [...], "name": null, "auto_cancel": null},
  "root_variables": [...],
  "includes": [ /* context.includes metadata */ ],
  "job_name_mappings": {...}
}
```

**Rules for the fixtures:**

- The Go test suite reads only `case.yaml` and `expected/*.json`. It needs no Ruby or Docker, so CI is fully offline.
- Each comparison field declares a match policy: `exact`, `set`, `prefix`, or `category` for libyaml messages.
- Keep **one expected file per oracle ID**. This allows multiple GitLab versions side by side, and the Go tool can target a "compat version" and select the matching golden.
- Record T2 results as a separate oracle ID (`gitlab-docker-ee@19.6.4`), so calibration diffs are visible in the repo.
- Store harvested spec inputs under `testdata/oracle/specmined/<spec-file>/<example-hash>/`, recording the provenance of the spec file and line.

### 6.4 Detecting drift when GitLab changes

1. **Scheduled re-record job (weekly, and on every GitLab patch or minor release tag):**
   - build the tier-1 image at the new tag;
   - re-run the whole corpus (templates, GitLab monorepo CI files, spec-mined cases, fuzz seeds, curated cases);
   - write a new `expected/<oracle-id@new>.json`, diff it against the previous version, and open an MR summarising the semantic diffs per area.
   - Diffs then become explicit decisions: adopt, gate on the compatibility version, or ignore.
2. **Upstream source watch:**
   - keep a manifest of the upstream paths the Go code mirrors (`lib/gitlab/ci/config/**`, `lib/gitlab/config/**`, `lib/gitlab/ci/yaml_processor*`, the relevant `ee/` files, `app/validators/json_schemas/ci_job_definition_*.json`, `config/initializers/psych_parser.rb`, `lib/gitlab/patch/psych_parser.rb`, feature-flag YAMLs);
   - store blob SHAs at the pinned tag; CI runs `git diff --stat <old>..<new> -- <paths>` and flags any change, even if no fixture diff appears (that would point to a test gap).
3. **Feature-flag watch:**
   - diff `config/feature_flags/**/<flag>.yml` for the flags read by config code;
   - a `default_enabled` flip, or a flag being *removed* (behaviour becoming permanent), triggers re-recording with the new default;
   - fixtures record the flag state, so the suite can run both states for flags still in rollout.
4. **Message catalogue diff:** extract every literal error and warning template from the upstream config code at each tag. Added, removed or reworded messages are listed even before fixtures cover them.
5. **gitlab.com sentinel (T3, once a token exists):** a small probe set run weekly against gitlab.com. A difference from T1 at the same nominal version is attributed to .com feature flags or an unreleased version.
6. **Watch `gems/gitlab-ci-config`:** if GitLab moves Config/Entry into the gem, switch tier 1 to `gem install gitlab-ci-config -v X`. That is the cleanest possible oracle.

### 6.5 Open items

- **Licensing decision** for corpora from `doc/` (CC BY-SA 4.0) and `ee/` (EE licence), and for using `ee/` source as the reference for EE keywords.
- **A gitlab.com PAT and scratch project** for the T3 sentinel. A human must create these; I did not attempt it.
- **A Docker Hub auth or mirror** for pulling `gitlab/gitlab-ee`, given the 429 on anonymous pulls.
- **YAML error messages:** decide whether to emulate libyaml's wording, which needs a libyaml-compatible parser or cgo, or to compare by category and position only.
- **Which GitLab version to target first:** suggest the latest stable, `19.6.x`, rather than master `19.8.0-pre`. Re-check the upstream checkout against the release tag.
