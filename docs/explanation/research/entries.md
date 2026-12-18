---
title: "Entry tree"
description: "How GitLab's Entry tree validates and composes the configuration, with upstream path:line references."
audience: contributors
---

# The Entry validation and composition tree (`Entry::Root.new(config).compose!`)

> Research note, Phase 0. Reference: `gitlab-org/gitlab` (CE+EE) @ `e550935b1397` (v19.7.0-ee, the pin of ADR-0007; first written against `0f651619c804`, 19.8.0-pre, then corrected).
> All paths are relative to that repository.
Citations are `file:line` (line numbers from that commit).

## 0. Method and confidence

* Read every file in `lib/gitlab/config/entry/`, `lib/gitlab/ci/config/entry/**`, `ee/lib/ee/gitlab/ci/config/entry/**`,
  `ee/lib/gitlab/ci/config/entry/**`, plus the consumers (`lib/gitlab/ci/config.rb`, `lib/gitlab/ci/yaml_processor.rb`,
  `lib/gitlab/ci/yaml_processor/result.rb`) and the server-side constants the entries reference.
* **Empirical verification.** I loaded the *real* GitLab entry classes (unmodified, from the checkout) into Ruby 3.3.6 with
  ActiveModel/ActiveSupport **8.0.5.2** (the version pinned in `Gemfile.lock:428,440`) and `gitlab_chronic_duration 0.13.0`
  (`Gemfile.lock:1043`), stubbing only Rails/DB/server dependencies (Feature flags, `Ci::Build.failure_reasons`,
  `Gitlab::UntrustedRegexp`, the expression `Statement`, JSON-schema validator, `CurrentSettings`). The harness followed
  the same approach as [`tools/oracle-spike`](../../how-to/run-the-oracle-spike.md). Every error string
  quoted below with "(verified)" was produced by that harness. Things depending on stubbed pieces (RE2 regexp validity,
  expression syntax, JSON-schema message text, input builder errors) are **not** verified and are flagged.
* `gems/gitlab-ci-config/` currently only contains the CI *expression lexer* (`Gitlab::Ci::Pipeline::Expression::Lexer`,
  lexemes, `Token`; `gems/gitlab-ci-config/README.md`, `gems/gitlab-ci-config/lib/gitlab_ci_config.rb`). **No Entry
  classes have been extracted yet**; everything below lives in `lib/` / `ee/lib/`.

---

## 1. Framework mechanics (`lib/gitlab/config/entry/*.rb`)

### 1.1 Building blocks

| Piece | File | Role |
|---|---|---|
| `Node` | `lib/gitlab/config/entry/node.rb:9-152` | Base class. Holds `@config` (raw value), `@metadata`, `@entries` (children), `@warnings`; accessors `key`, `parent`, `default`, `description`, `deprecation` (`node.rb:12-13`). |
| `Factory` | `lib/gitlab/config/entry/factory.rb:9-94` | Builds a child node from a value + attributes (key, parent, default, description, deprecation, inherit, reserved) + metadata. |
| `Configurable` | `lib/gitlab/config/entry/configurable.rb:17-124` | `entry`/`dynamic_helpers` DSL; composes declared children of a Hash config. Auto-includes `Validatable` and `validates :config, type: Hash, unless: :skip_config_hash_validation?` (`configurable.rb:20-26`). |
| `Attributable` | `lib/gitlab/config/entry/attributable.rb:6-35` | `attributes :a, :b, prefix:` defines raw readers `a` (= `config[:a]` if config is a Hash, else nil), `has_a?` (key present, even with nil value), `has_a_value?` (key present and non-nil). Raises if a method name already exists. |
| `Validatable` | `lib/gitlab/config/entry/validatable.rb:6-52` | Per-class ActiveModel validator; `validate(:new)` at construction, `validate(:composed)` after compose; `errors` aggregation. |
| `Validator` | `lib/gitlab/config/entry/validator.rb:6-34` | `SimpleDelegator` around the node + `ActiveModel::Validations` + custom validators; formats messages. |
| `Validators` | `lib/gitlab/config/entry/validators.rb` (+ `validators/nested_array_helpers.rb`) | Custom `EachValidator`s (catalogue §1.12). |
| `Simplifiable` | `lib/gitlab/config/entry/simplifiable.rb:6-45` | `SimpleDelegator` that picks a concrete entry class ("strategy") from the shape of the config. |
| `ComposableHash` | `lib/gitlab/config/entry/composable_hash.rb:10-51` | Node whose Hash keys are user-defined (jobs, variables, id_tokens, inputs, secrets). |
| `ComposableArray` | `lib/gitlab/config/entry/composable_array.rb:9-56` | Node whose Array items are all the same class (services, caches, rules, needs, includes, ports). |
| `Inheritable` | `lib/gitlab/config/entry/inheritable.rb:9-38` | After compose, copies child entries from a "deps" node (used by `Default` and `Processable`). |
| `Undefined` | `lib/gitlab/config/entry/undefined.rb:9-41` | Placeholder: `value` nil, `valid?` true, `errors` [], `specified?` false, `relevant?` false. |
| `Unspecified` | `lib/gitlab/config/entry/unspecified.rb:12-16` | `SimpleDelegator` wrapping a node built from a *default*; only overrides `specified?` → false. |
| `Boolean`, `ArrayOfStrings` | `boolean.rb:9-15`, `array_of_strings.rb:9-15` | Trivial leaf entries (`boolean: true` / `array_of_strings: true`). |

### 1.2 Construction of a node

`Node#initialize(config, **metadata)` (`node.rb:15-26`):
1. store `@config`, `@metadata`, `@entries = {}`, `@warnings = []`;
2. `yield(self)` — the Factory block sets `key`, `parent`, `default`, `description`, `deprecation` (`factory.rb:85-93`);
3. run every *class aspect* (`self.class.aspects`, `node.rb:23-25,123-129`). `Validatable` registers the aspect
   `validate(:new)` on the including class (`validatable.rb:9-13`).

So the `:new` validation already knows `key`/`parent` (hence `location` and `opt()` work) but **no children exist yet**.

Gotcha: `aspects` and `@validations` are *class-level instance variables*, **not inherited by subclasses**
(`node.rb:123-125`, `validatable.rb:39-49`; see the TODO at `composable_hash.rb:13-14`). That is why `Jobs`, `Variables`,
`Caches`, `Services`, `Rules`, … re-`include Validatable` and re-declare `validates :config, type: …`. A subclass that does
not re-include gets **no validations at all** (only case: `Inherit::Default::BooleanStrategy < Boolean` and
`Inherit::Variables::BooleanStrategy < Boolean`, harmless because the strategy condition already guarantees a boolean).

### 1.3 `Factory` and defaults

* `Factory.new(entry_class)` seeds `@attributes = { default: entry_class.default }` (`factory.rb:14-18`).
  `with(...)`/`metadata(...)` merge **compacted** hashes (`factory.rb:25-33`) — so `entry ..., default: nil` does *not*
  erase a class default.
* `create!` (`factory.rb:55-67`): if the value is `nil` (key absent **or explicitly `null`**), returns
  `Unspecified.new(fabricate_unspecified)`; otherwise `fabricate(entry_class, value)`.
* `fabricate_unspecified` (`factory.rb:71-83`): default `nil` → `fabricate(Undefined)`; otherwise a *real* node of
  `entry_class` built from the default value, wrapped in `Unspecified`. That default node is composed and validated like any
  other node, and its `value` is what `foo_value` helpers return; but `specified?` is false so it is excluded from
  `Node#value` aggregation and from inheritance.

Class-level defaults (`self.default`): `Stages.default` = `Config::Stages.wrap_with_edge_stages %w[build test deploy]` →
`[".pre","build","test","deploy",".post"]` (`stages.rb:19-21`, `lib/gitlab/ci/config/stages.rb:11-17`); `Stage.default` =
`'test'` (`stage.rb:17-19`); `Variables.default(**)` = `{}` (`variables.rb:16-18`); `Key.default` and
`Key::SimpleKey.default` = `'default'` (`key.rb:21-23,60-62`); `Publish.default` = `'public'` (`publish.rb:17-19`);
`Product::Variables.default(**)` = `{}` (`product/variables.rb:38-40`); `Simplifiable.default` = nil
(`simplifiable.rb:43`); `Node.default(**)` = nil (`node.rb:121`).
Declared (`entry … default:`) defaults: `Root#default` `{}` (`root.rb:27-29`), `Root#workflow` `{}` (`root.rb:64-66`),
`Processable#only` `Policy::DEFAULT_ONLY = { refs: %w[branches tags] }` (`processable.rb:51-54`, `policy.rb:14`),
`Processable#inherit` `{}` (`processable.rb:73-76`), `Inherit#default` `true`, `Inherit#variables` `true` (`inherit.rb:19-25`).
`Rules::Rule` overrides the `default` reader to always return nil (`rules/rule.rb:79`).

`Publish.default` is **never used** for value: the `publish:` default for pages is computed in `Job#pages_publish_path`
from raw config (`job.rb:268-274`).

### 1.4 `Configurable` DSL and `compose!`

`entry(key, klass, description:, default:, inherit:, reserved:, deprecation:, metadata:)` (`configurable.rb:78-94`) stores a
Factory per key in declaration order and defines helpers (`configurable.rb:101-122`):
* `foo_defined?` → `entries[:foo]&.specified?`
* `foo_entry`   → `entries[:foo]` (may be nil if never created, e.g. parent invalid)
* `foo_value`   → `entries[:foo].value if entries[:foo]&.valid?` (**nil when the child is invalid**)

`dynamic_helpers :jobs` (`root.rb:68`) creates the same helpers for an entry added outside the DSL.
`nodes` returns **dups** of the factories (`configurable.rb:63-67`), so every compose gets fresh factories.

`Configurable#compose!(deps)` (`configurable.rb:28-46`):
```
return unless valid?                 # own :new validation errors => children are never created
Node#compose!                        # (node.rb:32-36) again `return unless valid?`, then yields:
  for each declared node (declaration order):
     next unless config.is_a?(Hash)
     entries[key] = factory.value(config[key]).with(key:, parent: self).create!
  yield (subclass hook)
  entries.each_value { |e| e.compose!(deps) }    # insertion order
```
Only *declared* keys become child nodes; all other keys stay raw and are validated (if at all) by the parent's validators
(`attributes` + `validates`).

### 1.5 The full compose chain and order (example: `Job`)

Ancestors of `Job` (with EE): `EE::…::Job, Job, Processable, Inheritable, Attributable, Validatable, Configurable, Node`
(derived from `ActiveSupport::Concern` dependency resolution: `processable.rb:13-15` includes `Configurable`,
`Attributable` (concerns, deferred to the host class) and `Inheritable` (plain module, included into `Processable`);
`Configurable`'s `included` block then includes `Validatable` (`configurable.rb:20-26`); EE prepended at `job.rb:281`).

`Job#compose!(deps)` therefore runs, in this order:
1. `Processable#compose!` reads `deps&.workflow_entry&.has_rules?` (`processable.rb:93`).
2. `Inheritable#compose!` → `Validatable#compose!` → `Configurable#compose!`: abort if job invalid at `:new`.
3. Create child entries in declaration order: Processable's (`stage only except rules variables inherit environment
   interruptible`, `processable.rb:47-84`), then Job's (`before_script script after_script hooks cache image services timeout
   retry tags artifacts needs coverage release parallel allow_failure id_tokens publish pages inputs`, `job.rb:88-169`), then
   EE's (`dast_configuration identity secrets`, `ee/lib/ee/gitlab/ci/config/entry/job.rb:17-28`).
4. Processable hook: if `has_rules?` (key `rules` present — **even `rules: null`**) or workflow has a `rules` key or the
   project setting `skip_branch_pipelines_for_mrs` → delete the `:only`/`:except` entries unless explicitly defined
   (`processable.rb:95-109`).
5. Compose each child with the same `deps`.
6. `Validatable`: `validate(:composed)` on the job (`validatable.rb:23-32`).
7. `Inheritable#inherit!(deps)` — copy entries from `default:` (`inheritable.rb:12-32`, `processable.rb:130-135`).
8. `validate_against_warnings` unless workflow has rules (`processable.rb:111-124`).

Consequences: composed validations of a job **do not see inherited entries** (6 before 7); inherited entries are
the *default's already-composed node objects* (their `parent` is the `Default` node, so their `location` is
`default:<key>`), and they are **not re-composed or re-validated** in the job's context.

`Root#compose!` calls `super(self)` (`root.rb:96-100`): **`deps` is the Root node for every node in the tree**
(Configurable/ComposableHash/ComposableArray pass `deps` unchanged). Root child order = declaration order
`default include before_script image services after_script variables stages cache workflow`, then `jobs` (added in the
hook, `root.rb:105-116`) — so `default` is composed first, `jobs` last. Note: `default` *inherits* root's top-level
`image`/`before_script`/… entries before root composes them (they are created but not yet composed); they are composed
later by root itself (same object).

Jobs are composed in the Hash order of the (merged, post-`extends`) jobs config (`composable_hash.rb:21-37`).

### 1.6 `value`

* `Node#value` (`node.rb:72-82`): leaf (no children) → raw `@config`; otherwise `{ key => child.value }` for children that
  are `specified? && relevant?` (drops `Unspecified`/`Undefined` and `Hidden`). A `Configurable` node that was invalid at
  `:new` has no children and is therefore a leaf returning the raw config.
* Many entries override `value` (catalogue §3–4). Parents normally read children via `foo_value` (nil if child invalid,
  default value if unspecified).
* `Config#jobs` → `root.jobs_value` → nil if the Jobs entry is invalid (`config.rb:131-135`).

### 1.7 Validation contexts and error collection

