---
title: "Include resolution"
description: "How GitLab resolves include: local, project, remote, template and component, with upstream references."
audience: contributors
---

# Include resolution in GitLab

> Research note, Phase 0. Reference: `gitlab-org/gitlab` @ `0f651619c804` (19.8.0-pre, 2026-12-17).
> Citations are `path:line` in that repository. Claims marked **(derived)** are read from code but
> not covered by an upstream spec; claims marked **(uncertain)** depend on code outside the
> repository (gems, Gitaly). Both must be confirmed by differential tests before they become
> compatibility claims (see [../testing.md](../testing.md)).



Scope: `Gitlab::Ci::Config#build_config` (lib/gitlab/ci/config.rb:216-254) runs Yaml::Loader → `External::Processor` → Extendable → Tags::Resolver → Stages. This note covers everything inside `External::Processor` plus header-level includes.

---

## 0. Big-picture summary

* Include expansion is a **recursive, depth-first, per-file** process. Each file gets its own `External::Processor` (lib/gitlab/ci/config/external/file/base.rb:241-245), whose result is `deep_merge!(file1) … deep_merge!(fileN)` then `deep_merge!(own content)`, then `include` is deleted (lib/gitlab/ci/config/external/processor.rb:24-62).
* Every included file goes through `Yaml::Loader#load` **with its own `include:inputs`**, so header parsing, `spec:inputs` interpolation and `spec:include` processing happen per file *before* that file's own `include:` list is expanded (base.rb:151-158, 224-230).
* **No deduplication**: the expand set is a plain `Array` (context.rb:62). The same file can be included any number of times; every occurrence counts toward `ci_max_includes` (default 150) and is merged again (last occurrence wins). Cycles are only stopped by the include-count limit (spec/lib/gitlab/ci/config/external/mapper/verifier_spec.rb:275-296). The only cycle guard is for a wildcard matching *its own parent file* (location_expander.rb:41-51).
* **No nesting-depth limit** exists for includes (only the total count). The old "Included file `x` does not have valid YAML syntax!" / "already included" messages no longer exist at this commit (grep over lib/gitlab/ci/config found none).
* Each include type defines what **context** (project, sha, user, variables) its nested includes run in (`expand_context_attrs`). Remote and template files reset everything: nested includes have **no project, no sha, no user, no variables** (base.rb:247-249, docs doc/ci/yaml/_index.md:398-399, 441-442).
* In real pipeline creation the root document is usually **not** `.gitlab-ci.yml` itself but a synthetic wrapper `include: [{local: <ci_config_path>, inputs: …}]` (lib/gitlab/ci/project_config/source.rb:59-73, project_setting.rb:9-28). So `.gitlab-ci.yml` is itself processed as a `File::Local`, and that one "internal" include is excluded from the include list/limit (verifier.rb:20-22, context.rb:177-179).

---

## 1. `External::Processor` — full algorithm

File: lib/gitlab/ci/config/external/processor.rb

```ruby
def initialize(values, context)            # :13-22
  @values = values; @context = context
  @external_files = mapper.process          # ALL fetching + recursive expansion happens HERE
  @content = {}
rescue External::Mapper::Error, OpenSSL::SSL::SSLError => e
  raise IncludeError, e.message
end

def perform                                 # :24-34
  return @values if @external_files.empty?  # NB: returns input untouched, `include:` key kept
  validate_external_files!                  # raise IncludeError, file.error_message unless file.valid? (first invalid file, first error)
  merge_external_files!                     # @content.deep_merge!(file.to_hash) in order       (:48-54)
  append_inline_content!                    # @content.deep_merge!(@values)                     (:56-58)
  remove_include_keyword!                   # @content.delete(:include)                         (:60-62)
  validate!                                 # no-op; overridden by Header::Processor            (:64-66)
  @content
end
```

### 1.1 Recursion: does each included file go through Yaml::Loader with its own inputs? — Yes

`File::Base#to_hash` → `expanded_content_hash` (base.rb:55-57, 224-230) → `expand_includes(content_result.content)` → `External::Processor.new(hash, expanded_context).perform` (base.rb:241-245).

`content_result` (base.rb:151-158):
```ruby
::Gitlab::Ci::Config::Yaml::Loader.new(
  content, inputs: content_inputs, context: yaml_context, external_context: header_include_context
).load
```
* `content_inputs` = `params[:inputs]` of the include entry (base.rb:147-149).
* `yaml_context` = `Yaml::Context.new(variables: context.variables, component: context.component_data)` (base.rb:208-217) — i.e. the **includer's** context variables (used by interpolation functions such as `expand_vars`) and component data (Component overrides with its own data, component.rb:118-121).
* `Yaml::Loader#load` (lib/gitlab/ci/config/yaml/loader.rb:19-35): multi-doc YAML (max 2 docs, :9), header/spec validation, `spec:include` (via `external_context`), inputs interpolation (`Interpolation::Interpolator`, lib/gitlab/ci/config/interpolation/interpolator.rb:40-61). A file **without** a header is returned as-is (no `$[[ ]]` processing) — but passing `inputs:` to it is an error (interpolator.rb:44-47, 69-71).
* Order per file: YAML parse → header validation → `spec:include` → inputs validation → interpolation → **then** nested `include:` expansion of the interpolated content. Consequently `include:` entries may themselves contain `$[[ inputs.x ]]` (spec/lib/gitlab/ci/config/external/file/remote_spec.rb:540-567).
* The loader is called **without `filename:`** (base.rb:153-155), so Psych errors read `(<unknown>): …`.

### 1.2 Merge semantics and order

`deep_merge!` is ActiveSupport's `Hash#deep_merge!` (external gem; behaviour well-known, (uncertain) only in the sense that it is not in this repo):
* both values are Hashes → merge recursively;
* otherwise the **right-hand (later) value replaces** the left one — including Arrays (never concatenated) and explicit `nil`/null;
* Ruby `Hash#merge!` keeps an existing key at its **original insertion position**; new keys are appended.

Order (processor.rb:48-58):
1. `@content = {}`
2. for each included file **in list order** (after rules filtering, wildcard/`file:`-array expansion): `@content.deep_merge!(file.to_hash)` — `file.to_hash` is already that file's fully expanded result (its own includes merged under its own content, recursively).
3. `@content.deep_merge!(@values)` — the including file's own content wins over everything it includes.
4. delete `:include`.

So precedence (lowest → highest): first include < … < last include < including file. For nested trees: a file's own content beats its includes, and a later sibling beats an earlier sibling's whole subtree. Docs state the same (doc/ci/yaml/includes.md:170-255, 318-405).

Consequences:
* **Same-named jobs across files** are deep-merged as hashes: per job key the later file wins; arrays (`script`, `rules`, `needs`, `stages`, …) are replaced wholesale; nested hashes (`artifacts`, `variables`, `environment`, `cache` if a hash, `workflow`, `default`) merge recursively (docs example includes.md:198-255). `extends`/`!reference` are resolved *after* this merge (config.rb:241-247).
* **Key order** of the merged document: keys first defined in the first included file come first; keys defined only in the including file come last. Job order in the final hash therefore follows first-definition order across the include sequence, not the order in `.gitlab-ci.yml` (derived from Ruby merge semantics).
* Hash keys are Symbols (`deep_symbolize_keys`, lib/gitlab/config/loader/yaml.rb:60-62); merging is by symbol.
* YAML anchors/aliases are resolved per document at parse time (Psych `aliases: true`, yaml.rb:30-35), so they cannot cross files. `!reference` tags survive merge as tag objects (loader.rb:8, 53) and are resolved later.

### 1.3 What happens to `include:` keys