* `Validatable#validate(ctx)` → `validator.validate(ctx)` (ActiveModel `valid?(ctx)`): **clears** previous errors, runs
  all validations without `on:` plus those `on: ctx` (`validatable.rb:19-21`).
* `:new` runs in the constructor (§1.2). `:composed` runs at the end of `compose!` (`validatable.rb:23-32`), re-running
  every context-less validation as well. With FF `ci_config_skip_unneeded_composed_validation` (passed as Root metadata,
  `config.rb:66-70`; `gitlab_com_derisk`, default **off**) the `:composed` pass is skipped for classes having no
  `on: :composed` validation (`validator.rb:22-32`) — output-equivalent by design.
* `:composed` runs **even when the node was invalid at `:new`** (only children creation is skipped). This produces spurious
  errors, e.g. a bridge with an unknown key also gets "should contain either a trigger or a needs:pipeline" because
  `trigger_defined?` is nil when children were never created (verified: `jobs:b config contains unknown keys: foo` +
  `jobs:b config should contain either a trigger or a needs:pipeline`).
* `errors` (`validatable.rb:34-36`) = `validator.messages + descendants.flat_map(&:errors)` — pre-order, own first, then
  children in entry insertion order. **Not de-duplicated** anywhere (`Config#errors` = `@root.errors`, `config.rb:88-90`;
  `YamlProcessor` passes them through, `yaml_processor.rb:28-29`).
* `valid?` = `errors.none?` (`node.rb:56-58`), recursive.
* **A node invalid at `:new` never creates its children**, so child errors stay hidden until the parent is fixed.
  The most visible case: *one* unclassifiable job makes the whole `jobs` node invalid at `:new`, so **no job is composed
  and no other job error is reported** (verified: `{a: {stage: x}, b: {script: x, foo: 1}}` → only
  `jobs a config should implement the script:, run:, or trigger: keyword`).
* **Duplicated errors through inheritance** (verified): an invalid `default: {image: 123}` with two jobs yields the three
  `default:image …` messages **three times** (once under `default`, once per inheriting job). An invalid top-level
  `image: 123` appears once under root, once under default (which inherited it), and once per job. Same for warnings
  (verified with `default: {retry: {when: stuck_or_timeout_failure}}`: 3 identical warnings for 2 jobs).
* Consumers: `YamlProcessor#execute` returns all errors (`yaml_processor.rb:28-29`); pipeline creation shows only
  `result.errors.first` (`lib/gitlab/ci/pipeline/chain/config/process.rb:28`) and turns any unexpected exception into
  `"Undefined error (<correlation id>)"` (`process.rb:33-39`).

### 1.8 Error message formatting (`Validator#messages`, `validator.rb:10-16`)

```
errors.full_messages.map { |e| "#{location} #{e}".downcase.gsub(/jobs ([a-z\s]+) config should implement/) {
  "jobs #{$1.tr(' ', '_')} config should implement" } }
```
* `full_messages` (ActiveModel): attribute `:base` → message only; otherwise `"<Human attribute> <message>"` where the
  human attribute name is `attr.to_s.humanize` (ActiveSupport 8.0.5.2, `inflector/methods.rb:135-157`: `_`→space, then `lstrip` (so leading underscores and
  leading spaces are dropped), **drop trailing `_id`**, capitalize). The Validator class reports `name == 'Validator'` (`validator.rb:18-20`). (Uncertainty: an
  `activemodel.attributes.validator.*` i18n key would override `humanize`; none is known — the harness and specs agree with
  plain `humanize`.)
* The **entire string is lowercased** (Ruby Unicode `String#downcase`) — including the location (job names!), user
  values quoted in messages (`unknown value: Bogus` → `unknown value: bogus`, unknown key names, `json_schemer` texts,
  Ruby `RegexpError` texts).
* The `gsub` only rewrites spaces→`_` in a job name made solely of `[a-z\s]` (after downcasing): `"My Job"` →
  `jobs my_job config should implement…` but `"job-1 A"` → `jobs job-1 a config should implement…` (verified).
* Examples (verified): `jobs:rspec allow failure should be a hash or a boolean value`; `jobs:rspec job description is too
  long (maximum is 128 characters)`; `variables:a config expand should be a boolean value`;
  `jobs:rspec:secrets:s:aws_secrets_manager version should be a string` (attr `version_id` → "Version").
* **Messages that bypass the Validator** (custom `errors` methods on `UnknownStrategy` nodes) are **not lowercased**
  and some carry **no location**: e.g. `jobs:RSpec:only has to be either an array of conditions or a hash` (verified),
  `variable definition must be either a string or a hash` (no location, `variable.rb:97-101`),
  `config must specify either project or include` (`trigger.rb:92-96`, unreachable in practice).

### 1.9 Location strings (`Node#location`, `node.rb:92-97`)

`name = key.presence || self.class.name.demodulize.underscore.humanize.downcase`;
`location = (ancestors.map(&:key) + [name]).compact.join(':')`. Root has `key` nil (dropped). Consequences:
* Hash children: their key (Symbol/String/Integer `to_s`'d by `join`) → `jobs:rspec:cache:key`.
* **ComposableArray items get the class name as key, not an index**: `jobs:a:services:service`, `jobs:a:rules:rule`,
  `jobs:a:needs:need`, `jobs:a:cache:…`, `…:ports:port`, `include` items `include`. Two invalid rules both report
  `jobs:a:rules:rule …` — ambiguous.
* Nodes created without a key use their humanized class name: `Product::Variables` → `jobs:a:parallel:matrix:variables`
  (`matrix.rb:39-44`), `Caches` resets `@key = nil` (`caches.rb:25-29`) → `jobs:a:caches config no more than 4 caches can be
  created` (verified), a variable with a `null` key → `jobs:a:variables:simple variable key …` (verified). Standalone
  nodes: `Entry::Include::Rules.new(...)` in `external/rules.rb:15` → `rules:rule …`, prefixed by the caller with `include:`
  and only the **first** error is raised (`external/rules.rb:18`).
* Overrides: `Retry::SimpleRetry#location`/`FullRetry#location` = `'retry'`, `Retry::UnknownStrategy#location` =
  `'retry config'` (`retry.rb:29-31,84-86,111-113`) → retry errors carry **no job path** (verified: `retry config must be
  less than or equal to 2`, `retry when contains unknown values: bogus`).
* Inherited entries keep their original location (`default:image`, or `image` for a top-level global).
* `:` is also legal inside job names / keys → locations are not unambiguously parseable.

### 1.10 Warnings

`add_warning(msg)` stores `"#{location} #{msg}"` (`node.rb:68-70`, **not** lowercased); `warnings` = own + descendants
(`node.rb:64-66`), duplicated through inheritance like errors. Producers:
* `Processable#validate_against_warnings` (`processable.rb:114-124`): if workflow has no `rules` key, and the job's last
  rule is exactly `{when: X}` with `X != 'never'`: `"<loc> may allow multiple pipelines to run for a single action due to
  `rules:when` clause with no `workflow:rules` - read more: https://docs.gitlab.com/ee/ci/jobs/job_troubleshooting.html#warning-job-may-allow-multiple-pipelines-to-run-for-a-single-action"` (verified).
* `Reports#warn_on_deprecated_lsif` (`reports.rb:83-93`): `"<loc> uses `lsif`, which is deprecated in 19.7. Code
  Intelligence is planned for removal in 20.0. See #{help_page_url('user/project/code_intelligence.md')}"` — skipped
  if any ancestor key is `:code_intelligence_go`; **embeds an instance-specific URL**.
* `Retry::FullRetry#warn_on_deprecated_retry_when_values` (`retry.rb:94-103`): `"retry uses deprecated `when`
  value(s): <list>. These match the more specific failure reasons that replaced them; migrate to those reasons. See
  https://docs.gitlab.com/ci/yaml/#retrywhen"` for `when` values in `Enums::Ci::CommitStatus.failure_reason_aliases.keys`
  (`stuck_or_timeout_failure`, `job_execution_timeout`; `app/models/concerns/enums/ci/commit_status.rb`).
* `Node#log_and_warn_deprecated_entry` (`node.rb:135-151`) + `entry … deprecation:` exist but **no entry declares a
  deprecation** today (dead code).

The Entry stage does not cap warnings: the cap of 25 (`Gitlab::Ci::Warnings::MAX_LIMIT`, `lib/gitlab/ci/warnings.rb:4`) is applied by Lint (`lib/gitlab/ci/lint.rb:141,154,169`).

### 1.11 `opt()` metadata lookup

`opt(key)` = own `metadata[key]`, else `parent.opt(key)` (`node.rb:50-54`) — metadata is inherited down the tree.
Root metadata: `project`, `user`, `logger`, `ci_config_skip_unneeded_composed_validation` (`config.rb:66-70`).

| opt key | Set by | Read by | Notes |
|---|---|---|---|
| `composable_class` | `entry … metadata:` on id_tokens/inputs/secrets | `ComposableHash#composable_class` (`composable_hash.rb:43-45`), `ComposableArray#composable_class` | Subclasses override. |
| `allowed_value_data` | Root variables `%i[value description expand options]` (`root.rb:53`), job variables `%i[value expand]` (`processable.rb:70`) | `Variables#composable_metadata` (`variables.rb:44-46`) → `ComplexVariable` (`variable.rb:60-69`) | Not set for `rules:variables`, `workflow:rules:variables`, `services:variables` → hash form rejected there. |
| `allowed_when`, `allowed_keys` | Job rules (`processable.rb:60-66`), workflow rules (`workflow.rb:24-29`) | `Rules::Rule` (`rules/rule.rb:49-62`) | |
| `allowed_needs` | Job `%i[job cross_dependency]` (`job.rb:132-135`), Bridge `%i[job bridge]` (`bridge.rb:46-49`), Rule needs `%i[job]` (`rules/rule.rb:28-31`) | `Needs` composed validation (`needs.rb:24-27`) | |
| `allowed_strategies` | Bridge parallel `%i[matrix]` (`bridge.rb:51-54`) | `Product::Parallel` (`parallel.rb:26-31,49-54`) | nil = all allowed. |
| `max_size` | `SameProjectTrigger#include` 3 (`trigger.rb:77-80`); cache key files 10 / files_commits 2 (`key.rb:44-49`) | `BaseIncludes` (`concerns/base_includes.rb:26-31`), `Files#max_size` (`files.rb:25-29`) | |
| `disable_simple_exists_paths_limit` | include rules (`include/rules/rule.rb:22-24`) | `Exists::SimpleExists` (`rules/rule/exists.rb:20-27`) | |
| `with_image_ports` | **never set in production code** (only specs) | `Imageable` (`imageable.rb:24,53-55`), `Services` (`services.rb:15`) | ⇒ `ports:` on image/services is **always rejected**: `config contains disallowed keys: ports` (verified). |
| `project` | Root | `Processable#skip_branch_pipelines_for_mrs?` (`processable.rb:161-163`) | server state |
| `name` | `ComposableHash` merges `name:` into each child's metadata (`composable_hash.rb:30`) | `Processable#name` (`processable.rb:126-128`) | own metadata only |
| `ci_config_skip_unneeded_composed_validation` | Root | `Validatable#compose!` | FF |
| `logger` | Root | `Root#logger` (instrumentation only) | |

### 1.12 Simplifiable

`Simplifiable.new(config, **metadata, &blk)` (`simplifiable.rb:11-23`) requires an `UnknownStrategy` constant
(`ArgumentError 'UndefinedStrategy not available!'`), picks the **first** strategy whose `if:` lambda is truthy, builds
`klass || const_get(name, false)` (or `UnknownStrategy`) with the same metadata and Factory block, and delegates
everything to it (`subject`). EE adds strategies via `prepended` blocks → appended **after** CE strategies
(`ee/lib/ee/gitlab/ci/config/entry/need.rb:11-22`).
Simplifiable entries: `Variable`, `Inherit::Default`, `Inherit::Variables`, `Key`, `Policy`, `Retry`, `Trigger` (+ nested
`Trigger::ComplexTrigger`), `Product::Parallel`, `Need`, `Rules::Rule::Changes`, `Rules::Rule::Exists`, EE
`Vault::Secret`, `AwsSecretsManager::Secret`. (`Cache::UnknownStrategy`, `cache.rb:66-67`, is dead code: `Cache` is not
Simplifiable.)

### 1.13 Inheritable (generic)

`Inheritable#compose!` = `super` then `inherit!(deps)` (`inheritable.rb:12-16`). `inherit!` returns if `deps` nil; for each
declared node with `inherit: true` calls `overwrite_entry(deps, key, self[key])` and, if the returned entry is
`specified?`, **replaces** `entries[key]` with it (`inheritable.rb:22-32`). `self[key]` is `@entries[key] || Undefined`
(`node.rb:28-30`). Two implementations: `Default#overwrite_entry` (top-level globals → `default:`) and
`Processable#overwrite_entry` (`default:` → job). Details in §5.

### 1.14 Custom validators (`lib/gitlab/config/entry/validators.rb`)

Messages are the raw ActiveModel message; the final string is `"<location> <humanized attribute> <message>"` lowercased (§1.8).

| Validator (`validates … name:`) | Lines | Accepts / rule | Message(s) |
|---|---|---|---|
| `allowed_keys: {in:}` | 7-17 | `value.try(:keys)` minus allowed (compared as strings; non-hash → no keys → passes) | `contains unknown keys: k1, k2` (config order) |
| `disallowed_keys: {in:, message:, ignore_nil:}` | 19-31 | keys ∩ list (after `compact` if ignore_nil) | `<message or "contains disallowed keys">: k1, k2` |
| `required_keys: {in:}` | 33-42 | | `missing required keys: k1, k2` |
| `only_one_of_keys: {in:}` | 44-53 | exactly one present | `must use exactly one of these keys: a, b` |
| `mutually_exclusive_keys: {in:}` | 55-63 | >1 present | `these keys cannot be used together: a, b` |
| `allowed_values: {in:}` | 65-69 | `in.include?(value.to_s)` | `unknown value: <value>` |
| `allowed_array_values: {in:}` | 71-81 | only for Arrays | `contains unknown values: v1, v2` |
| `array_of_strings: {with:, message:}` | 83-99 | Array of String/Symbol; optional regex on each | `should be an array of strings`; `<message or "contains elements that do not match the format">` |
| `array_of_hashes` | 101-111 | | `should be an array of hashes` |
| `nested_array_of_hashes_or_arrays: {max_level:}` | 113-129 | hashes nested in arrays up to max_level | `should be an array containing hashes and arrays of hashes` |
| `array_or_string` | 131-137 | | `should be an array or a string` |
| `boolean` | 139-147 | `true`/`false` | `should be a boolean value` |
| `duration: {limit:, parser:, variable:}` | 149-204 | String parsed by `parser.validate_duration` or `ChronicDuration.parse` (nil/exception = invalid); limit: `value.from_now < limit.from_now`; `variable:` skips values containing `$VAR`/`${VAR}`/`%VAR%` | `should be a duration`; `should not exceed the limit` (note: a non-string or unparsable value gets **both** messages when `limit:` is set — verified) |
| `ParsedDurationValidator` | 206-262 | used instead of the above when FF `ci_config_duration_validator_parse_once` (`gitlab_com_derisk`, default off); same messages, limit parsed once | same |
| `hash_or_string` / `hash_or_integer` / `hash_or_boolean` | 264-284 | | `should be a hash or a string` / `should be a hash or an integer` / `should be a hash or a boolean value` |
| `string` | 286-294 | String or Symbol | `should be a string or symbol` |
| `key` | 296-316 | String/Symbol; `CGI.unescape(v)` must not contain `/` and must not be `.`/`..` | `should be a string or symbol`; `cannot contain the "/" character`; `cannot be "." or ".."` |
| `array_of_integers_or_integer` | 318-334 | | `should be an array of integers or an integer` |
| `regexp` | 336-351 | `/re/flags` syntax (`^/(?<regexp>.*)/(?<flags>[ismU]*)$`, Ruby line anchors) and compiles as **RE2** (`gems/gitlab-utils/lib/gitlab/untrusted_regexp/ruby_syntax.rb:9-44`) | `must be a regular expression with re2 syntax` |
| `array_of_strings_or_regexps` | 353-374 | each a String; if it looks like `/…/` it must be valid RE2 | `should be an array of strings or regular expressions using re2 syntax` |
| `array_of_strings_or_string` | 376-388 | | `should be an array of strings or a string` |
| `string_or_nested_array_of_strings: {max_level:}` | 390-401 | | `should be a string or a nested array of strings up to N levels deep` |
| `nested_array_of_strings: {max_level:}` | 403-413 | | `should be an array of strings or a nested array of strings up to N levels deep` |
| `type: Class` / `type: {with:, message:}` | 415-426 | `is_a?` | `should be a/an <class name downcased>` (`should be a hash`, `should be an array`, `should be a string`, `should be an integer`, `should be a symbol`) |
| `variables: {array_values:, allow_hash_values:}` | 428-463 | Hash; keys & values alphanumeric; with `array_values` values may be arrays (1 level) and (if allowed) hashes; nil values rejected | `should be a hash of key value pairs` / `should be a hash of key value pairs, value can be an array` |
| `alphanumeric` | 465-473 | String/Symbol/Integer | `must be an alphanumeric string` |
| `scalar` | 475-484 | String/Symbol/Integer/Float/true/false | `must be a scalar` |
| `expression` | 486-492 | String and `Gitlab::Ci::Pipeline::Expression::Statement.new(v).valid?` | `Invalid expression syntax` (→ lowercased `invalid expression syntax`) |
| `port_name_present_and_unique` | 494-509 | >1 ports ⇒ each hash with `name`, names unique (case-insensitive) | `when there is more than one port, a unique name should be added`; `each port name must be different` |
| `port_unique` | 511-540 | port numbers unique | `each port number can only be referenced once` |
| `job_port_unique` | 542-560 | (no usage found in CI entries) | same |
| `services_with_ports_alias_unique` | 562-581 | only if `opt(:with_image_ports)` (never) | `alias must be unique in services with ports` (added on `:config`) |
| `include_cache` | 583-628 | include `cache:` only with `remote:`; `true` or duration ≥ 60 s (`Gitlab::Ci::Build::DurationParser`) | `cache can only be specified for remote includes`; `cache must be a boolean or a duration string`; `cache contains an invalid duration`; `cache duration must be at least 1 minute` (all on `:config` → `config cache …`) |

ActiveModel built-ins used (Rails 8.0 `en` defaults, confirmed by specs/harness): presence `can't be blank` (note: `{}`,
`[]`, `""`, whitespace-only strings and `false` are *blank*), absence `must be blank`, inclusion `is not included in the
list`, format `is invalid`, length `is too long (maximum is %{count} characters)` / `is too short (minimum is %{count}
characters)` (the word "characters" is used even for arrays unless `too_long:` is overridden), numericality `is not a
number` / `must be an integer` / `must be greater than or equal to %{count}` / `must be less than or equal to %{count}`.
Validators with `allow_nil: true` skip nil; `allow_blank: true` skip blank values.

Within one node, error order = declaration order of `validates`/`validate` calls (Configurable's `type: Hash` first, then
included concerns' blocks, then the class's own block, then EE `prepended` blocks); within one `validates` line, the
option order. Several nodes declare `type: Hash` *again* on top of Configurable's → **duplicate messages** (verified for
`hooks`, `workflow`, `artifacts`: e.g. `jobs:a:hooks config should be a hash` ×2; applies also to `cache` items,
`reports`, `kubernetes`).