* Each Processor deletes `:include` from its merged result (processor.rb:60-62). Included files' `include:` values are merged into the parent's `@content` only transiently and then deleted by the parent.
* **Exception:** if a file's include list yields zero files (all filtered by `include:rules`, empty wildcard match, `project:` without `file:`, `include: []`), `perform` returns `@values` *unchanged including `include:`* (processor.rb:25). For nested files this key is then deleted by the parent; at the **top level** it survives into `Entry::Root`, whose `include` entry (`Entry::Includes`, lib/gitlab/ci/config/entry/root.rb:31-33) is then validated with `Entry::Include` rules (see §4.5). Spec: processor_spec.rb:706-747 ("treats the file as a no-op").
* Consequence (derived, important): **for includes that are actually processed, the `Entry::Include` validations (allowed keys, `integrity` format, `cache` value, `project` requires `file`) never run**, because `include` is deleted before `Entry::Root` composes. The File classes only check what they need; unknown keys such as `{local: a.yml, foo: 1}` are silently accepted (and appear in `extra` metadata for local includes, local.rb:56-58). `Entry::Include` validation is effective mainly for `trigger:include` (child pipelines; lib/gitlab/ci/config/entry/trigger.rb:62-80; spec/lib/gitlab/ci/yaml_processor_spec.rb:3592-3612).

### 1.4 Duplicates

Not deduplicated, not an error. `context.expandset` is `[]` (context.rb:62) and the verifier appends every file (verifier.rb:22). Specs: mapper_spec.rb:110-128 ("has expanset with two"), verifier_spec.rb:234-245, 260-271. Docs: doc/ci/yaml/_index.md:223-226 ("duplicated includes count towards the limit"). `File::Base#eql?/#hash` (base.rb:71-79) still exist but are not used for dedup by the expandset.

### 1.5 Error propagation

* Per-file problems are **collected** in `file.errors`; the Processor raises `IncludeError` with the **first error of the first invalid file** in list order (processor.rb:42-46, base.rb:47-49).
* But nested expansion happens inside the verifier's third loop (verifier.rb:41-54) via `load_and_validate_expanded_hash!` → nested `Processor#perform` which **raises immediately**. Therefore a nested error in a *later* sibling can surface before a collected error of an earlier sibling at the same level (derived from loop ordering).
* Nested `IncludeError`s propagate unchanged (not re-prefixed with the parent path); only YAML/interpolation errors are prefixed with the failing file's own location ("`` `loc`: <error> ``", base.rb:110). **The include chain is not part of any error message.**
* `Context::TimeoutError` / `HTTPTimeoutError` are not rescued by the Processor; `Config` maps them to `Config::TimeoutError` (config.rb:76-81, 200-214).

---

## 2. Mapper pipeline

`External::Mapper#process` (lib/gitlab/ci/config/external/mapper.rb:15-48):

```ruby
@locations = Array.wrap(values.fetch(:include, [])).compact            # :16  string → [string], hash → [hash], nil → []
locations = Normalizer.new(context).process(@locations)                  # :35
locations = Filter.new(context).process(locations)                       # :36  include:rules
locations = LocationExpander.new(context).process(locations)             # :37  wildcards, project file arrays
locations = VariablesExpander.new(context).process(locations)            # :38  $VAR expansion
files     = Matcher.new(context).process(locations)                      # :44  → File::* objects
Verifier.new(context).process(files)                                     # :45  limits + fetch + validate + RECURSE
```
`Mapper::Base` only adds instrumentation (mapper/base.rb:14-30).

### 2.1 Normalizer (mapper/normalizer.rb)
* String → `VariablesExpander#expand` first (:22-25, "the information of whether if it's a remote or local path may be hidden inside the variable"), then `Gitlab::UrlSanitizer.valid?` → `{remote: s}` else `{local: s}` (:36-42). `valid?` accepts schemes `http https ssh git` (lib/gitlab/url_sanitizer.rb:8, 67-79).
* Hash → `deep_symbolize_keys` (:28-29). No variable expansion here.
* Anything else → `Mapper::InvalidTypeError, 'Each include must be a hash or a string'` (:31).

### 2.2 Filter (mapper/filter.rb)
* Keeps locations whose `Rules.new(location[:rules]).evaluate(context).pass?` (:12-15). Runs **before** variable expansion of the location itself.
* If **all** locations of this list were removed (and there were some), sets the shared flag `any_includes_fully_filtered_by_rules` (:17; context.rb:66, 166-172). Used by pipeline creation to report `filtered_by_rules` instead of a config error when the result has no visible jobs (lib/gitlab/ci/pipeline/chain/config/process.rb:22-28, 49-51).

### 2.3 LocationExpander (mapper/location_expander.rb)
* `project:` → one location per `file:` entry: `Array.wrap(location[:file]).map { |f| location.merge(file: f) }` (:24-28). If `file` is missing/`[]`, the location **silently disappears** (derived).
* `local:` with `*` (string, and context has a project) → `project.repository.search_files_by_wildcard_path(path_without_leading_slashes, context.sha)` (:30-39), each match becomes `location.merge(local: path)` preserving `rules`, `inputs`, etc. (:50; spec location_expander_spec.rb:88-108). Zero matches → location silently dropped.
  * Self-inclusion guard: skip a match equal to the **parent file** (`context.parent_file` is a `File::Local` with the same location in the same project) (:41-48; processor_spec.rb:634-693). Only the immediate parent is checked.
  * No project in context (e.g. inside a remote/template file) → location returned unchanged and later fails in `File::Local` (:33).
* **Ordering caveat (derived, untested):** the wildcard check uses the *unexpanded* hash value because VariablesExpander runs afterwards. `include: {local: '$DIR/*.yml'}` searches for a literal `$DIR` (RE2-escaped) and silently matches nothing; the string form `include: '$DIR/*.yml'` works because the Normalizer expanded it first.
* Wildcard semantics (app/models/repository.rb:1277-1290): RE2-escape the whole path, then replace `**/` → `(.*?\/)?`, `**` → `.*?`, `*` → `([^\/])*?`; anchor `^…$`; run Gitaly `SearchFilesByName(query: '.', filter: regexp)` at `ref = context.sha` (lib/gitlab/gitaly_client/repository_service.rb:262-265). So:
  * `configs/*.yml` → only direct children; `configs/**.yml` → any depth; `configs/**/*.yml` → `configs/` itself **and** any depth (the `(.*?/)?` makes the directory part optional) (docs includes.md:597-619 say "only in subfolders", code also matches top-level; processor_spec.rb:634-658 shows `includes/**/*.yml` matching `includes/all.yml`).
  * `?`, `[...]`, `{...}` are literal (escaped).
  * Result order = Gitaly's file listing order (uncertain: `git ls-tree -r` order, i.e. bytewise path order); this order determines merge precedence among wildcard matches.

### 2.4 VariablesExpander (mapper/variables_expander.rb)
* Hash locations: `transform_values` — **top-level** String values and String elements of top-level Arrays are expanded; nested hashes (`inputs:`), arrays of hashes (`rules:`) are untouched (:24-35). So `local`, `remote`, `project`, `file`, `ref`, `template`, `component`, `artifact`, `job`, `integrity`, string `cache` are expanded; `inputs` values are **not**.
* Expansion: `ExpandVariables.expand(data, -> { context.variables_hash })` (:37-43). Semantics (lib/expand_variables.rb:6, 9-15, 33-69): syntaxes `$VAR`, `${VAR}`, `%VAR%`; **unknown variables → empty string**; single pass over **raw (unexpanded)** variable values (`variables_hash` = `to_lazy_hash`, context.rb:90-94) — a variable whose value references another variable is not recursively expanded; file-type variables expand to their content.
* String-form includes are thus expanded **twice** (Normalizer + VariablesExpander) — a value containing `$OTHER` gets a second expansion only in the string form (derived).
* Which variables (context.rb:55, config.rb:276-281, lib/gitlab/ci/variables/builder.rb:92-101, 326-346): `pipeline.variables_builder.config_variables` = project predefined variables + pipeline predefined variables (commit/tag/MR/upstream vars, `CI_PIPELINE_SOURCE`, …; lib/gitlab/ci/variables/builder/pipeline.rb:29-52) + instance/group/project CI/CD variables (`secret_*`, filtered for protected refs, `environment: nil` so only environment-unscoped ones (uncertain on wildcard scope)) + run variables (pipeline/trigger/manual/API variables and schedule variables). **Not available**: YAML `variables:` (global or job), job-level predefined variables, deployment/k8s variables, dotenv. Workload pipelines get only selected variables (builder.rb:95, 327). Docs list a narrower set (includes.md:407-436) and say variables can't be used in dynamic child pipeline includes (includes.md:436).
* Variables only reach nested contexts that pass `variables:` (local, project, component, artifact); remote/template nested contexts have an empty collection (§3).

### 2.5 Matcher (mapper/matcher.rb)
* Instantiates every class in `[Local, Project, Remote, Template, Artifact, Component]` (:60-69) with the location and keeps those whose `matching?` is true (`location.present?`, base.rb:31-33; Project additionally needs `project` present, project.rb:25-27).
* Exactly one → `verify_include_type_allowed!` (:37-45; `context.allowed_include_types` is `nil` everywhere in app/lib/ee at this commit — dormant hook) → file object.
* Zero → `AmbigiousSpecificationError` "`` `#{masked location.to_json}` does not have a valid subkey for include. Valid subkeys are: `local`, `project`, `remote`, `template`, `artifact`, `component` ``" (:22-25).
* More than one → "``Each include must use only one of: `local`, `project`, `remote`, `template`, `artifact`, `component` ``" (:26-28).

### 2.6 Verifier (mapper/verifier.rb) — three passes so batching works
1. For each file (:19-29): append to `context.expandset` unless `context.internal_include?`; `verify_max_includes!` (raise if `expandset.count > max_includes`, :59-63); `check_execution_time!`; `validate_location!`; `preload_context` if valid.
2. For each (:32-37): time check; `validate_context!`; `preload_content` (Local/Project register BatchLoader keys; Remote starts the async HTTP request; Component runs the FetchService).
3. For each (:41-54): time check; `validate_content_presence!`; `load_and_validate_expanded_hash!` (YAML + interpolation + **recursive include expansion**) unless `skip_load_content!`; add `ObjectSpace.memsize_of(file.content.to_s)` to `context.total_file_size_in_bytes`; `verify_max_total_pipeline_size!` (:69-73).

Resulting `expandset` order: all direct includes of a list first, then (recursively) the includes of the first one, etc. (pre-order per level).

---

## 3. File types

Common (File::Base): `location` must be a String ("Included file `` `x` `` needs to be a string") and its basename must match `/.+\.(yml|yaml)$/i` ("Included file `` `x` `` does not have YAML extension!") (base.rb:13, 35-41, 93-99). Location strings in messages are **masked** (`[MASKED]xxxx` for masked variable values, context.rb:150-160, lib/gitlab/ci/mask_secret.rb). After content fetch: blank content → "Included file `` `x` `` is empty or does not exist!" (base.rb:105-107, overridden by Local/Project/Artifact/Component); YAML/interpolation error → "`` `x`: <error> ``" (base.rb:110); empty parsed content → "Included file `` `x` `` contains no configuration!" (base.rb:232-239).

### 3.1 Summary table: nested context (`expand_context_attrs`)

| type | project for nested includes | sha | user | variables | parent_pipeline | component_data | cite |
|---|---|---|---|---|---|---|---|
| base default (remote, template) | **nil** | **nil** | **nil** | **empty** | nil | {} | base.rb:247-249 |
| local | same as includer | same | same | same | same | same | local.rb:86-96 |
| project | target project | resolved sha | same | **pipeline's** (includer's) | same | {} | project.rb:164-173 |
| component | component project (nil if bundle) | component sha | same | same | nil | component ctx | component.rb:106-116 |
| artifact | same | same | same | same | same | {} | artifact.rb:76-85 |

All also get `parent_file: self` and `pipeline_policy_context` (base.rb:247-249). `Context#mutate` (context.rb:108-122) carries over shared state: `pipeline`, `expandset` (same Array object), `execution_deadline`, `logger`, `max_includes`, `max_total_yaml_size_bytes`, `parallel_requests`, `allowed_include_types`, `bundle` (unless given), `filter_state`, `interpolation_size_tracker`. **Not** carried: `pipeline_config` (so `internal_include?` is only true at the top level) and `total_file_size_in_bytes` (see §5.1).

`metadata[:context_project]`/`[:context_sha]` are those of the context the include **statement was evaluated in** (the includer), not of the included file (base.rb:63-69; processor_spec.rb:266-306).

### 3.2 `local` (file/local.rb)
* `location = remove_leading_slashes(params[:local])` (:13-18).
* Context: requires `context.bundle || context.project&.repository`, else "Local file `` `x` `` does not have project!" (:39-43).
* Content: from the component bundle if `context.bundle` (:20-24), else `BatchLoader.for([context.sha, location]).batch(key: context.project)` → `project.repository.blobs_at(locations)` (one Gitaly call per project per batch; blobs capped at 10 MiB, app/models/repository.rb:707-715, lib/gitlab/git/blob.rb:14) (:60-84). `GRPC::InvalidArgument` → logged, content nil; `GRPC::DeadlineExceeded` → `Context::TimeoutError` with GITALY_TIMEOUT_MESSAGE (base.rb:257-261).
* Errors: "Local file `` `x` `` does not exist!" (nil), "Local file `` `x` `` is empty!" (blank) (:45-52).
* Resolves against the **includer's** project and sha — inside a project/component include, `local:` means that other repository at that sha (docs doc/ci/yaml/_index.md:292-295).
* Metadata: `location`, `blob` (project_blob_url at sha), `raw` (project_raw_url), `extra: params.except(:local)` (unmasked; includes `rules`, `inputs`, …) (:30-37, 56-58, 98-118).

### 3.3 `project` (file/project.rb)
* `location = remove_leading_slashes(params[:file])`; `project_name = params[:project]` (first element if an Array — deprecated) **downcased**; `ref_name = params[:ref] || 'HEAD'` (:14-23, 207-215).
* Project lookup: `::Project.where_full_path_in(...)` batch, keyed by downcased path (:71-82) — no redirect following (contrast components).
* Access: `Ability.allowed?(user, :download_code, project)` cached per request (:84-100). EE adds: security-policy-management project access (`spp_repository_pipeline_access`) and pipeline-execution-policy file access, with denial-reason logging (ee/lib/ee/gitlab/ci/config/external/file/project.rb:15-98).
* SHA: `project.commit(ref_name).try(:sha)` (:102-112) — Gitaly ref resolution; short names that match both a tag and a branch resolve to the tag (docs doc/ci/yaml/_index.md:311-314, 366-368).
* Content: Gitaly `blobs_at` via `CachedContentFetcher` (Redis cache key `ci_project_include_content:v1:#{project.id}:#{sha}:#{path}`, 4 h, only if FF `ci_cache_project_includes`) (:114-162; cached_content_fetcher.rb:16, 29-70). `GRPC::NotFound/Internal` → nil.
* Errors (:53-67): "Project `` `p` `` not found or access denied! Make sure any includes in the pipeline configuration are correctly defined."; "Project `` `p` `` reference `` `r` `` does not exist!"; "Project `` `p` `` file `` `f` `` does not exist!"; "Project `` `p` `` file `` `f` `` is empty!" (`p` is the downcased, masked name).
* Nested includes run as: project = target, sha = resolved sha, **variables = pipeline's** (so `$CI_PROJECT_PATH` still means the pipeline project), user = same.
* Metadata: `extra: {project: masked_project_name, ref: masked_ref_name}`, blob/raw URLs at the resolved sha (:37-44).