(Correction/precision on duplicates: for `reports` and `environment:kubernetes` the parent already type-checks the value
(`artifacts.rb:45`, `environment.rb:50`), so the child is never created and the duplicate cannot surface; for `cache` it
surfaces for array items: `cache: ['x']` → `jobs:a:cache config should be a hash` ×2 (verified).)

---

## 2. Root, reserved keys, job classification, unknown keys

### 2.1 Root (`lib/gitlab/ci/config/entry/root.rb`)

* `ALLOWED_KEYS = %i[default include before_script image services after_script variables stages cache workflow]`
  (`root.rb:14-15`) and `validates :config, allowed_keys: ALLOWED_KEYS` (`root.rb:17-19`) — but see 2.2: unknown keys
  never reach this validator.
* Declared entries (`root.rb:27-66`): `default` (Default, default `{}`), `include` (Includes, reserved), `before_script`
  (Commands, reserved), `image` (Image, reserved), `services` (Services, reserved), `after_script` (Commands, reserved),
  `variables` (Variables, reserved, metadata `allowed_value_data: %i[value description expand options]`), `stages`
  (Stages, reserved), `cache` (Caches, reserved), `workflow` (Workflow, default `{}`).
* `Root#initialize` runs `filter_jobs!` **before** the `:new` validation (`root.rb:90-94`, block executed in
  `node.rb:21`).
* `before_script_value image_value services_value after_script_value cache_value` are delegated to `default_entry`
  (`root.rb:70-74`).
* Root `include` is vestigial for `.gitlab-ci.yml`: `External::Processor#perform` deletes the `include` key before
  `Entry::Root` is built (`lib/gitlab/ci/config/external/processor.rb:30,60-62`). The `Include`/`Includes` entries are
  really used for `trigger:include` (`trigger.rb:77-80`) and the spec header (`lib/gitlab/ci/config/header/include*.rb`,
  sharing `Concerns::BaseInclude(s)`); `include:rules` are validated standalone by `External::Rules`
  (`lib/gitlab/ci/config/external/rules.rb:15-18`).

### 2.2 Which top-level keys are jobs (`Root#filter_jobs!`, `root.rb:119-129`)

```
jobs_config = config.except(*reserved_nodes_names)        # include before_script image services after_script variables stages cache
                    .select { |name, cfg| Jobs.find_type(name, cfg).present? || !ALLOWED_KEYS.include?(name) }
config      = config.except(*jobs_config.keys)
```
* **Reserved** (`reserved: true`, `root.rb:31-62`, memoized `root.rb:81-87`): `include before_script image services
  after_script variables stages cache` — never jobs, whatever their content (e.g. `image: {script: x}` → `image config
  contains unknown keys: script`).
* **Non-reserved globals** `default`, `workflow`: become **jobs if their value matches a job type** (verified:
  `default: {script: x}` produces a job named `default`, and the real `default:` section is then absent; `workflow:
  {script: x}` likewise; `default: {needs: [...]}` would become a *bridge*).
* **Every other key** (unknown keywords, typos, real jobs, hidden templates) goes to `jobs`. Hence a misspelled global
  keyword is reported by `Jobs` as `jobs <name> config should implement the script:, run:, or trigger: keyword`
  (verified with `foo: bar`), never by root's `allowed_keys`.

### 2.3 `Jobs` (`lib/gitlab/ci/config/entry/jobs.rb`)

`Jobs < ComposableHash`; `composable_class(name, cfg) = find_type(name, cfg)`; `TYPES = [Hidden, Job, Bridge]`, first
`matching?` wins (`jobs.rb:39-55`).

| Type | `matching?(name, config)` | `visible?` |
|---|---|---|
| `Hidden` | `name.to_s.start_with?('.')` (any value) (`hidden.rb:17-19`) | false |
| `Job` | not hidden, `config.is_a?(Hash)` and has key `:script` **or** `:run` (presence of key; value may be nil) (`job.rb:176-178`) | true |
| `Bridge` | not hidden, Hash, has key `:trigger` **or** `:needs` (`bridge.rb:58-62`) | true |
| (none) | anything else (non-Hash, Hash without script/run/trigger/needs) | — |

Validations (`jobs.rb:15-37`), on `:new` (and again `:composed`):
* `validates :config, type: Hash` → `jobs config should be a hash`.
* For every unmatched entry: `errors.add(:base, "#{name} config should implement the script:, run:, or trigger: keyword")`
  → `jobs <name lowercased, spaces→_ if [a-z\s]+> config should implement the script:, run:, or trigger: keyword`.
* `errors.add(:config, 'should contain at least one visible job')` unless some entry is Job/Bridge → `jobs config should
  contain at least one visible job` (constant `NO_VISIBLE_JOBS_MESSAGE`, `jobs.rb:13`; `Result#only_no_visible_jobs_error?`
  keys off the suffix, `yaml_processor/result.rb:33-36`).
* Any of these makes `jobs` invalid ⇒ **no job is composed** (§1.7).

Classification consequences: a job with `script:` *and* `trigger:` is a `Job` (→ `config these keys cannot be used
together: script, trigger` + `config contains unknown keys: trigger`, verified); a job with only `needs:` is a `Bridge`
(→ `config should contain either a trigger or a needs:pipeline`, verified). `null` job values are turned into `{}`
(`composable_hash.rb:28`). Job names are normally Symbols (YAML loader `deep_symbolize_keys`,
`lib/gitlab/config/loader/yaml.rb:60-61`); integer/boolean YAML keys stay non-Symbols and fail
`validates :name, type: Symbol` → `jobs:1 name should be a symbol` (verified).

### 2.4 `Hidden` (`hidden.rb`)

Only `validates :config, presence: true` (`hidden.rb:13-15`) — so `.tpl: {}`, `.tpl: null`, `.tpl: false` are **errors**
(`jobs:.tpl config can't be blank`, verified) while `.tpl: "anything"` is fine. Not composed further, `relevant?` false
(`hidden.rb:25-27`) → excluded from `jobs_value`.

### 2.5 Unknown keys inside entries

Reported by the `allowed_keys` validator of the enclosing node as `<location> config contains unknown keys: k1, k2`
(order = config order, lowercased). Because the node is then invalid at `:new`, none of its children are validated.
Job allowed keys = `Job.allowed_keys + PROCESSABLE_ALLOWED_KEYS` (`job.rb:22`); EE overrides `Job.allowed_keys` to add
`dast_configuration identity secrets` (`ee/lib/ee/gitlab/ci/config/entry/job.rb:12,34-37`) — in CE those are unknown keys
(verified).

---

## 3. Structural entries in depth

### 3.1 `Default` (`lib/gitlab/ci/config/entry/default.rb`)

* `ALLOWED_KEYS = %i[before_script after_script hooks cache image services interruptible timeout retry tags artifacts
  id_tokens]` (`default.rb:16-17`) — exactly the set of job keys declared `inherit: true`. `variables`, `stage`, `rules`,
  `script`, etc. are rejected: `default config contains unknown keys: …`.
* Entries (`default.rb:23-71`): `before_script`/`after_script` Commands, `hooks` Hooks, `cache` Caches, `image` Image,
  `services` Services, `interruptible` Boolean, `timeout` Timeout, `retry` Retry, `tags` Tags, `artifacts` Artifacts,
  `id_tokens` ComposableHash(IdToken). The `inherit:` flag here means "copy from the **top-level** global":
  `true` for `before_script after_script cache image services`, `false` for the rest.
* `overwrite_entry` (`default.rb:75-83`): if both top-level and `default:` specify the key → `raise InheritError,
  "#{key} is defined in top-level and `default:` entry"` (`InheritError < Gitlab::Config::Loader::FormatError`,
  `inheritable.rb:10`) — rescued in `Config#initialize` and re-raised as `ConfigError` (`config.rb:22-27,79-80`), so the
  pipeline gets **exactly one error** `"image is defined in top-level and `default:` entry"` (verified raise). Otherwise
  the top-level entry object is moved into `default`.
* Value: `Node#value` (specified children only). Not used directly; jobs inherit child *entries*.

### 3.2 `Workflow` (`workflow.rb`)