### 3.4 `remote` (file/remote.rb)
* Location validation: `UrlSanitizer.valid?` else "Remote file `` `x` `` does not have a valid address!" (:53-59) (plus the base `.yml/.yaml` check on `File.basename(url)` — so a URL with a query string such as `…/ci.yml?ref=main` fails with "does not have YAML extension!", derived from base.rb:13, 39-41).
* Fetch: `Gitlab::HTTP.get(location, async: true, open_timeout: 10, read_timeout: 30, write_timeout: 30, timeout: 30, max_bytes: max_yaml_size_bytes)` started in verifier pass 2; at most `MAX_PARALLEL_REMOTE_REQUESTS = 4` concurrent (context.rb:42, 132-140) (:104-121; timeouts from config.rb:19-20, env-overridable 1..60 s). No authentication (docs doc/ci/yaml/_index.md:385).
* Retries (:123-210): up to 3 attempts; retries on HTTP ≥500, `SocketError`, `Gitlab::HTTP::Error`, timeouts; backoff `2**(attempt-1)` s; `context.check_execution_time!` before each attempt. 4xx → no retry.
* Errors: "Remote file `` `x` `` could not be fetched because the response was empty!" (:140); "Remote file `` `x` `` could not be fetched after #{attempt} #{'attempt'.pluralize(attempt)} because of HTTP code `` `#{code}` `` error!" (:183); "Remote file `` `x` `` could not be fetched after 3 attempts because of a socket error!" (:150); "…after 3 attempts because of HTTP error!" (:162); "Remote file could not be fetched because #{e}!" (ECONNREFUSED / `BlockedUrlError` — SSRF/local-network policy of the instance) (:165-166); "`` `x`: The provided YAML is too big ``" (:167-168); timeout after 3 attempts → `Context::HTTPTimeoutError` whose user message is "Remote file `` `x` `` could not be fetched after 3 attempts because of a timeout error!" (:153-160; context.rb:12-30; config.rb:203-206). `OpenSSL::SSL::SSLError` → raw message via processor.rb:19-21.
* Then the base "Included file … is empty or does not exist!" is also pushed when content is nil, but `error_message` reports the first error.
* **integrity** (:28, 237-246): `expected = params[:integrity].delete_prefix('sha256-')`; `actual = Base64.strict_encode64(SHA256.digest(body))`; constant-time compare; mismatch → "Remote file `` `x` `` failed integrity check!". Checked on raw body bytes, every time, also on cached bodies (docs doc/ci/yaml/_index.md:600-601). A malformed value (no `sha256-` prefix) is not rejected at this level, it just fails the check (derived, §1.3).
* **cache** (:63-94): if `params[:cache].present?`: `Rails.cache.fetch("ci-remote-include::#{location}", expires_in: ttl, skip_nil: true)`; ttl = 1 h for non-String (`true`), else `min(ChronicDuration.parse(value).seconds, 1.day)`. Cache key is the **expanded URL only** — instance-wide, not per project, not content-addressed. Entry-level validation (min 1 minute, must be remote) lives in `IncludeCacheValidator` (lib/gitlab/config/entry/validators.rb:586-627) and only applies where `Entry::Include` is validated (§1.3). Docs doc/ci/yaml/_index.md:555-603 (GA in 19.0, FF removed).
* Nested context: everything reset (base defaults) → nested `local:`/`component:`/`artifact:` fail, `project:` works only for public projects (user nil), no variables, `rules:exists` false (processor_spec.rb:126-153), `rules:if` sees no variables.
* Metadata: `blob: nil`, `raw: masked_location`, `extra: {}` (:40-47).

### 3.5 `template` (file/template.rb)
* Location must end with `.gitlab-ci.yml` else "Template file `` `x` `` is not a valid location!" (:11, 41-45, 55-57).
* Content: `Gitlab::Template::GitlabCiYmlTemplate.find(name_without_suffix, project)&.content` (:59-63) → reads from the **GitLab installation's** `lib/gitlab/ci/templates/` (lib/gitlab/template/gitlab_ci_yml_template.rb:7, 46-58), searching category dirs `''`, `Pages`, `Verify`, `autodevops` (+ EE `Security`) (gitlab_ci_yml_template.rb:21-28; ee/lib/ee/gitlab/template/gitlab_ci_yml_template.rb:13-27), path-traversal checked (lib/gitlab/template/finders/global_template_finder.rb:21-32). Excluded keys matching `/\.latest\./` (CE also `Verify/Browser-Performance`, EE none). Not found → base "Included file … is empty or does not exist!".
* Nested context reset (like remote). Templates may include other templates (Auto-DevOps does).
* Metadata `raw` = `"https://gitlab.com/gitlab-org/gitlab/-/raw/master/lib/gitlab/ci/templates/#{location}"` regardless of instance version (:12, 28-35, 65-71) — **not** the bytes actually used.

### 3.6 `component` (file/component.rb) — see §6 for resolution
* `validate_location!` only checks String (no extension check) (:48-52).
* Context: `context.project&.repository` required, else "Unable to use components outside of a project context" (:54-58) — so components cannot be used from inside remote/template files.
* Content: `Ci::Components::FetchService.new(address: location, current_user: context.user, …).execute` (:92-104); missing content → the service's message (:60-62).
* Before loading: a component whose header has `spec:include` is rejected: "Component `` `x` `` cannot use `` `spec:include` ``. This keyword is not supported in components" (:64-88).
* Nested context: component project + sha (bundle if bundled), user, pipeline variables, `component_data` = `{name, sha, version, reference}` slice (:106-116, 170-173). Nested `local:` includes resolve in the component repo at the component sha (and inherit `component_data`, local.rb:94).
* Metadata: `blob` = component project blob URL at sha/path (nil for bundles), `raw: nil`, `extra: {}`, `component: {project:, sha:, name:, version:, reference:}` ("never expose this data in the response") (:36-46, 146-168).

### 3.7 `artifact` (file/artifact.rb) — child pipelines only
* Context (:48-58): "Including configs from artifacts is only allowed when triggering child pipelines" (no `parent_pipeline`); "Job must be provided when including configs from artifacts"; "Job `` `j` `` not found in parent pipeline or does not have artifacts!" (`parent_pipeline.find_job_with_archive_artifacts(name)` = latest build with downloadable artifacts, app/models/ci/pipeline.rb:1572-1574).
* Content: `Gitlab::Ci::ArtifactFileReader.new(job, max_archive_size: max_artifacts_content_include_size).read(location, max_size: same)` (:21-35; default 5 MiB, app/models/application_setting_implementation.rb:151). Reader errors (lib/gitlab/ci/artifact_file_reader.rb:17-70): "Job doesn't exist", "Job `` `n` `` (id) does not have artifacts", "Artifacts archive for job `` `n` `` is too large: X exceeds maximum of Y", "Job `` `n` `` (id) has missing artifacts metadata and cannot be extracted!", "The file `` `p` `` in job `` `n` `` is too large: X exceeds maximum of Y", "Path `` `p` `` does not exist inside the `` `n` `` artifacts archive!", "Path `` `p` `` has invalid size in the zip!", "Path `` `p` `` was expected to be a file but it was a directory!". Empty → "File `` `x` `` is empty!" (:60-62).
* Metadata: `location`, `extra: {job_name:}` — no `blob`/`raw` keys (:41-46).
* `trigger:include` allows at most 3 entries (lib/gitlab/ci/config/entry/trigger.rb:67, 77-80); `job:` dependencies are validated by YamlProcessor (lib/gitlab/ci/yaml_processor.rb:103-112).

---

## 4. include:rules, inputs, integrity, cache

### 4.1 include:rules (lib/gitlab/ci/config/external/rules.rb)
* Composed eagerly in `Rules#initialize` because files are expanded before `Entry::Root#compose!` (:10-21). Entry: `Entry::Include::Rules` (array, presence) of `Entry::Include::Rules::Rule` with **allowed keys `if exists when changes`** and **`when` ∈ `never always`** (lib/gitlab/ci/config/entry/include/rules/rule.rb:13-14, 26-35). `exists` uses the job `Exists` entry (string/array of ≤50 paths — limit disabled for include rules via metadata, rule.rb:21-24 — or hash `paths|regexp` + `project` + `ref`); `changes` uses the job `Changes` entry (`paths|regexp`, `compare_to`) (lib/gitlab/ci/config/entry/rules/rule/exists.rb, changes.rb:33-53).
* Invalid → `InvalidIncludeRulesError` (a `Mapper::Error`) "include:#{first entry error}" (:18) → e.g. "include:rule config contains unknown keys: invalid", "include:rule when unknown value: on_success" (derived from entry location formatting, lib/gitlab/config/entry/validator.rb:10-16, node.rb:92-97; specs only regex-match, rules_spec.rb:47, 171). Messages are **downcased** by the validator.
* Evaluation (:23-45): no rules → `always`; first rule whose clauses all match → its `when` (nil ⇒ pass); none → `never`. `pass?` = `when != 'never'`. Clause `ParseError` → "include:#{message}" (:31-32).
* Clauses get `(context.pipeline, context)` (:37-39):
  * `if:` → `Expression::Statement.new(expr, context.variables_hash).truthful?` (lib/gitlab/ci/build/rules/rule/clause/if.rb:11-14) — raw variable values of the **current include context** (empty in remote/template subtrees).
  * `exists:` → files of **`context.project` at `context.sha`** (the includer's repo — another project's when nested in a project include; docs includes.md:476-553), via `top_level_worktree_paths` (tree blobs) or `all_worktree_paths` (`ls_files`) (context.rb:78-88; exists.rb:83-98). Globs expanded with `expand_existing` over **expanded** variables (`variables_hash_expanded`; unknown vars kept literally) (exists.rb:239-241). `fnmatch(FNM_PATHNAME|FNM_DOTMATCH|FNM_EXTGLOB)`; >50 000 comparisons ⇒ treated as **true** (exists.rb:9, 130-160). `exists: {project:, ref:}` switches context with `read_code` permission: errors "rules:exists:project `` `p` `` not found or access denied", "rules:exists:ref `` `r` `` is not a valid ref in project `` `p` ``" (exists.rb:183-227). No project in context ⇒ false.
  * `changes:` → uses **the top-level pipeline object** (carried through `mutate`), `pipeline.changed_paths` or `modified_paths_since(compare_to_sha)`; **if the pipeline has no diff info, the clause is true** (`return true unless modified_paths`) (changes.rb:17-31, 112-130). `compare_to` invalid → "rules:changes:compare_to is not a valid ref".
  * `regexp:` variants exist for both (19.2, docs includes.md:478-482, 557-561) with length/time limits (lib/gitlab/ci/build/rules/rule/clause.rb:18-39).

### 4.2 include:inputs
* `params[:inputs]` passed as `inputs:` to the file's `Yaml::Loader` (base.rb:147-155). Not variable-expanded (§2.4). Requires the file to have a `spec` header, else "Given inputs not defined in the `` `spec` `` section of the included configuration file"; non-hash → "Given inputs must be a hash" (interpolator.rb:42-47). Unknown inputs → "unknown input arguments: a, b" (lib/gitlab/ci/config/interpolation/inputs.rb:37-41). Up to 3 interpolation errors are joined with ", " (interpolator.rb:30-38). (Input typing/defaults/rules belong to the interpolation research note.)
* Because duplicates are not deduplicated, the same file included twice with different inputs yields two independently interpolated copies merged in order.

### 4.3 include:integrity — remote only, SHA-256 base64 (§3.4). Entry-level format rules (base_include.rb:38-52): "integrity can only be specified for remote includes", "integrity hash must start with 'sha256-'", "integrity hash must be base64 encoded" (only enforced where `Entry::Include` validates, §1.3).

### 4.4 include:cache — remote only, `true` (1 h) or duration (min 1 minute at entry level, max 1 day enforced at runtime) (§3.4).

### 4.5 Entry-level include schema (when it applies)
`Entry::Include` allowed keys: `local file remote project ref integrity cache` + `template artifact inputs job rules component` (lib/gitlab/ci/config/entry/include.rb:16-17; concerns/base_include.rb:20). Messages are `"<location> config <msg>"` downcased: "must specify the job where to fetch the artifact from" (include.rb:25-27), "must specify the file where to fetch the config from" (base_include.rb:34-36), integrity and cache messages above, "should be a hash or a string" (validators.rb:264-268), "includes config should be an array or a string" / "is too long (maximum is N)" (base_includes.rb:24-31).

---

## 5. External::Context

### 5.1 Limits and deadlines
| limit | value / source | where enforced |
|---|---|---|
| max includes (whole tree incl. header includes, duplicates) | `ci_max_includes`, default **150** (db/structure.sql:14664; application_setting_implementation.rb:333) | verifier.rb:59-63, `count > max` ⇒ "Maximum of 150 nested includes are allowed!" |
| total YAML size | `ci_max_total_yaml_size_bytes`, default **314572800** (=2 MiB×150) (db/structure.sql:14684; impl.rb:60) | verifier.rb:52-53, 69-73 "Total size of combined CI/CD configuration is too big" |
| single YAML size / depth | `max_yaml_size_bytes` 2 MiB, `max_yaml_depth` 100 (db/structure.sql:14529-14530) | lib/gitlab/config/loader/yaml.rb:21, 74-97 ("The provided YAML is too big", "The parsed YAML is too big"); remote `max_bytes` |
| artifact include | `max_artifacts_content_include_size` 5 MiB | artifact.rb:26 |
| interpolation output | 10 × `max_yaml_size_bytes`, shared tracker across tree | interpolation/size_tracker.rb:8-47; context.rb:73, 120 |
| overall deadline | `TIMEOUT_SECONDS` = env `GITLAB_CI_CONFIG_FETCH_TIMEOUT_SECONDS` default 30, clamp 0..60; 90 s if FF `ci_config_fetch_timeout_override` (root namespace) | config.rb:13-15, 57, 303-311; context.rb:124-130, 200-204 → "Request timed out when fetching configuration files." |
| Gitaly per-call | `GITLAB_CI_CONFIG_GITALY_TIMEOUT_SECONDS` default 10 (thread-local) | config.rb:16-18, 236; gitaly_timeout.rb |
| HTTP | open 10 s, read 30 s (env, clamp 1..60) | config.rb:19-20 |
| parallel remote | 4 | context.rb:42 |
| nesting depth | **none** | — |

**Quirk (derived, important):** `total_file_size_in_bytes` is initialised to 0 in every `Context.new` (context.rb:72) and is *not* copied by `mutate` (context.rb:108-122). Each nested Verifier runs on the nested context, so the "total" size check effectively applies **per include list (per level of one parent)**, not to the whole tree. And it measures `ObjectSpace.memsize_of(String)` (Ruby heap size incl. object header/capacity), not bytes.

### 5.2 `expandset` and `includes` metadata
* `expandset`: Array of `File::*` objects, shared by reference across the whole tree via `mutate` (context.rb:62, 111). Header (`spec:include`) files are appended too (same Verifier). The internal wrapper include is skipped only at top level (verifier.rb:20-22).
* `Context#includes = expandset.map(&:metadata)` (context.rb:162-164), exposed as `Config#metadata[:includes]` (config.rb:190-195) → Lint API `includes` (lib/gitlab/ci/lint.rb:139-170; doc/api/lint.md:246-255).
* Per-entry keys: `type`, `context_project` (includer's project full_path or nil), `context_sha` (includer's sha) (base.rb:63-69) + per type: `location` (masked), `blob`, `raw`, `extra` (local: other params; project: `{project, ref}`; remote/template/component: `{}`; artifact: `{job_name}`, no blob/raw), and component's private `component:` hash (§3). **Not recorded:** the including file's path, the include entry's index/line/col, a parent pointer, the resolved project/sha for `project:` includes except as embedded in the blob URL, whether the entry was a `spec:include` (inputs-only) file, rules outcome, inputs, content hash.
* `Config#included_templates` / `included_components` derive from this list (config.rb:178-184).