`ALLOWED_KEYS = %i[rules name auto_cancel]`; `validates :config, type: Hash` (duplicate of Configurable's) +
`allowed_keys` + `validates :name, allow_nil: true, type: String, length: { minimum: 0, maximum: 255 }`
(`workflow.rb:12-20`). Entries: `rules` (Rules, metadata `allowed_when: %w[always never]`, `allowed_keys: %i[if changes
exists when start_in allow_failure variables needs auto_cancel]` — the comment at `workflow.rb:22-23` admits `start_in`,
`allow_failure`, `needs` are accepted but meaningless), `auto_cancel` (AutoCancel). `has_rules?` = config has key
`:rules` (`workflow.rb:34-36`) — any job then loses its `only/except` defaults and the "multiple pipelines" warning is
suppressed. Consumers: `Config#workflow_rules` (`rules_value`), `#workflow_name` (raw `name` attribute; `Result`
`.strip`s it, `yaml_processor/result.rb:146`), `#workflow_auto_cancel` (`config.rb:137-153`).

### 3.3 `Processable` (shared by Job and Bridge, `processable.rb`)

* `PROCESSABLE_ALLOWED_KEYS = %i[extends stage only except rules variables inherit allow_failure when needs resource_group
  environment interruptible description]`, `MAX_NESTING_LEVEL = 10`, `MAX_DESCRIPTION_LENGTH = 128` (`processable.rb:17-21`).
* Validations (`processable.rb:24-45`): `config` presence; `name` presence, `type: Symbol`, `length ≤ 255`;
  `mutually_exclusive_keys %i[script trigger]` and `%i[run trigger]`; `disallowed_keys only except start_in` with message
  `'key may not be used with `rules`'` when `rules` is non-nil (`→ jobs:b config key may not be used with `rules`: only`,
  verified); allow-nil: `extends` array_of_strings_or_string, `rules` nested_array_of_hashes_or_arrays(max 10),
  `resource_group` String, `job_description` (the `description:` key, attribute prefixed to avoid `Node#description`)
  String ≤ 128.
* Entries: `stage` (Stage, default `'test'`), `only` (Policy, default `DEFAULT_ONLY`), `except` (Policy), `rules` (Rules +
  metadata), `variables` (Variables, `allowed_value_data: %i[value expand]`), `inherit` (Inherit, default `{}`),
  `environment` (Environment), `interruptible` (Boolean, **inherit: true**) (`processable.rb:47-84`).
* `value` (`processable.rb:137-151`), then `.compact`:
  `{ name:, stage: stage_value, extends: <raw>, rules: rules_value, job_variables: variables_entry.value_with_data,
  root_variables_inheritance: inherit.variables value (true/false/[names]), only: only_value, except: except_value,
  environment: environment_value (if defined), environment_name: environment_value[:name], resource_group: <raw>,
  description: <raw>.presence, interruptible: (if defined) }`.

### 3.4 `Job` (`job.rb`)

* `ALLOWED_WHEN = %w[on_success on_failure always manual delayed]` (no `never`!), `ALLOWED_KEYS = %i[tags script image
  services start_in artifacts cache dependencies before_script after_script hooks coverage retry parallel timeout inputs
  release id_tokens publish pages manual_confirmation run]` (`job.rb:13-17`).
* Validations (`job.rb:21-86`), verbatim messages after formatting:
  * `allowed_keys` → `config contains unknown keys: …`
  * `mutually_exclusive_keys` `script/run`, `before_script/run`, `after_script/run` → `config these keys cannot be used
    together: run, before_script` (order follows the config's key order)
  * `script` presence unless key `run` present → `script can't be blank` (also for `script: null`, `script: []`)
  * allow-nil: `when` String ∈ ALLOWED_WHEN (`when should be one of: on_success, on_failure, always, manual, delayed`);
    `dependencies` array_of_strings; `allow_failure` hash_or_boolean; `manual_confirmation` String; `run` JSON schema
    `app/validators/json_schemas/ci_job_definition_run_steps.json` (draft 2020-12, `detail_errors`, `hash_conversion`)
  * `start_in` duration limit `'1 week'` if `when: delayed` (`start in should be a duration` / `start in should not exceed
    the limit`); `start_in` absence if job has `rules` key or is not delayed (`start in must be blank`)
  * `publish` absence `"can only be used within a `pages` job"` unless `pages_job?`
  * `on: :composed`: if `dependencies` and `needs` are both present: if no `needs:job` but some cross-dependency →
    `needs corresponding to dependencies must be from the same pipeline`; else missing → `dependencies the a, b should be
    part of needs` (verified)
  * `on: :composed`: if `inputs` defined: >50 → `inputs has too many entries (maximum 50)`; else each
    `Ci::Inputs::Builder.new(spec).validate_input_params!({})` error, with `' input:'`→`':'`, added on `:inputs`
    (`lib/ci/inputs/builder.rb`; not verified).
* `pages_job?` (`job.rb:235-239`): `config[:pages].present?` **or** (`name == :pages` and `config[:pages] != false`).
* `value` (`job.rb:188-218`) = Processable value merged with: `before_script script image services cache tags`
  (`*_value`), `when` (raw), `start_in` (raw), `dependencies` (raw), `coverage` (if defined), `retry` (if defined),
  `parallel` (if key present), `timeout: parsed_timeout` (Integer seconds, see §5.3), `artifacts:
  artifacts_with_pages_publish_path`, `release`, `after_script`, `hooks`, `ignore: ignored?`, `allow_failure_criteria`
  (allow_failure hash value), `needs` (if defined), `scheduling_type: needs_defined? ? :dag : :stage` (so `needs: []` ⇒
  `:dag`, `needs: {}`, verified), `id_tokens`, `publish` (raw), `pages` (raw), `manual_confirmation` (raw), `run` (raw),
  `inputs` (`inputs_value`), then `.compact` (empty arrays like `after_script: []` are kept, verified). EE adds
  `dast_configuration identity secrets` (`ee/…/entry/job.rb:40-47`).
* `ignored?` (`job.rb:231-233,258-266`): `allow_failure` defined ⇒ the boolean (a Hash counts as `false`); otherwise
  `when == 'manual'`. (Verified: manual → `ignore: true`; manual + `allow_failure: false` → false.)
* `artifacts_with_pages_publish_path` (`job.rb:241-250`): for pages jobs, ensures
  `pages_publish_path = config.dig(:pages, :publish) || config[:publish] || 'public'` is in `artifacts:paths` (verified: a
  job named `pages` without artifacts gets `artifacts: {paths: ["public"]}`).

### 3.5 `Bridge` (`bridge.rb`)

* `ALLOWED_WHEN = %w[on_success on_failure always manual]`, `ALLOWED_KEYS = %i[trigger parallel]` + PROCESSABLE
  (`bridge.rb:14-18`). So bridges cannot use script/image/tags/artifacts/…; `allow_failure` must be boolean
  (`allow failure should be a boolean value`), `when` message `should be one of: on_success, on_failure, always, manual`.
* `on: :composed`: `config should contain either a trigger or a needs:pipeline` unless `trigger` defined or a
  `needs:pipeline` (bridge need) exists; `config should contain at most one bridge need` (`bridge.rb:28-39`).
* Entries: `trigger` (Trigger), `needs` (Needs, `allowed_needs: %i[job bridge]`), `parallel` (Parallel, matrix only →
  `parallel config cannot use "parallel: <number>".`, verified) (`bridge.rb:42-54`). Only `interruptible` is inherited
  from `default:`.
* `value` (`bridge.rb:68-77`): Processable value + `trigger`, `needs`, `ignore` (`allow_failure.nil? ? manual? :
  allow_failure`), `when`, `scheduling_type` (`:dag` iff needs defined and no bridge need), `parallel`.
* `needs: {pipeline: x}` (EE `BridgeHash`) is the "subscribe to upstream pipeline" form; in CE it is `need has an
  unsupported type` (verified).

### 3.6 `Inherit` (`inherit.rb`, `inherit/default.rb`, `inherit/variables.rb`)

* `Inherit` is Configurable; `ALLOWED_KEYS = %i[default variables]`; entries `default` (default `true`) and `variables`
  (default `true`).
* `Inherit::Default` (Simplifiable): `BooleanStrategy` (`inherit?(_) = value`), `ArrayStrategy` (type Array,
  array_of_strings, `allowed_array_values: Default::ALLOWED_KEYS.map(&:to_s)` → `config contains unknown values: …`;
  `inherit?(k) = value.include?(k.to_s)`), `UnknownStrategy` (`errors = ["#{location} should be a bool or array of
  strings"]`, `inherit? false`).
* `Inherit::Variables`: `BooleanStrategy`, `ArrayStrategy` (array_of_strings; any names), `UnknownStrategy` (same message).
* Semantics in §5.

### 3.7 `Stages` / `Stage`

* `Stages`: `nested_array_of_strings: {max_level: 10}` (→ `stages config should be an array of strings or a nested array
  of strings up to 10 levels deep`); `value = @config.flatten` (`stages.rb:15-25`). Default `.pre build test deploy .post`.
  When `stages:` is given, `Config::Stages#inject_edge_stages!` already wrapped the *top-level array* with `.pre`/`.post`
  (removing top-level duplicates only; nested `.pre` survives and is flattened later) (`lib/gitlab/ci/config/stages.rb:11-29`).
  No uniqueness check (duplicates allowed; `Result#stages_attributes` does `stages.uniq`, `result.rb:42-49`).
* `Stage`: `type: String` (`job:stage config should be a string`), default `'test'`. Existence of the stage is checked
  later in `YamlProcessor#validate_job_stage!` (`yaml_processor.rb:87-93`).

### 3.8 `Variables` / `Variable` — see §6.

### 3.9 `Includes` / `Include` (as entries)

* `Includes < ComposableArray` + `BaseIncludes`: `array_or_string` (`config should be an array or a string`); if
  `opt(:max_size)` and Array longer → `config is too long (maximum is N)` (`concerns/base_includes.rb:20-33`). Items are
  `Include` (`includes.rb:13-15`).
* `Include` (Configurable + `BaseInclude`, `skip_config_hash_validation? → true`): `hash_or_string`; `ALLOWED_KEYS =
  %i[local file remote project ref integrity cache template artifact inputs job rules component]`
  (`include.rb:16-17`, `concerns/base_include.rb:20`); `config must specify the file where to fetch the config from`
  (project without file); `config integrity can only be specified for remote includes`; `config integrity hash must start
  with 'sha256-'`; `config integrity hash must be base64 encoded`; `cache` via `include_cache` (§1.14); `config must
  specify the job where to fetch the artifact from` (artifact without job); `rules` array_of_hashes (`include.rb:19-33`,
  `concerns/base_include.rb:28-56`). Entry `rules` (Include::Rules). Value = raw (leaf unless rules composed → Node#value
  of specified children… in practice consumers read raw config).
* `Include::Rules` (ComposableArray of `Include::Rules::Rule`): presence + type Array. `Rule`: `ALLOWED_KEYS = %i[if exists
  when changes]`, `ALLOWED_WHEN = %w[never always]`, `if` expression, `when` allowed_values, entries `changes`
  (`Rules::Rule::Changes`) and `exists` (`Rules::Rule::Exists`, metadata `disable_simple_exists_paths_limit: true`)
  (`include/rules/rule.rb:13-35`); `value = config.merge(changes:, exists:)`.

### 3.10 `Hooks` (`hooks.rb`)

Configurable; `validates :config, type: Hash, allowed_keys: %i[pre_get_sources_script]`; entry `pre_get_sources_script`
(Commands). Value via `Node#value` → `{pre_get_sources_script: [..flattened..]}`. Job `hooks` is inherited from `default`
as a whole (comment `hooks.rb:11-12`: no per-hook merge) — verified.

---

## 4. Keyword catalogue

Conventions: **Msg** column gives the message *after* formatting, minus the leading `<location> ` (all lowercase).
"Inh" = inheritable from `default:` (job-level `inherit: true`). "Simpl" = Simplifiable (shape-dispatched).
"raw" value = the config value unchanged. EE = only with EE code loaded (marked "(EE)" on the key; everything else is
CE). Feature flags are named inline where they change a rule (`timeout`, `cache:key:files`, `reports:codequality`,
`parallel:matrix` aliases); full list in §8. Paths relative to
`lib/gitlab/ci/config/entry/` unless prefixed.

### 4.1 Job-level keywords (`Job` = `job.rb` + `processable.rb`; Bridge in 4.2)

| Key | Entry / storage | Accepted shapes | Validations → Msg | Default | Inh | Simpl | `value` contribution |
|---|---|---|---|---|---|---|---|
| `script` | `Commands` (`commands.rb`) | String or array nested ≤10 levels of strings | `config should be a string or a nested array of strings up to 10 levels deep`; job-level: `script can't be blank` unless `run` key present (`job.rb:26`) | – | no | no | `Array(cfg).flatten` (`commands.rb:19-21`) |
| `before_script`, `after_script` | `Commands` | same | same; `config these keys cannot be used together: …run…` | – | **yes** | no | flattened array; `[]` kept |
| `run` | raw attr (`job.rb:37-42`) | JSON (array of steps) per `app/validators/json_schemas/ci_job_definition_run_steps.json` | json_schemer messages on `run` (not verified); mutually exclusive with script/before_script/after_script (`job.rb:23-25`) and trigger (`processable.rb:31`) | – | no | – | raw `run`; also `execution_config.run_steps` in `Result` (`result.rb:254-258`) |
| `stage` | `Stage` | String | `config should be a string` | `'test'` | no | no | String |
| `only` / `except` | `Policy` (`policy.rb`) | Array of strings/`/re2/` → RefsPolicy; Hash → ComplexPolicy | see 4.6 | `only`: `{refs: [branches, tags]}`; removed when `rules` key, workflow `rules` key, or project `skip_branch_pipelines_for_mrs` | no | yes | `default.to_h.deep_merge(subject.value)` (`policy.rb:65-67`): `only: {variables: [..]}` → `{refs: [branches,tags], variables: [..]}` (verified) |
| `rules` | `Rules` (`rules.rb`) | Array (items may be nested arrays ≤10, flattened) of Hash | job-level `rules should be an array containing hashes and arrays of hashes`; 4.7 | – | no | – | flattened list of rule hashes |
| `variables` | `Variables` | Hash | §6 | `{}` | no (root vars handled by `inherit:variables`) | – | `job_variables: value_with_data` |
| `inherit` | `Inherit` | Hash `{default:, variables:}` | §3.6 | `{}` (→ both `true`) | no | – | `root_variables_inheritance` |
| `environment` | `Environment` | String or Hash | 4.9 | – | no | – | `environment` + `environment_name` |
| `interruptible` | `Boolean` | true/false | `config should be a boolean value` | – | **yes** | no | Boolean if defined |
| `extends` | raw (`processable.rb:40`) | String or array of strings (already resolved by `Extendable`) | `extends should be an array of strings or a string` | – | no | – | raw |
| `resource_group` | raw | String | `resource group should be a string` | – | no | – | raw (+ `resource_group_key` in `Result`) |
| `description` | raw (`job_description`) | String ≤128 | `job description should be a string`, `job description is too long (maximum is 128 characters)` | – | no | – | `.presence` |
| `when` | raw | Job: `on_success on_failure always manual delayed` | `when should be one of: on_success, on_failure, always, manual, delayed` (also `when should be a string`) | – (Result uses `'on_success'`, `result.rb:160`) | no | – | raw |
| `allow_failure` | `AllowFailure` (`allow_failure.rb`) + job-level `hash_or_boolean` | Boolean or `{exit_codes: Integer|[Integer]}` | `allow failure should be a hash or a boolean value`; child: `config contains unknown keys: …`, `exit codes should be an array of integers or an integer` | – | no | no | `ignore:` (§3.4), `allow_failure_criteria: {exit_codes: [..]}` (Array.wrap) |
| `start_in` | raw | duration String, only with `when: delayed`, ≤ 1 week | `start in should be a duration`, `start in should not exceed the limit`, `start in must be blank` | – | no | – | raw |
| `dependencies` | raw | array of strings | `dependencies should be an array of strings`; composed: §3.4 | – | no | – | raw |
| `needs` | `Needs` | Array or Hash | 4.8 | – | no | – | `{job: [...], cross_dependency: [...]}`; `scheduling_type: :dag` |
| `image` | `Image` | String or Hash | 4.4 | – | **yes** | no | `{name:, entrypoint:, executor_opts:, ports:, pull_policy:}`.compact |
| `services` | `Services` | Array of String/Hash | 4.4 | – | **yes** | no | array of service hashes |
| `cache` | `Caches` | Hash or Array of Hash (≤ `ci_max_caches_per_job`) | 4.3 | – | **yes** | no | array of cache hashes (always an Array) |
| `artifacts` | `Artifacts` | Hash | 4.5 | – | **yes** | no | raw hash (+ reports value), pages path injected |
| `tags` | `Tags` (`tags.rb`) | array of strings | `config should be an array of strings`; `config must be less than the limit of 50 tags` when the **parsed** tag count (`Gitlab::Ci::Tags::Parser`: joins with `, `, splits on commas, honours quotes, strips, drops blanks, uniq) is **≥ 50** (`tags.rb:13-27`; verified 50 → error, 49 → ok) | – | **yes** | no | raw array (no strip/dedup; verified) |
| `timeout` | `Timeout` (`timeout.rb`) | duration String | `config should be a duration`, `config should not exceed the limit` (limit `ChronicDuration.output(Project::MAX_BUILD_TIMEOUT)` = `"1 mo 10 hrs 29 mins 6 secs"` = 2 629 746 s; Integer values are invalid) | – | **yes**, but value only with FF (§5.3) | no | `timeout: ChronicDuration.parse(...)` seconds |
| `retry` | `Retry` (`retry.rb`) | Integer 0..2 or Hash | 4.10 | – | **yes** | yes | `{max: n}` or `{max:, when: [..], exit_codes: [..]}` |
| `coverage` | `Coverage` (`coverage.rb`) | `/re2/flags` String | `config must be a regular expression with re2 syntax` | – | no | no | `cfg[1...-1]` — strips first and last char, so `"/abc/i"` → `"abc/"` (verified) |
| `parallel` | `Product::Parallel` | Integer 1..200 or `{matrix: [...]}` | 4.11 | – | no | yes | `{number: n}` or `{matrix: [{"VAR"=>[..]}]}` |
| `release` | `Release` | Hash | 4.12 | – | no | no | raw hash (+ assets value) |
| `hooks` | `Hooks` | `{pre_get_sources_script: Commands}` | `config should be a hash` (×2), `config contains unknown keys: …` | – | **yes** (whole hash) | no | `{pre_get_sources_script: [...]}` |
| `id_tokens` | `ComposableHash` of `IdToken` (`id_token.rb`) | Hash name → `{aud:, target_audience:}` | `config missing required keys: aud`, `config contains unknown keys: …`, `aud should be an array of strings or a string`, `target audience should be a string`, `target audience is too short (minimum is 1 character)` / `…too long (maximum is 255 characters)` | – | **yes** | no | `{TOKEN: {aud:, target_audience:}.compact}` (Symbol keys) |
| `publish` | `Publish` (type String) + job rule | String | `config should be a string`; `publish can only be used within a `pages` job` | (`'public'` unused) | no | no | raw |
| `pages` | `Pages` (`pages.rb`) | Boolean or Hash `{path_prefix, expire_in, publish}` | `config should be a hash or a boolean value`, `config contains unknown keys`, `path prefix should be a string`, `expire in should be a duration` (DurationParser; `never` ok; `$VAR` skipped), `publish should be a string` | – | no | no | raw |
| `inputs` | `ComposableHash` of `JobInput` (`job_input.rb`, `base_input.rb`) | Hash name → `{default (required), description, options, regex, type}` | `key must be an alphanumeric string`, `input description must be an alphanumeric string`, `input regex should be a string`, `input type unknown value: x` (types `array boolean number string`, `lib/ci/inputs/*_input.rb`), `input options should be an array`, `config cannot define more than 50 options`, `config options array cannot contain null values`, `must have a default value` (`:base`), job-level composed checks (§3.4) | – | no | no | `{name: cfg.merge(type: cfg[:type] || 'string')}` |
| `manual_confirmation` | raw | String | `manual confirmation should be a string` | – | no | – | raw |
| `dast_configuration` (EE) | `DastConfiguration` (`ee/lib/gitlab/ci/config/entry/dast_configuration.rb`) | Hash `{site_profile, scanner_profile}` | `config contains unknown keys`, `site profile should be a string`, `scanner profile should be a string` | – | no | no | raw |
| `identity` (EE) | `Identity` (`ee/…/identity.rb`) | `"google_cloud"` | `config should be a string`, `config should be one of: google_cloud` | – | no | no | raw |
| `secrets` (EE) | `ComposableHash` of `Secret` | Hash name → provider config | 4.13 | – | no | – | `{NAME: {...}}` |

### 4.2 Bridge-only keywords

| Key | Entry | Shapes | Msg | Value |
|---|---|---|---|---|
| `trigger` | `Trigger` (Simplifiable, `trigger.rb`) | String → `SimpleTrigger` (`config can't be blank`) → `{project: s}`; Hash without `include` → `CrossProjectTrigger` (keys `project branch strategy forward inputs`; `project` String presence; `branch` String; `strategy` `should be depend or mirror`; `inputs` Hash) → `{project, branch, strategy, forward, inputs}.compact`; Hash with `include` → `SameProjectTrigger` (keys `strategy include forward`; `include` = `Includes` with `max_size` 3 → `trigger:include config is too long (maximum is 3)`) → `{include: raw, strategy, forward}.compact`; other → `has to be either a string or a hash` (not lowercased) | as left | as left |
| `trigger:forward` | `Trigger::Forward` | `{yaml_variables: bool, pipeline_variables: bool}` | `config contains unknown keys`, `yaml variables should be a boolean value`, `pipeline variables should be a boolean value` | raw |
| `needs` | `Needs` with `allowed_needs: %i[job bridge]` | | `needs config uses invalid types: cross_dependency` etc. | |
| `parallel` | `Product::Parallel` with `allowed_strategies: %i[matrix]` | | `parallel config cannot use "parallel: <number>".` | |
| `when` | raw | `on_success on_failure always manual` | `when should be one of: on_success, on_failure, always, manual` | raw |
| `allow_failure` | raw | Boolean only | `allow failure should be a boolean value` | `ignore:` |

### 4.3 Cache (`caches.rb`, `cache.rb`, `key.rb`, `files.rb`, `prefix.rb`, `paths.rb`)

| Node | Rules → Msg | Value |
|---|---|---|
| `Caches` (location `…:caches`, key reset to nil) | `config can only be a hash or an array`; Array longer than `Gitlab::CurrentSettings.ci_max_caches_per_job` (app setting, default **4**, `app/models/application_setting.rb` attribute `ci_max_caches_per_job: [:integer, { default: 4 }]`) → `config no more than 4 caches can be created` | `[cache values]` (Hash wrapped by `[@config].flatten`) |
| `Cache` (location `…:cache`) | `config should be a hash` (×2 for non-hash items); keys `key untracked paths when policy unprotect fallback_keys`; `policy` String, `allow_blank`, format `/pull-push|push|pull|\$\w{1,255}*/` (**unanchored** — any string containing `push`/`pull`/`$x` passes) → `policy should be a variable or one of: pull-push, push, pull`; `when` → `when should be one of: on_success, on_failure, always`; `fallback_keys` → `fallback keys has to many entries (maximum 5)` (sic) | `Node#value` of specified children, then `key: key_value` (default `'default'`), `unprotect: raw || false`, `policy: raw || 'pull-push'`, `when: raw || 'on_success'`, `fallback_keys: raw || []` (`cache.rb:53-64`) |
| `key` (`Key`, Simpl) | String/Symbol → `SimpleKey` (`key` validator: `config cannot contain the "/" character`, `config cannot be "." or ".."`, after URL-unescape); Hash → `ComplexKey` (keys `files files_commits prefix`; `config must use exactly one of these keys: files, files_commits`); else `should be a hash, a string or a symbol` | Simple: `to_s`; Complex: `{files:, files_commits:, prefix:}` (specified only) |
| `key:files` / `key:files_commits` (`Files`) | `config should be an array of strings`; `config requires at least 1 item`; `config has too many items (maximum is N)`, N = 2, or 10 / 2 when FF `increase_ci_cache_key_files_limit` (beta, default off) | leading `/`s stripped (`files.rb:31-39`) |
| `key:prefix` (`Prefix`) | `key` validator | raw |
| `paths` (`Paths`), `fallback_keys` (`ArrayOfStrings`) | `config should be an array of strings` | raw |
| `unprotect`, `untracked` (`Boolean`) | `config should be a boolean value` | raw |

### 4.4 Image / services (`imageable.rb`, `image.rb`, `service.rb`, `services.rb`, `ports.rb`, `port.rb`, `pull_policy.rb`)

| Node | Rules → Msg | Value |
|---|---|---|
| `Image` (Imageable) | `config should be a hash or a string`; keys `docker kubernetes name entrypoint ports pull_policy`; `config contains disallowed keys: ports` (always — `with_image_ports` never set); `name should be a string`, `name can't be blank` (also for `""`); `entrypoint should be an array of strings`; `executor_opts` (= `docker`/`kubernetes` sub-hash) JSON schema `lib/gitlab/ci/config/entry/schemas/imageable/executor_opts.json` (docker `{platform: str 1..64, user: str 1..255}`, kubernetes `{user: str|int, 1..255}`, no extra props; json_schemer messages on `executor opts`) | String → `{name:}`; Hash → `{name, entrypoint, executor_opts: {docker:, kubernetes:}.compact.presence, ports, pull_policy}.compact`; other → `{}` |
| `Services` | `config should be an array` | `items.map(&:value).compact` |
| `Service` | Image rules + keys `command alias variables`; `alias should be a string`; with ports: `alias can't be blank`; `command` = `Commands`; `variables` = `Variables` (no `allowed_value_data` → hash values rejected `config must be a string`) | String → `{name:}`; Hash → image value + `command` (flattened), `alias`, `variables` (string map) |
| `pull_policy` (`PullPolicy`) | `config should be an array of strings or a string`; Array: `config contains unknown values: x`, `config can't be blank` (`[]`); String: `config is not included in the list`. Allowed `always never if-not-present` | `Array(cfg).presence` |
| `ports` / `port` | (unreachable through `.gitlab-ci.yml` today) `Ports`: type Array, `when there is more than one port, a unique name should be added`, `each port name must be different`, `each port number can only be referenced once`; `Port`: `config should be a hash or an integer`, keys `number protocol name`, `number` Integer presence, `protocol should be http or https`, `name` String | Integer → `{number:}`; Hash → raw |

### 4.5 Artifacts & reports (`artifacts.rb`, `reports.rb`, `reports/coverage_report.rb`)

| Node | Rules → Msg | Value |
|---|---|---|
| `Artifacts` | `config should be a hash` (×2); keys `name untracked paths reports when expire_in expose_as exclude public access`; `paths can't be blank` if `expose_as`; `config these keys cannot be used together: access, public`; `name should be a string`; `public`/`untracked` `should be a boolean value`; `paths should be an array of strings`; with expose_as: `paths can't contain '*' when used with 'expose_as'` (`Ci::JobArtifact::EXPOSED_PATH_REGEX = /\A[^*]*\z/`), `expose as should be a string`, `expose as is too long (maximum is 100 characters)` (`MAX_EXPOSED_AS_LENGTH = 100`), `expose as can contain only letters, digits, '-', '_' and spaces` (`/\A\w[-\w ]*\z/`); `exclude should be an array of strings`; `reports should be a hash`; `when should be one of: on_success, on_failure, always`; `expire in should be a duration` (`Gitlab::Ci::Build::DurationParser`, accepts `never` case-insensitively); `access should be one of: none, developer, maintainer, all` | raw config with `reports` replaced by `reports_value`, `.compact` (mutates config) |
| `Reports` | `config should be a hash`; keys `junit codequality sast secret_detection dependency_scanning container_scanning dast performance browser_performance load_performance license_scanning metrics lsif dotenv terraform accessibility coverage_fuzzing api_fuzzing cluster_image_scanning requirements requirements_v2 coverage_report cyclonedx annotations repository_xray sarif`; each (except coverage_report) `<report> should be an array of strings or a string` (`codequality` like the others: the `ci_validate_codequality_report_type` flag does not exist at v19.7.0); lsif warning (§1.10) | `compact`, non-Hash values `Array()`-wrapped, Hash values kept |
| `coverage_report` | `config should be a hash`, keys `coverage_format path`, both required: `coverage format can't be blank`, `coverage format must be one of supported formats: cobertura, jacoco.`, `path can't be blank`, `path should be a string` | raw |

### 4.6 `only` / `except` (`Policy`)

| Strategy | Rules → Msg |
|---|---|
| `RefsPolicy` (Array) | `config should be an array of strings or regular expressions using re2 syntax` |
| `ComplexPolicy` (Hash) | `config can't be blank` (`{}`); keys `refs kubernetes variables changes`; `refs` as above; `kubernetes unknown value: x` (only `active`); `variables should be an array of strings`; each variable statement must parse → `variables invalid expression syntax` (once per bad statement); `changes should be an array of strings` |
| `UnknownStrategy` | `<loc> has to be either an array of conditions or a hash` (original case) |

### 4.7 `rules` (`rules.rb`, `rules/rule.rb`, `rules/rule/changes.rb`, `rules/rule/exists.rb`)

| Node | Rules → Msg | Value |
|---|---|---|
| `Rules` | `config can't be blank` (`[]`), `config should be an array` | flattened `[rule values]` |
| `Rule` | `config can't be blank`; `config should be a hash`; `config contains disallowed keys: start_in` unless `when: delayed`; if delayed: `start in can't be blank`, `start in should be a duration`, `start in should not exceed the limit` (1 week); `if invalid expression syntax`; `allow failure should be a boolean value`; `interruptible should be a boolean value`; `when unknown value: x` vs `opt(:allowed_when)`; `config contains unknown keys: x` vs `opt(:allowed_keys)` | `config.merge(changes:, exists:, variables:, needs:, auto_cancel:)` (values of defined children), `.compact` |
| Job rule keys / when | keys `if changes exists when start_in allow_failure variables needs interruptible`; when `on_success on_failure always never manual delayed` | |
| Workflow rule keys / when | keys `if changes exists when start_in allow_failure variables needs auto_cancel`; when `always never` | |
| `changes` (Simpl) | Array → `SimpleChanges`: `config should be an array of strings`, `config has too many entries (maximum 50)`; Hash → `ComplexChanges`: keys `paths compare_to regexp`, `config must use exactly one of these keys: paths, regexp`, `compare to should be a string`, `regexp should be a string`, `regexp is too long (maximum is 255 characters)`, `paths should be an array of strings`, `paths has too many entries (maximum 50)`, `regexp is invalid: <Ruby RegexpError message>` (compiled with **Ruby/Onigmo** via `Gitlab::Ci::Build::Rules::Rule::Clause.compile_regexp`, which also rejects `\g` subroutines, repeats > 1000 and compiled size > 1 MiB, `lib/gitlab/ci/build/rules/rule/clause.rb:44-82`); else `should be an array or a hash` | Simple: `{paths: cfg}`; Complex: raw |
| `exists` (Simpl) | String/Array/blank → `SimpleExists`: Array: `config should be an array of strings`, `config has too many entries (maximum 50)` (limit disabled for include rules); Hash → `ComplexExists`: keys `paths project ref regexp`, exactly one of `paths`/`regexp`, `config missing required keys: project` when `ref` non-nil, `paths` array ≤50, `project`/`ref`/`regexp` String, regexp ≤255 + Ruby compile; else `should be a string, an array of strings, or a hash` | Simple: `{paths: Array(cfg)}`; Complex: `paths` Array()'d, compact |
| `variables` | `Variables` without `allowed_value_data` → only scalar values (`config must be a string` for hash **and for `null`** values, verified) | `{"K" => "v"}` |
| `needs` | `Needs` with `allowed_needs: %i[job]` | |
| `auto_cancel` | `AutoCancel` | raw |

### 4.8 `needs` (`needs.rb`, `need.rb`, EE `ee/lib/ee/gitlab/ci/config/entry/need.rb`, `needs.rb`)

`Needs` (ComposableArray): `config can only be a hash or an array`, `config can not be an empty hash`, `config cannot use
"parallel: <number>".` (any need whose `parallel` is Numeric); composed: `config uses invalid types: <types>` (vs
`opt(:allowed_needs)`), `config must be less than or equal to 5` (cross-pipeline needs with `pipeline:`,
`NEEDS_CROSS_PIPELINE_DEPENDENCIES_LIMIT = 5`), EE: same message for > 5 cross-project needs (`project:`).
Value: entries grouped by `type` (UnknownStrategy entries have nil type and are skipped): `{job: [...],
cross_dependency: [...], bridge: [...]}`; `needs: []` → `{}`.

| Need strategy (first match) | Condition | Rules → Msg | type → value |
|---|---|---|---|
| `JobString` | String | `config can't be blank`, `config should be a string` | `:job` → `{name:, artifacts: true, optional: false}` |
| `JobHash` | Hash with `job`, none of `project ref pipeline` | keys `job artifacts optional parallel`; `job should be a string`/`can't be blank`; `artifacts`/`optional` boolean; `parallel` = `Product::Parallel`; composed: `config parallel:matrix value aliases are not supported in needs` | `:job` → `{name:, artifacts: artifacts || artifacts.nil?, optional: !!optional, parallel:?}` |
| `CrossPipelineDependency` | Hash with `job` and `pipeline`, no `project` | keys `pipeline job artifacts optional`, both Strings required | `:cross_dependency` → raw + `artifacts` default true, `optional` bool |
| EE `BridgeHash` | Hash without `job` and without `project` | keys `pipeline`; `pipeline` String presence | `:bridge` → raw `{pipeline:}` |
| EE `CrossProjectDependency` | Hash with `project` or `ref` | keys `project ref job artifacts`; all three Strings required | `:cross_dependency` → raw + `artifacts` default true |
| `UnknownStrategy` | anything else (in CE: any `project`/`pipeline`-only hash) | `<loc> has an unsupported type` | nil |

Job-name length vs `Ci::BuildNeed::MAX_JOB_NAME_LENGTH = 255` (`app/models/ci/build_need.rb:8`) is checked later in
`YamlProcessor` (`yaml_processor.rb:156-160`), not here.

### 4.9 Environment (`environment.rb`, `kubernetes.rb`)

| Node | Rules → Msg | Value |
|---|---|---|
| `Environment` | `config should be a hash or a string`; `name can't be blank`; name type/format message `name can contain only letters, digits, '-', '_', '/', '$', '{', '}', '.', and spaces, but it cannot start or end with '/'` (`Gitlab::Regex.environment_name_regex`, `lib/gitlab/regex.rb:63-77`; a String name that fails the format gets it once (`environment: production:staging`), an absent or non-String name gets it twice, after `name can't be blank` (`environment: 1`, `environment: {url: u}`); verified by the oracle cases `root-6028e875`, `root-ba3f70ea`, `environment-ef47f9e1`); Hash: keys `name url action on_stop auto_stop_in kubernetes deployment_tier`, `url should be a string` / `is too long (maximum is 255 characters)`, `action should be start, stop, prepare, verify, or access`, `deployment tier should be a string` (no enum check here), `on stop should be a string`, `kubernetes should be a hash`, `auto stop in should be a string` (no duration check here) | String → `{name:, action: 'start'}`; Hash → raw (no default `action` inserted); `environment_name` = name |
| `Kubernetes` | `config should be a hash` (+`can't be blank`); keys `namespace agent flux_resource_path managed_resources dashboard`; `namespace`/`agent`/`flux_resource_path` String; `namespace can't be blank` if flux_resource_path; `agent can't be blank` if flux_resource_path, dashboard, or `managed_resources.enabled == true`; `managed_resources` / `dashboard` JSON schemas (`schemas/kubernetes/*.json`, 64 KiB size limit → `is too large. Maximum size allowed is 64 KiB`); `namespace cannot be specified when dashboard.namespace is set`; `flux resource path cannot be specified when dashboard.flux_resource_path is set` | raw |

### 4.10 Retry (`retry.rb`) — location is always `retry`

| Strategy | Rules → Msg (full text) | Value |
|---|---|---|
| `SimpleRetry` (Integer) | `retry config must be greater than or equal to 0`, `retry config must be less than or equal to 2` | `{max: n}` |
| `FullRetry` (Hash) | `retry config contains unknown keys: …` (keys `max when exit_codes`); `retry max must be an integer` / `… greater than or equal to 0` / `… less than or equal to 2`; `retry when should be an array of strings or a string`; Array: `retry when contains unknown values: …`; String: `retry when is not included in the list`; `retry exit codes should be an array of integers or an integer`. Allowed `when` = `::Ci::Build.failure_reasons.keys` (`Enums::Ci::CommitStatus.failure_reasons`, 58 names at `app/models/concerns/enums/ci/commit_status.rb:11-68`, no EE extension; `failure_reason_aliases` (lines 83-95) are not consulted by validation) + `'always'` = 59 allowed values | raw hash with `when`/`exit_codes` Array.wrap'ed, nil `exit_codes` removed |
| `UnknownStrategy` | `retry config has to be either an integer or a hash` (Float, String, Array …) | |
| Warning (composed, `retry.rb:64-68,94-102`) | `when` containing a key of `Enums::Ci::CommitStatus.failure_reason_aliases` (`stuck_or_timeout_failure`, `job_execution_timeout`) adds the warning `` retry uses deprecated `when` value(s): stuck_or_timeout_failure. These match the more specific failure reasons that replaced them; migrate to those reasons. See https://docs.gitlab.com/ci/yaml/#retrywhen `` — note: location is just `retry` (no job name), warnings are **not** lowercased, and a `default:retry` with it is reported once for `default` plus once per inheriting job (verified, `t19.rb`) | |

### 4.11 Parallel / matrix (`product/parallel.rb`, `product/matrix.rb`, `product/variables.rb`, `product/matrix_value.rb`)

| Node | Rules → Msg | Value |
|---|---|---|
| `ParallelBuilds` (Numeric) | `config must be an integer` (floats), `config must be greater than or equal to 1`, `config must be less than or equal to 200` (`PARALLEL_LIMIT = 200`); `config cannot use "parallel: <number>".` if `allowed_strategies` excludes numeric | `{number: n.to_i}` |
| `MatrixBuilds` (Hash) | `config contains unknown keys`, `config missing required keys: matrix`, `config cannot use "parallel: matrix".` | `{matrix: [...]}` |
| `UnknownStrategy` | `<loc> should be an integer or a hash` | |
| `Matrix` | `config should be an array of hashes`; composed: `config generates too many jobs (maximum is 200)` (Σ over rows of Π value counts); with aliases: `config generates duplicate job names: [a, b], …` (≤3 labels) | `[row values]` |
| `Product::Variables` (row; location `…:matrix:variables`) | `config should be a hash of key value pairs, value can be an array` (keys String/Symbol/Integer, values String/Symbol/Integer or 1-level arrays of those or `{value:, alias:}` hashes; **booleans/floats/nil rejected**); `config requires at least 1 items`; alias hashes: FF `ci_parallel_matrix_value_alias` (beta, default **off**) off → `config matrix value aliases are not supported`; on → `MatrixValue` errors re-added e.g. `config matrix value config missing required keys: alias`, `config matrix value config alias can't be blank` (verified) | `{"VAR" => [String or {value: s, alias: s}]}` (scalars wrapped, `to_s`'d) |

### 4.12 Release (`release.rb`, `release/assets.rb`, `release/assets/links.rb`, `release/assets/link.rb`)

| Node | Rules → Msg | Value |
|---|---|---|
| `Release` | keys `tag_name tag_message name description ref released_at milestones assets`; `tag name should be a string` / `can't be blank`; `tag message should be a string`; `description should be a string` / `can't be blank`; `milestones should be an array of strings or a string`; `released at must be a valid datetime` (`DateTime.iso8601`); `ref must be a valid ref` (valid if `Commit.reference_valid?` or `Gitlab::GitRefValidator.validate`). **A non-Hash `release:` raises `TypeError`** in the `description`/`released_at` readers (verified; surfaces as "Undefined error (…)" in pipeline creation) | raw hash with `assets` replaced |
| `Assets` | keys `links`; `links should be an array of hashes`, `links can't be blank` | raw with `links` value |
| `Links` | `config should be an array`, `config can't be blank`. Its `entry :link` is **never instantiated** (Configurable only creates children for Hash configs) ⇒ `Link`'s `name`/`url` (`addressable_url`) validations are **dead code**: `links: [{name: n}, {foo: 1}]` is accepted (verified) | raw |

### 4.13 Secrets (EE, `ee/lib/gitlab/ci/config/entry/secret.rb` + providers)

| Node | Rules → Msg | Value |
|---|---|---|
| `Secret` | keys `vault file azure_key_vault gcp_secret_manager gitlab_secrets_manager token aws_secrets_manager`; `config must use exactly one of these keys: vault, azure_key_vault, gcp_secret_manager, gitlab_secrets_manager, aws_secrets_manager`; `token should be a string`; `token is required with gcp secrets manager` | `{vault:, gitlab_secrets_manager:, aws_secrets_manager:, gcp_secret_manager:, azure_key_vault:, file:, token:}.compact` |
| `vault` (Simpl) | String: `config can't be blank` → parsed `path/to/secret/field@engine` (`rpartition('@')`, `rpartition('/')`; engine path defaults `kv-v2`) → `{engine: {name: 'kv-v2', path:}, path:, field:}`; Hash: keys `engine path field`, `path`/`field` String required, `engine` Hash required → `Vault::Engine` (`name`,`path` required Strings); other → `should be a hash or a string` | |
| `aws_secrets_manager` (Simpl) | String: `config must contain at most one '#'` → `{secret_id:, field:?}`; Hash: keys `secret_id region version_id version_stage role_arn role_session_name field`, `secret should be a string`/`can't be blank` (attr `secret_id` humanizes to "Secret"), others String (`version should be a string` for `version_id`) | Hash: all 7 keys **including nils** |
| `azure_key_vault` | `config should be a hash`, keys `name version`, `name` required String | `{name:, version:}` (nil kept) |
| `gcp_secret_manager` | keys `name version`, `name` required String, `version must be an alphanumeric string` | `{name:, version: version&.to_s || 'latest'}` |
| `gitlab_secrets_manager` | keys `name source`; `name` required String, format `/\A[a-zA-Z0-9_]+\z/` → `name can contain only letters, digits and '_'.` (`ee/app/models/secrets_management/base_secret.rb:24-25`); `source` format `%r{\A(project|group/[a-zA-Z0-9_\-./]+)\z}` → `source must follow the format group/group_full_path or 'project'` | compact |
| `file` | `Boolean` | |
| Unused EE entries | `Akeyless::Secret`, `PagesPathPrefix` are defined but referenced nowhere in `lib/`/`ee/lib` CI config code | |

### 4.14 Workflow children

| Node | Rules → Msg | Value |
|---|---|---|
| `workflow:name` | `name should be a string`, `name is too long (maximum is 255 characters)` | raw (stripped by `Result`) |
| `auto_cancel` (`auto_cancel.rb`) | `config should be a hash`, keys `on_new_commit on_job_failure`; `on new commit must be one of: conservative, interruptible, none`; `on job failure must be one of: none, all` (enum keys of `Ci::PipelineMetadata`, `app/models/ci/pipeline_metadata.rb:11-20`); also `should be a string` | raw |

---

## 5. `default:` merging and `inherit:` semantics

### 5.1 Mechanism (two hops, both shallow, per key, by *entry object*)

1. **Top-level globals → `default`.** `Default` includes `Inheritable` (`default.rb:14`). After its own `compose!`,
   `Inheritable#inherit!` (`inheritable.rb:22-32`) walks `Default`'s declared nodes whose factory has `inherit: true`
   (`before_script after_script cache image services`, `default.rb:23-46`) and calls `overwrite_entry(deps=Root, key,
   self[key])` (`default.rb:75-83`):
   * both specified → `raise InheritError, "#{key} is defined in top-level and `default:` entry"` → whole config fails
     with that single error (no location prefix, not lowercased).
   * only top-level specified → `default`'s entry for that key **is replaced by the Root's entry object**.
   * The Root keeps its own entry too (and `Root` delegates `before_script_value image_value services_value
     after_script_value cache_value` to `default_entry`, `root.rb:72-76`). The *same object* is thus reachable from
     Root, Default and every inheriting job; its location stays `image` (its real parent/key), so a top-level
     `image: {name: 1}` with jobs `a` and `b` yields `image name should be a string` **four times** (root, default, a, b;
     verified `t20.rb`).
   * Top-level `variables`, `stages`, `include`, `workflow` are **not** routed through `default`.
2. **`default` → job.** `Processable#compose!` → `Inheritable#compose!` → for each job node with `inherit: true`
   (`Job`: `before_script after_script hooks cache image services timeout retry tags artifacts id_tokens`
   (`job.rb:88-157`) + `interruptible` (`processable.rb:82-85`); `Bridge`: only `interruptible`), call
   `Processable#overwrite_entry` (`processable.rb:130-135`):
   ```ruby
   return unless inherit_entry&.default_entry&.inherit?(key)
   return unless deps.default_entry
   deps.default_entry[key] unless current_entry.specified?
   ```
   and if the returned entry is `specified?`, `entries[key] = it` (`inheritable.rb:30`).
   * **Order matters**: `inherit!` runs after the job's own children were composed (`super` first,
     `inheritable.rb:12-16`), and `Root#compose!` composes `default` before `jobs` (declaration order; `Jobs` is created
     last by `compose_jobs!`, `root.rb:96-117`), so the inherited object is already composed. It is **not re-composed**
     in the job context: its `location`, `parent`, `key` stay those of `default` (errors read `default:image …`).
   * **Shallow**: whole entry replacement. No deep merge of `cache`, `artifacts`, `hooks`, `id_tokens`, `services`.
     `before_script` in the job replaces default's entirely.
   * `specified?` is false for `Undefined` (key absent) **and** for `Unspecified` (key present with `null`), so
     `image: null` in a job still inherits `default:image` (verified `t20.rb`: value `{name: "d"}`). A job-level
     `services: []` / `cache: []` *is* specified and blocks inheritance (value `[]`, verified).
   * Only jobs that reached `compose!` inherit — a job that failed `:new` validation has no children (§1.7).
3. **`job.value`** then reads `*_value` of whatever entry is in `entries[key]` — except for attributes read directly
   from raw config. The one important case: `Job#parsed_timeout` (`job.rb:220-229`) reads the raw `timeout` attribute;
   an inherited `default:timeout` is only used when FF `ci_default_timeout_inheritance` is enabled (default **off**,
   `config/feature_flags/gitlab_com_derisk/ci_default_timeout_inheritance.yml`). **So today `default: {timeout: 1h}` has
   no effect on the job's `timeout` value** (verified: `nil` without FF, `3600` with FF). (The runner-side value may
   still get the project timeout; out of scope.)

### 5.2 `inherit:` keyword (job level)

| `inherit:default` | Effect | `inherit:variables` | Effect (`Variables::Helpers.apply_inheritance`, `lib/gitlab/ci/variables/helpers.rb:35-42`) |
|---|---|---|---|
| absent / `true` | inherit every inheritable key | absent / `true` | all top-level variables |
| `false` | inherit nothing (job value has no `image` etc. unless own) | `false` | none |
| `[image, tags]` | only listed keys; list items must be among `Default::ALLOWED_KEYS` (`inherit:default config contains unknown values: foo`) | `[A, B]` | only top-level vars whose key is listed; names are not validated against anything |
| other | `<loc> should be a bool or array of strings` (UnknownStrategy, original case) and nothing inherited | other | same message |

Notes:
* `inherit:` is evaluated per job; `extends:` was already resolved before Entry processing, so an `inherit:` from an
  `extends` parent is just part of the merged hash.
* `default:` cannot contain `variables` (`default config contains unknown keys: variables`); job-level variables
  inheritance is purely the top-level `variables:` filtered by `inherit:variables`.
* `interruptible` from `default` applies to bridges too.
* Root's `workflow:rules` presence and the project setting `ci_skip_branch_pipelines_for_mrs?` (`processable.rb:161-163`)
  delete the `only/except` **defaults** (not user-given values) (`processable.rb:92-110`).

---

## 6. Variables

### 6.1 Shapes per context (`variables.rb`, `variable.rb`)

`Variables < ComposableHash`, `type: Hash`, children `Variable` with `metadata: { allowed_value_data: opt(:allowed_value_data) }`
(`variables.rb:40-46`). `Variable` is Simplifiable:

| Strategy | Applies to | Validations → Msg | `value` | `value_with_data` | `value_with_prefill_data` |
|---|---|---|---|---|---|
| `SimpleVariable` | scalar: String, Symbol, Integer, Float, true, false (`ScalarValidator.validate`, `validators.rb:475-484`) | `key must be an alphanumeric string` (String/Symbol/Integer key ok; `true`, `1.5` keys fail → `variables:true key must be an alphanumeric string`, verified) | `config.to_s` (`1.1` → `"1.1"`, `true` → `"true"`; Ruby Float#to_s — `1e20` → `"1.0e+20"`) | `{value: to_s}` | same as with_data |
| `ComplexVariable` | Hash, including `{}`; `KEY: null` arrives here as `{}` because `ComposableHash#compose!` passes `config.nil? ? {} : config` to the factory (`composable_hash.rb:27-28`; same for every ComposableHash: `id_tokens`, `inputs`, `secrets`) | `key` alphanumeric; `value` scalar (`value must be a scalar`), `description` alphanumeric, `expand` boolean (`expand should be a boolean value`), `options` array_of_strings; if `allowed_value_data` empty → `config must be a string`; else extra keys → `config uses invalid data keys: k1, k2`; `options` present and not including `value` → `config value must be present in options` | `config_value.to_s` (`nil` → `""`) | `{value:, raw: !expand}` (`raw` only if `expand` key present) | with_data + `description`, `options` (compact) |
| `UnknownStrategy` | Array, nil-ish others | `variable definition must be either a string or a hash` (**no location**) | | | |

Note on `KEY: null`: verified behaviour — at root and job level it yields `{value: ""}` (ComplexVariable with empty
config; also `{value: null}` → `""`, `1e20` → `"1.0e+20"`, `t20.rb`); in `rules:variables` and `services:variables`
(no `allowed_value_data`) the same `{}` yields `config must be a string` (verified).

`allowed_value_data` per context:

| Context | metadata | Allowed hash keys |
|---|---|---|
| top-level `variables:` | `root.rb:51-54` | `value description expand options` |
| job / bridge `variables:` | `processable.rb:68-71` | `value expand` |
| `rules:variables` (job & workflow), `services:variables`, `parallel:matrix` rows (different entry, `Product::Variables`) | none | scalars only |

`Entry::Variables#value` = `{ "KEY" => "str" }` (keys `to_s`); `value_with_data` = `{ "KEY" => {value:, raw:?} }`;
`value_with_prefill_data` adds `description`, `options` (used for the "Run pipeline" form prefill; `Config#variables_with_prefill_data`,
`config.rb:119-123`).

### 6.2 Downstream merge (after Entry)

* `Result#root_variables = transform_to_array(@ci_config.variables_with_data)` (`yaml_processor/result.rb:134`) →
  `[{key:, value:, raw:?}]`.
* Per job: `job_variables: transform_to_array(job[:job_variables])` and
  `yaml_variables_for(job) = inherit_yaml_variables(from: root_variables, to: job_variables, inheritance:
  root_variables_inheritance)` (`result.rb:93-103`) = `(job_vars + filtered_root_vars).uniq { key }` — **job variables
  first, in job order, followed by non-overridden root vars in root order** (`helpers.rb:8-15`).
* `rules:variables` are applied later at seed time (out of scope here).

---

## 7. Server-state-dependent validations and constants

| Where | Dependency | Value at `e550935b1397` | Effect |
|---|---|---|---|
| `Caches` (`caches.rb:17`) | `Gitlab::CurrentSettings.ci_max_caches_per_job` (application setting) | default **4** (`app/models/application_setting.rb`, must be > 0) | `config no more than N caches can be created` |
| `Timeout` (`timeout.rb:14`) | `Project::MAX_BUILD_TIMEOUT` | `1.month` = 2 629 746 s (ActiveSupport month); limit string `"1 mo 10 hrs 29 mins 6 secs"`; `ChronicDuration.parse("1 month")` = 2 592 000 ⇒ `"1 month"` passes, `"31 days"` fails | `should not exceed the limit` |
| `Artifacts` (`artifacts.rb:38-41`) | `Ci::JobArtifact::EXPOSED_PATH_REGEX` `/\A[^*]*\z/`, `MAX_EXPOSED_AS_LENGTH` 100 | constants | expose_as checks |
| `Retry` (`retry.rb:61,95`) | `Ci::Build.failure_reasons` (58 keys) + `failure_reason_aliases` | `app/models/concerns/enums/ci/commit_status.rb:11-68,83-95` | allowed `when` values; deprecation warning |
| `AutoCancel` (`auto_cancel.rb:12-13`) | `Ci::PipelineMetadata` enums | `on_new_commit`: `conservative interruptible none`; `on_job_failure`: `none all` (`app/models/ci/pipeline_metadata.rb:11-20`) | `must be one of:` |
| `BaseInput` / job `inputs` (`base_input.rb:27`, `job.rb:77`) | `Ci::Inputs::Builder.input_types` + input classes | `array boolean number string` (`lib/ci/inputs/builder.rb`) | `input type unknown value: …`, plus builder errors |
| `Environment` (`environment.rb:23-32`) | `Gitlab::Regex.environment_name_regex` + message | `lib/gitlab/regex.rb:63-77` | name format |
| `Release` (`release.rb:42-43`) | `Commit.reference_valid?` (`/\A\h{7,64}\z/`, `app/models/commit.rb:197-199`, `lib/gitlab/git/commit.rb:18-22`) or `Gitlab::GitRefValidator.validate` (pure; `lib/gitlab/git_ref_validator.rb`: non-empty, not `refs/heads/`/`refs/remotes/` prefix, not `HEAD`, no leading `-`, no trailing `/` or `.`, no bytes `\x00-\x1f\x7f ~^:?*[\`, no `..` `//` `@{`, no component starting with `.` or ending `.lock`) | pure functions | `ref must be a valid ref` |
| `Policy` / `ExpressionValidator` (`policy.rb:51`, `validators.rb:486-492`) | `Gitlab::Ci::Pipeline::Expression::Statement#valid?` (lexer/parser of `$VAR == "x"` expressions, `lib/gitlab/ci/pipeline/expression/**`; the gem `gems/gitlab-ci-config` holds only the lexer) | pure | `invalid expression syntax` |
| `Regexp`/`Re2` validators (`validators.rb`) | `Gitlab::UntrustedRegexp::RubySyntax` (RE2 via `re2` gem) | pure | `… must be a regular expression with re2 syntax` |
| `rules:changes/exists:regexp` | `Gitlab::Ci::Build::Rules::Rule::Clause.compile_regexp` — **Ruby/Onigmo**, `REGEXP_MAX_LENGTH = 255` | pure but engine-specific | `regexp is invalid: <Onigmo message>` |
| `Tags` (`tags.rb:21`) | `Gitlab::Ci::Tags::Parser` (`lib/gitlab/ci/tags/parser.rb`) | pure | count limit 50 |
| Durations (`validators.rb:149-200`, `616`) | `ChronicDuration` (gem `gitlab_chronic_duration`), `Gitlab::Ci::Build::DurationParser` (`never` + ChronicDuration), `ExpandVariables::VARIABLES_REGEXP` (skip if `variable: true`) | pure | `should be a duration` |
| `Kubernetes` / `Imageable#executor_opts` / `Job#run` | `JsonSchemaValidator` (gem `json_schemer` 2.4.0, `app/validators/json_schema_validator.rb`), schemas in-repo | pure | json_schemer messages (`detail_errors: true`) |
| `Reports` lsif warning (`reports.rb:88`) | `Rails.application.routes.url_helpers.help_page_url` | instance URL | warning text varies per instance |
| `Processable#skip_branch_pipelines_for_mrs?` (`processable.rb:161-163`) | `opt(:project).ci_skip_branch_pipelines_for_mrs?` (project CI/CD setting, default false) | per project | drops `only/except` defaults |
| `Needs` (later, `yaml_processor.rb:156-160`) | `Ci::BuildNeed::MAX_JOB_NAME_LENGTH` = 255 | constant | YamlProcessor error, not Entry |
| `Secret` (`ee/…/gitlab_secrets_manager/secret.rb:18-23`) | `SecretsManagement::BaseSecret::SECRET_NAME_FORMAT` `/\A[a-zA-Z0-9_]+\z/` + message | `ee/app/models/secrets_management/base_secret.rb:24-25` | name format |
| Feature flags | `Feature.enabled?(…, project)` via `Config::FeatureFlags.with_actor(project)` (`config.rb:61-75`) | see §8 | |

Everything else in the Entry tree is a pure function of the YAML (after include/extends/!reference).

---

## 8. Feature flags touched by the Entry tree

| Flag | Type / default (`config/feature_flags/…`) | Where | Behaviour when ON |
|---|---|---|---|
| `ci_config_skip_unneeded_composed_validation` | gitlab_com_derisk, **off** (19.8) | passed as Root metadata (`config.rb:66-70`), read via `opt` in `validatable.rb:29` | skips `validate(:composed)` for classes with no `on: :composed` validations — no observable error change in tests (spurious composed errors come from classes that *do* have composed validations) |
| `ci_config_duration_validator_parse_once` | gitlab_com_derisk, **off** (19.7) | `validators.rb:174-178` (instance actor, memoized in SafeRequestStore) | `DurationValidator` delegates to `ParsedDurationValidator` (parse once); intended same messages |
| `ci_default_timeout_inheritance` | gitlab_com_derisk, **off** (19.6) | `job.rb:224` | inherited `default:timeout` becomes the job `timeout` |
| `increase_ci_cache_key_files_limit` | beta, **off** (19.5) | `files.rb:44` | `cache:key:files` max 10 instead of 2 |
| `ci_parallel_matrix_value_alias` | beta, **off** (19.7) | `product/variables.rb:27` | `{value:, alias:}` matrix values accepted (else `matrix value aliases are not supported`); duplicate-name check |
| `ci_check_limits_during_job_normalization` | beta, **off** (19.7) | `config.rb:298` (Normalizer, after Entry) | needs-size limits during normalisation (out of Entry scope) |

A Go tool should expose these as explicit options with the upstream defaults.

---

## 9. Idiosyncrasies a faithful reimplementation must reproduce (or consciously diverge from)

1. **Whole-message downcase** (`validator.rb:10-16`) including job names, keys, values and the location — but not for
   `UnknownStrategy` messages, `InheritError`, `Jobs` "should implement" (special gsub), or warnings.
2. **No de-duplication** of errors or warnings; entries reached by several paths (top-level → default → N jobs) report
   once per path; several validators emit the same text twice (`config should be a hash` for hooks/workflow/artifacts/
   cache items, environment name format for non-String names).
3. **Gating**: a node that fails `:new` validation never builds children; one unclassifiable job (`jobs foo config
   should implement the script:, run:, or trigger: keyword`) suppresses every other job error; a job with a bad
   attribute hides its children's errors. But `:composed` validations still run on invalid nodes (spurious
   `config should contain either a trigger or a needs:pipeline`).
4. **Locations lose indices**: array items are keyed by class name (`jobs:a:rules:rule`, `…:services:service`,
   `…:needs:need`, `…:parallel:matrix:variables`), `cache` vs `caches` differ, `retry` has no path at all, variable
   locations contain the variable key (`jobs:a:variables:FOO`), `nil` keys produce class-name segments
   (`variables:simple variable`).
5. **Release crash**: non-Hash `release:` raises `TypeError` instead of a validation error.
6. **Dead validations**: `release:assets:links` items (`Link`) never validated; image/service `ports` always rejected
   (`config contains disallowed keys: ports`) because `with_image_ports` metadata is never set; `Akeyless::Secret`,
   `PagesPathPrefix` unused; `Node` deprecation machinery unused.
7. **Value quirks**: `coverage` strips the first and last character only; `cache:policy` format regex is unanchored;
   tags are not stripped/deduped in the value; `cache:key:files` leading `/` stripped; `Variables` stringify with Ruby
   `to_s`; `matrix` values stringified; `pull_policy` string → array; `environment` string → `{name, action: 'start'}`
   but hash form gets no default `action`.
8. **`default:timeout` is ignored** for the job value unless a flag is enabled (§5.1).
9. **`Integer` timeouts are invalid** (`timeout: 3600` → `should be a duration` *and* `should not exceed the limit`).
10. **Hidden jobs** with `{}`/`null`/`false` bodies are errors (`jobs:.hidden config can't be blank`), string bodies are fine.
11. **`default`/`workflow` with job-like content** (`script:`) become *jobs* named `default`/`workflow` (§2.2).
12. **Delayed `start_in` limit** compares two `from_now` timestamps (`validators.rb` duration limit) — effectively `<=`
    1 week, so `'1 week'` passes.
13. **Errors are strings only** — no structured kind/code; consumers (API, UI, lint) show the list as-is (first error in
    some UIs).

---

## 10. Implications for a Go reimplementation

### 10.1 Straightforward
* The tree shape: a static, declarative schema per entry (allowed keys, child entry types, defaults, inherit flags,
  metadata) — maps cleanly to Go structs/tables generated from the Ruby DSL. ~70 entry classes, most are leaf
  type/format checks.
* Shape-dispatch (`Simplifiable`) = ordered list of predicates → strategy; `UnknownStrategy` for the rest.
* Pure validators: allowed/required/mutually-exclusive/disallowed keys, type checks, length/numericality, enums, the
  custom validators in §1.14 — each is a few lines of Go with a fixed message string.
* Value normalisation per entry (§3–4 "Value" columns): small, deterministic transforms.
* `GitRefValidator`, `Tags::Parser`, `Variables::Helpers`, stage injection — pure, small.

### 10.2 Hard or ambiguous
* **Message formatting fidelity**: ActiveModel `full_messages` (`human_attribute_name` = `humanize`: `_id` suffix
  removed, underscores → spaces, first letter capitalised, then everything lowercased), plus the
  `jobs ([a-z\s]+) config should implement` gsub, plus UnknownStrategy exceptions. Byte-exact parity needs a table of
  (attribute → humanized name) and the downcase rules — including downcasing user-supplied job names/values inside
  messages (Unicode `String#downcase` semantics).
* **Error order** (§1.7): a node's own messages come first — all its validators in ActiveModel declaration order
  (concern-provided validations before the class's own `validations do` blocks; `validate do` blocks where declared),
  as left by the *last* validation pass (`:composed` clears and re-runs the context-less ones) — then each child's
  errors, recursively, in entry insertion order: for Configurable that is `entry` **declaration** order (for `Job`:
  Processable's `stage only except rules variables inherit environment interruptible`, then Job's own `before_script
  script after_script hooks cache image services timeout retry tags artifacts needs coverage release parallel
  allow_failure id_tokens publish pages inputs`, then EE), **not** YAML key order; for ComposableHash/Array it is
  config order; `Root` composes `jobs` last. Must be replicated exactly if error lists are diffed.
* **Gating and duplication** (§9.2-3): emulate `:new` vs `:composed` phases and shared-object inheritance, or decide to
  diverge (e.g. deduplicate) behind a "compat" switch.
* **Regex engines**: RE2 via the `re2` gem (`only/except` refs, `coverage`, `rules:if`/`only:variables` `=~` patterns
  through `Gitlab::UntrustedRegexp`) — Go's `regexp` implements RE2 syntax, so it is the natural fit, but the
  `/pattern/flags` parsing (`UntrustedRegexp::RubySyntax`) and edge cases must be checked against the gem (not
  verified here). `rules:changes:regexp` / `rules:exists:regexp` are compiled with **Ruby/Onigmo**
  (`Clause.compile_regexp`; lookarounds and backrefs allowed) plus GitLab-specific rejections, and the error text is
  Ruby's `RegexpError` message — needs a backtracking engine (e.g. `dlclark/regexp2`) with message mapping, or must be
  flagged as approximate.
* **ChronicDuration** parsing (`gitlab_chronic_duration` 0.13.0: units, abbreviations, `"1h30m"` → 5400, bare
  `"3600"` → 3600 seconds, `"2 weeks"` → 1 209 600, `"1 month"` → 2 592 000 = 30 days, whereas `Project::MAX_BUILD_TIMEOUT`
  = `1.month` = 30.436875 days; unparsable → `nil`; verified) — needs a port with a test corpus; `DurationParser` adds
  `never`; duration *values* are only accepted as YAML strings (Integer → `should be a duration`).
* **json_schemer messages** for `run`, `executor_opts`, `kubernetes:managed_resources/dashboard` (`detail_errors`) —
  exact wording requires porting json_schemer's error formatter.
* **YAML typing** (loader is another research topic; noted because Entry validators depend on it): GitLab loads with
  Psych `YAML.safe_load(…, permitted_classes: [Symbol], permitted_symbols: [], aliases: true)`
  (`lib/gitlab/config/loader/yaml.rb:30-33`), i.e. YAML 1.1 scalars: bare `on`/`yes` → `true`, `off`/`no` → `false`
  (verified with local Psych: `"on: 1\nyes: 2"` → `{true=>2}`), so job names / variable keys can be booleans or
  Integers. Entry behaviour then depends on Ruby types: `jobs:1 name should be a symbol`, `variables:true key must be an
  alphanumeric string`, Float `to_s` (`1.0e+20`). A Go YAML 1.2 decoder will type these differently.
* **`Expression::Statement` parser** for `rules:if`/`only:variables` — needs a full port (lexer exists in
  `gems/gitlab-ci-config`; parser in `lib/gitlab/ci/pipeline/expression/`).
* **Release `TypeError`** and other crash paths: choose to emit a synthetic error.

### 10.3 Server-state dependencies (must be inputs/options)
`ci_max_caches_per_job` (default 4), `Project::MAX_BUILD_TIMEOUT` (1 month), project
`ci_skip_branch_pipelines_for_mrs`, feature flags (§8), EE vs CE (secrets, identity, dast_configuration, needs
`project:`/`pipeline:` forms and cross-project limit), instance help URL (lsif warning), failure-reason enum list
(changes between GitLab versions), `Ci::PipelineMetadata` enums, input types. Everything else is static.

### 10.4 Provenance that must flow through the tree
* **Every Entry node ↔ YAML node** (file, line, column, include chain). Upstream errors carry only the `location`
  string (key path, no array index, class-name segments) — insufficient to locate a node; the Go tree must keep the
  original node pointer and the array **index** for ComposableArray items and Simplifiable strategies.
* **Inherited entries**: a job's `image` may originate from `default:image` *or* the top-level `image:` (moved into
  default) — record `inherited_from: default|top-level` plus the origin node; the job value must point to the default's
  node, not the job.
* **Synthetic defaults**: `stage: test`, `only: {refs: [branches, tags]}` (and its deletion when rules/workflow:rules
  present), `cache` defaults (`key: default`, `policy: pull-push`, …), `artifacts:paths: [public]` for pages,
  `environment.action: start`, `needs` `artifacts: true/optional: false`, `scheduling_type`, `ignore`, `type: string`
  for inputs, gcp secret `version: latest`, vault engine `kv-v2` — mark as synthetic with the rule that produced them.
* **Normalised values** (flattened `script`, wrapped arrays, stringified variables/matrix values, parsed timeout
  seconds, stripped cache file paths, coverage slice) — keep a link raw node → normalised value.
* **`extends`/`!reference`/includes** were resolved before the Entry tree; their provenance must already be attached to
  the hash nodes the Entry layer consumes (merging in `Extendable` is a deep merge, so per-leaf provenance is needed).
* **Errors/warnings**: attach node + rule id + upstream-compatible message; with duplicates, attach every path (job
  name) that reached the shared node.