### 5.3 Batching / parallelism
* Local & Project content: `BatchLoader` keyed by project; all files of one Verifier pass are fetched by a single `blobs_at` per project (local.rb:60-84, project.rb:114-125). Project lookup and access checks are BatchLoader/SafeRequestStore-memoised per request (project.rb:71-112).
* Remote: async HTTP, ≤4 in flight (context.rb:132-140; remote.rb:19-21, 104-110).
* Components: resolved one by one in pass 2 (FetchService), each fetching its two candidate paths in one Gitaly call (instance_path.rb:233-256).
* `Context#mutate` returns a fresh Context sharing the mutable holders listed in §3.1; `filter_state` is a shared Hash so nested filtering is visible at the top (context.rb:63-66, 119; context_spec.rb:200-203).

### 5.4 EE
`EE::…::External::Context` only adds a scan-profile context accessor (ee/lib/ee/gitlab/ci/config/external/context.rb), set on the top context only (ee/lib/ee/gitlab/ci/config_ee.rb:122-127) and not propagated by `mutate`. EE `ConfigEE#build_config` post-processes the **already-merged** config (required instance template deep-merged on top — template wins, its own includes are *not* processed (ee/lib/gitlab/ci/config/required/processor.rb:14-33, FF `required_pipelines` default off); pipeline-execution-policy stage enforcement; scan-execution-policy and scan-profile job injection; dependency-firewall wrappers) (config_ee.rb:29-38).

---

## 6. Components

### 6.1 Address syntax (lib/gitlab/ci/components/instance_path.rb)
* Matches only if `address.include?('@') && address.start_with?("#{Gitlab.config.gitlab.server_fqdn}/")` (:16-22), else "Component '…' - the component path is not supported" (app/services/ci/components/fetch_service.rb:20-24). `server_fqdn` = host + `:port` if non-standard + `relative_url_root` (config/settings.rb:25-33). Users normally write `$CI_SERVER_FQDN/…` (expanded by VariablesExpander).
* `full_path, reference = address.split('@', 2)` (:25); `instance_path` = full_path minus the fqdn prefix (:315-318); **project path = everything before the last `/`, component name = after it** (:73-81, 320-330) — component names cannot contain `/`.
* Project: `Project.find_by_full_path(path, follow_redirects: true)` (:44-53).

### 6.2 Version resolution (`sha`, :55-64, 286-313)
`find_catalog_version&.sha || sha_by_released_tag || sha_by_ref`:
1. If the project is a catalog resource: `~latest` → `versions.latest` (highest semver, **no prereleases**); `1` / `1.2` (regex `/^\d+(\.\d+)?$/`) → `versions.latest(major[, minor])`; anything else → `versions.by_name(ref)` = release whose **tag == ref** (app/models/ci/catalog/resources/version.rb:28, 52-62; ordering app/models/concerns/semantic_versionable.rb:10-14).
2. `project.releases.find_by_tag(ref)&.sha`.
3. `project.commit(ref)&.id` — any branch/tag/SHA Gitaly can resolve.
`matched_version` = the catalog version's semver string (keeps a `v` prefix if the tag had one, semantic_versionable.rb:24-30), nil for branch/SHA/non-catalog (:66-71). Docs claim SHA > tag > branch precedence (doc/ci/components/_index.md:194-212); the code order is catalog-release-tag → release tag → Gitaly ref resolution. The full comparison, form by form, is in [ADR-0013](../decisions/0013-component-version-resolution.md).
FetchService errors (fetch_service.rb:19-77), prefix `"Component '#{address}' -"` (address **unmasked**): "the component path is not supported"; "The ~latest version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead."; "The partial semantic version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead." (only if nothing resolved — a literal ref named `1.2` on a non-catalog project *does* resolve); "Only released versions of GitLab-maintained components can be used on this instance. Use a version such as `` `1.2.3` ``, `` `1.2` ``, or `` `~latest` `` instead."; "content not found" (also for a nonexistent project); access denied → "project is `` `Internal` ``, it cannot be accessed by an External User" or "project does not exist or you don't have sufficient permissions". Access = `:download_code` (instance_path.rb:274-280) + EE pipeline-execution-policy access (ee/lib/ee/gitlab/ci/components/instance_path.rb:12-25).

### 6.3 Template file layout
`templates/<name>.yml` first, then `templates/<name>/template.yml` (:202-212, 258-264); only `.yml`. Both fetched in one batched Gitaly call; Redis cache `ci_component_content:v1:#{project.id}:#{sha}:#{path}` if FF `ci_cache_component_includes` (:214-271). Catalog name pattern `[\w.-]+` (app/models/ci/catalog/components_project.rb:8-11) is *not* enforced at include time.

### 6.4 Bundled components (undocumented; cells/air-gap related — partly uncertain)
`fetch_content!` first tries a **bundle** (`Ci::Catalog::BundledResource` rows + object-storage JSON `{format_version:1, name, version, sha, entry_path, files}`) for `(server_fqdn, full_path)` and semver/`~latest`/partial (:30-42, 101-200; lib/gitlab/ci/catalog/bundle/format.rb, reader.rb; app/models/ci/catalog/bundled_resource.rb). A hit wins over the project repo and **skips the access check**. Nested `local:` includes are then read from `bundle.files` (local.rb:20-24, 39-41); bundle collection forbids non-local, variable, wildcard includes and `spec:include` and requires `rules:exists:project` (lib/gitlab/ci/catalog/bundle/collector/include_file.rb:49-97). Populated via `SyncClient` from `/api/v4/ci/catalog/bundled_components` (bundle/sync_client.rb).

### 6.5 Component context
`spec:component: [name, sha, version, reference]` (lib/gitlab/ci/config/header/component.rb:16-27; spec.rb:30-33) whitelists which of the component data (`component.rb:170-173`) is available as `$[[ component.x ]]`; the interpolator slices by the header's list (interpolator.rb:127-129). `version` empty unless catalog release; `reference` = text after `@` (doc/ci/yaml/_index.md:1390-1398). Component data propagates into nested `local:` files of the component (local.rb:94) but not across `project:` includes.

---

## 7. Header-level includes: `spec:include`

* Schema: `spec` keys `inputs include component description` (lib/gitlab/ci/config/header/spec.rb:11-33). `spec:include` = `Header::Includes` of `Header::Include` with **only** `local file remote project ref integrity cache` (header/include.rb:11-15) — no `rules`, `inputs`, `template`, `component`, `artifact`. Validated during header compose (interpolator.rb:51, 73-79).
* Processing: in `Interpolator#spec` (interpolator.rb:85-99) — if `spec[:include]` present and an `external_context` exists, run `External::Header::Processor.new(full_spec, external_context).perform` and use `processed[:inputs]`.
  * `Header::Processor` = `External::Processor` with `Header::Mapper` (header/processor.rb:13-18) → same Normalizer/Filter/LocationExpander/VariablesExpander, but `Header::Mapper::Matcher` with classes `[Local, Remote, Project]` marked `inputs_only!` (header/mapper/matcher.rb:15-30), same Verifier (so **header include files count toward max includes and appear in `includes` metadata**).
  * Inputs-only files are loaded with Yaml::Loader but **not** include-expanded (base.rb:241-243) and may contain only the `inputs` key: "Header include file `` `x` `` contains unknown keys: #{unknown_keys}" where `unknown_keys` is a Ruby Array inspect, e.g. `[:include]`, `[:image, :script]` (base.rb:122, 125-134; header/processor_spec.rb:314, 344).
  * Merge: files' `{inputs: …}` deep-merged in order, then the inline spec (inline wins), then `include` deleted; then duplicate check across *all* files + inline: "Duplicate input keys found: a, b. Input keys must be unique across all included files and inline specifications." (header/processor.rb:20-37). Errors become interpolation errors of the declaring file ("`` `file`: … ``") (interpolator.rb:96-98).
  * Matcher errors read "… does not have a valid subkey for header include. Valid subkeys are: `` `local`, `remote`, `project` ``" (matcher.rb:22-25 with header/mapper/matcher.rb:28-30).
* **Context used** (FF `ci_spec_include_own_context`, beta, default_enabled **true**, config/feature_flags/beta/ci_spec_include_own_context.yml): the declaring file's own `expanded_context` (base.rb:160-166), i.e. locations resolve against the repo/sha of the file containing `spec:`; for root config it is the top context (config.rb:221). In remote/template files `local:` therefore fails ("Local file `` `x` `` does not have project!", remote_spec.rb:569-600). Flag off ⇒ caller's context (logged as divergence, base.rb:174-206). Docs doc/ci/yaml/_index.md:1293-1361.
* Components cannot use `spec:include` (§3.6). `FindPipelineInputsService` reuses the Header::Processor for the "run pipeline" form (app/services/ci/pipeline_creation/find_pipeline_inputs_service.rb:121-151).

---

## 8. Error catalogue (verbatim templates), limits, feature flags

`x`, `p`, `r` etc. are masked expanded values. Backticks are literal.

| message | source |
|---|---|
| `Each include must be a hash or a string` | mapper/normalizer.rb:31 |
| ``` `#{location.to_json}` does not have a valid subkey for include. Valid subkeys are: `local`, `project`, `remote`, `template`, `artifact`, `component` ``` | mapper/matcher.rb:23-25 |
| ``` Each include must use only one of: `local`, `project`, `remote`, `template`, `artifact`, `component` ``` | matcher.rb:27-28 |
| ``` `#{type}` includes are not allowed in this context. Allowed include types are: `…` ``` (dormant) | matcher.rb:42-44 |
| `Maximum of #{max_includes} nested includes are allowed!` | mapper/verifier.rb:62 |
| `Total size of combined CI/CD configuration is too big` | verifier.rb:72 |
| ``Included file `x` needs to be a string`` | file/base.rb:95, component.rb:51 |
| ``Included file `x` does not have YAML extension!`` | base.rb:97 |
| ``Included file `x` is empty or does not exist!`` | base.rb:106 |
| `` `x`: #{yaml_or_interpolation_error} `` | base.rb:110 |
| ``Header include file `x` contains unknown keys: #{array.inspect}`` | base.rb:133 |
| ``Included file `x` contains no configuration!`` | base.rb:238 |
| ``Local file `x` does not have project!`` / ``does not exist!`` / ``is empty!`` | local.rb:42, 48, 50 |
| ``Project `p` not found or access denied! Make sure any includes in the pipeline configuration are correctly defined.`` | project.rb:55 |
| ``Project `p` reference `r` does not exist!`` | project.rb:57 |
| ``Project `p` file `x` does not exist!`` / ``is empty!`` | project.rb:63, 65 |
| ``Remote file `x` does not have a valid address!`` | remote.rb:58 |
| ``Remote file `x` could not be fetched because the response was empty!`` | remote.rb:140 |
| ``Remote file `x` could not be fetched after 3 attempts because of a socket error!`` | remote.rb:150 |
| ``Remote file `x` could not be fetched after 3 attempts because of HTTP error!`` | remote.rb:162 |
| `Remote file could not be fetched because #{e}!` | remote.rb:166 |
| `` `x`: The provided YAML is too big `` | remote.rb:168 |
| ``Remote file `x` could not be fetched after N attempt(s) because of HTTP code `C` error!`` | remote.rb:183 |
| ``Remote file `x` failed integrity check!`` | remote.rb:245 |
| ``Remote file `x` could not be fetched after 3 attempts because of a timeout error!`` | context.rb:22-25 (via config.rb:206) |
| ``Template file `x` is not a valid location!`` | template.rb:44 |
| `Including configs from artifacts is only allowed when triggering child pipelines` | artifact.rb:51 |
| `Job must be provided when including configs from artifacts` | artifact.rb:53 |
| ``Job `j` not found in parent pipeline or does not have artifacts!`` | artifact.rb:55 |
| ``File `x` is empty!`` | artifact.rb:61 |
| `Unable to use components outside of a project context` | component.rb:57 |
| ``Component `x` cannot use `spec:include`. This keyword is not supported in components`` | component.rb:85-86 |
| `Component '#{address}' - …` (6 variants, §6.2) | fetch_service.rb:22-74 |
| `include:#{entry error}` / `include:#{clause parse error}` | rules.rb:18, 32 |
| `rules:exists:project `p` not found or access denied`; ``rules:exists:ref `r` is not a valid ref in project `p` ``; `rules:changes:compare_to is not a valid ref` | exists.rb:205-206, 221-223; changes.rb:127 |
| `Duplicate input keys found: …. Input keys must be unique across all included files and inline specifications.` | header/processor.rb:36-37 |
| `Given inputs must be a hash`; ``Given inputs not defined in the `spec` section of the included configuration file`` | interpolator.rb:42, 46 |
| `Request timed out when fetching configuration files.` | config.rb:15 |
| `CI configuration fetch from Gitaly timed out. This may indicate Gitaly service slowness or an outage.` | config.rb:16-17 |
| `Invalid configuration format` (non-hash or HTML), `Invalid YAML syntax`, Psych message | lib/gitlab/config/loader/yaml.rb:36-47, 55 |

Feature flags touching includes (default_enabled from config/feature_flags/**):
| flag | type | default | effect |
|---|---|---|---|
| `ci_spec_include_own_context` | beta | **true** | spec:include resolves in declaring file's context (base.rb:161) |
| `ci_cache_project_includes` | ops | false | Redis cache for project include blobs (project.rb:161) |
| `ci_cache_component_includes` | ops | false | Redis cache for component blobs (instance_path.rb:271) |
| `ci_config_local_file_verbose_logging` | ops | false | logging only (local.rb:187) |
| `ci_config_fetch_timeout_override` | ops | false | 90 s deadline (config.rb:306) |
| `ci_inputs_default_interpolation` | beta | false | interpolate input defaults (interpolator.rb:106-111) |
| `ci_limit_spec_inputs_count`, `ci_validate_spec_input_rules` | gitlab_com_derisk | false | header inputs limits/rules (header/inputs.rb:16, 39-44) |
| `ci_yaml_dumper_quote_disallowed_scalars` | — | (not checked) | how the internal wrapper/bridge include YAML is dumped (project_config/source.rb:62; app/models/ci/bridge.rb:237) |
| `required_pipelines` (EE) | ops | false | required instance template merge (config_ee.rb:118-120) |
`ci_cache_remote_includes` was removed (cache GA in 19.0, docs doc/ci/yaml/_index.md:559-564).

---

## 9. Where include processing is entered

* **Pipeline creation**: `Chain::Config::Process` → `YamlProcessor.new(command.config_content, pipeline:, sha:, user:, parent_pipeline:, pipeline_config:, inputs: pipeline_config.inputs_for_pipeline_creation)` (lib/gitlab/ci/pipeline/chain/config/process.rb:11-17, 53-65). `config_content` comes from `Ci::ProjectConfig` sources (lib/gitlab/ci/project_config.rb:18-24): `ProjectSetting` produces `include: [{local: ci_config_path, inputs: …}]` / `{project:, file:, ref:}` (for `path@group/project:ref`) / `{remote: url}` (project_setting.rb:9-38, 59-78); `AutoDevops` → `{template: 'Auto-DevOps.gitlab-ci.yml'}`; `Bridge` (child pipelines) → `include: <trigger:include>`. All set `internal_include_prepended? = true` (inputs then travel on the wrapper include, source.rb:45-48).
* **Lint** (`Gitlab::Ci::Lint`, lib/gitlab/ci/lint.rb:179) passes raw content directly — no wrapper; so error prefixes and limits counting differ slightly between lint and real pipelines (derived).
* Top context: `sha || project.repository.root_ref_sha`, variables from `config_variables`, user, parent_pipeline, pipeline_config, pipeline_policy_context (config.rb:256-274).

---

## 10. Implications for a Go reimplementation

### 10.1 Offline resolvability by include type
| type | offline? | what is needed |
|---|---|---|
| `local` (top level) | **yes** | git checkout/tree at the pipeline sha. Wildcards need the full path list of that tree (emulate RE2 translation + ls-tree order). `rules:exists` needs the tree; `rules:if` needs a variables set; `rules:changes` needs a changed-path list (or "no diff ⇒ true"). |
| `local` inside project/component | only with a snapshot of *that* repo at *that* sha | resolver keyed by `(project_full_path, sha, path)` |
| `project` | needs repo snapshot **and** ref→sha resolution (Gitaly rev-parse semantics: `HEAD` = default branch, tag beats branch for short names) + permission model (`download_code`; EE policy-project exceptions) | `git ls-remote`/fetch can emulate content; permissions cannot be emulated offline → assume allowed, record as assumption |
| `component` | needs catalog DB state (catalog resource? releases, semver versions, prerelease flags), redirects, repo at sha, bundles; server FQDN+relative_url_root | resolve once online → lock `(address) → (project, sha, path, version, reference)`; offline from lock + repo snapshot |
| `remote` | network; content mutable; instance cache (TTL) makes even GitLab non-deterministic | fixture store keyed by URL + sha256; verify `integrity` locally |
| `template` | must match the **GitLab server version's** `lib/gitlab/ci/templates/` (incl. EE `Security/`) | vendor templates per GitLab version; lock template name → content sha256 + GitLab version |
| `artifact` | needs parent pipeline job artifacts (zip + metadata) | only as user-supplied files; mark child-pipeline-only |

### 10.2 Making external resolution explicit and reproducible
Proposed lock entry (one per *resolved include edge*, including duplicates and `spec:include` edges):
```
edge_id, parent_file_id, include_yaml_path (e.g. include[2]) + line:col, kind (include|spec_include|internal_wrapper),
raw_spec (as written), expanded_spec (after $VAR expansion; record which variables were used),
rules_result + evidence (variables read, exists paths checked, changed paths source),
type, resolved_identity:
  local:     {project, sha, path}
  project:   {project (as written + canonical), ref, sha, path}
  remote:    {url, sha256, fetched_at, cache_ttl}
  template:  {name, gitlab_version, sha256}
  component: {address, project, sha, path(templates/x.yml|templates/x/template.yml), version, reference, bundle?: true}
  artifact:  {job, path, sha256}
content_sha256, inputs (canonical JSON) + digest, context_project/context_sha (GitLab-compatible metadata)
```
Modes: `--online` (resolve + write lock), `--locked` (fail on any edge not in lock or hash mismatch), `--offline` (local only; others from lock/fixtures). Emulate GitLab metadata (`includes` list) as a projection of the lock for Lint-API parity.

Server state to snapshot or parametrize: CI/CD variables (instance/group/project, protected flags, masked values for masking), predefined variables (project + pipeline: ref, sha, source, MR, tag…), application settings (`ci_max_includes`, `ci_max_total_yaml_size_bytes`, `max_yaml_size_bytes`, `max_yaml_depth`, `max_artifacts_content_include_size`), feature-flag states (§8), `server_fqdn` (+relative_url_root), user permissions/visibility/external-user status, project path redirects, releases + catalog versions, bundled resources, Gitaly (blobs, trees, ref resolution, regexp file search), outbound HTTP policy (blocked local network), Redis caches (remote include TTL cache makes GitLab itself time-dependent).

### 10.3 Behaviours to replicate exactly (easy to get wrong)
* Merge: Ruby `Hash#deep_merge!` with insertion-ordered maps; arrays/scalars/null replace; key position from first insertion. Use an ordered map in Go and Ruby merge! semantics.
* `include` key removal, *except* when a list resolves to zero files (key survives; top level then validated by `Entry::Includes`).
* No dedup; count every edge (incl. header includes) toward `ci_max_includes`; `>` comparison; no depth limit; cycle ⇒ limit error.
* Pipeline order: Normalizer (string: expand then classify) → rules → wildcard/`file:` expansion → expand vars → match → verify; wildcard on unexpanded hash values.
* Variable expansion: `$X`/`${X}`/`%X%`, unknown→"", raw values, single pass (string form effectively twice); rules use expanded values with unknown kept.
* Nested context table (§3.1), especially remote/template resets and project includes keeping pipeline variables.
* Error selection order (first invalid file's first error; nested errors raise eagerly) and message texts (masking with `[MASKED]` + `x` padding to token byte length; downcased entry errors; Ruby `Array#inspect` in header unknown-keys message).
* Per-level total-size accounting with `memsize_of` — cannot be bit-exact in Go; recommend byte-size approximation and document the deviation.
* Root wrapper: decide whether to emulate the `include: [{local: .gitlab-ci.yml}]` wrapper (pipeline creation) or raw (Lint); they differ in prefixes, counting and inputs handling.

### 10.4 Where provenance is lost in GitLab (and must be preserved by us)
1. **Parsing**: `YAML.safe_load` → plain Ruby hashes; no marks at all (lib/gitlab/config/loader/yaml.rb:30-35). Multi-doc files are split by the regex `/^---\s+/` *before* parsing (lib/gitlab/config/loader/multi_doc_yaml.rb:9, 43-53), so even Psych error line numbers of the 2nd document are relative to that document. ⇒ Parse with node positions (yaml.v3 `Node`) and add the per-document line offset.
2. **Interpolation**: `$[[ … ]]` replaces scalars inside the parsed hash; resulting values have two origins (template text in the included file; input value at the include site in the includer, or a spec default in the header / spec:include file). ⇒ record both.
3. **Location expansion**: variables are substituted (and masked in metadata); the raw spec is discarded. ⇒ keep raw + expanded + variable provenance.
4. **deep_merge**: only the winning value survives; per-key origin, overridden values, and the fact that a job is a union of several files are lost; key *position* comes from the first contributor while the *value* comes from the last. Arrays replaced wholesale; explicit null erases. ⇒ for every map key keep `{position_origin, value_origin, overridden: [origins…]}`; for merged maps keep per-child origins.
5. **`include` deletion**: include statements vanish from the config; `context.includes` is a flat list without parent pointers, include index, line/col, or kind (spec:include vs include); internal wrapper omitted; `context_project/sha` is the only (ambiguous) link to the includer. ⇒ maintain an explicit include DAG (edges as in §10.2) and attach `include_chain` (edge ids from root) to every node.
6. **Duplicates**: the same file content can contribute several times with different inputs/contexts. ⇒ node identity must be (file, edge), not file.
7. **Errors**: nested include errors carry no chain. ⇒ our diagnostics should print `file:line:col` of the failing include entry plus the chain.
8. Later stages (extends, `!reference`, `default:` inheritance, EE policy injections and required template merged *on top*, ee/lib/ee/gitlab/ci/config_ee.rb:29-38) introduce values with no user-file origin at all ⇒ synthetic origins (e.g. `policy:<id>`, `template:required:<name>`).

---

## 11. Open questions / uncertainties
* ActiveSupport `deep_merge!` and Psych behaviour are from external gems (not in repo); stated from known semantics.
* Gitaly `SearchFilesByName` ordering and `FindCommit` ref-resolution precedence (tag vs branch vs SHA) are Gitaly-side; docs claim tag beats branch for project includes and SHA > tag > branch for components. For components the Ruby order is settled from code in [ADR-0013](../decisions/0013-component-version-resolution.md); the Gitaly-side cases were probed on tier 2 on 2026-12-18 (a tag wins over a branch of the same name, a ref over an abbreviated SHA; see its "What was observed").
* Claims marked (derived) about top-level `Entry::Include` validation being bypassed, hash-form `local:` wildcards with variables, double expansion of string-form includes, and nested-error ordering are inferred from code order and not covered by specs I found — worth confirming with a live GitLab before encoding as compatibility tests.
* `include:cache` with an unparseable string at the File level: `ChronicDuration.parse` may return nil → `nil.seconds` (possible exception) — not verified.
* Whether environment-scoped CI/CD variables are visible to include expansion (`environment: nil` passed) — depends on variable builder scope filtering not read here.
* Bundled components: behaviour read from code only; no user docs found (grep of doc/ci/components/_index.md).
