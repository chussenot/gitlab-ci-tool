---
title: "Rules, expressions and variables"
description: "The pipeline creation chain, the rules expression language and variable precedence in GitLab."
audience: contributors
---

# Pipeline creation chain, rules, expression language and variables

> Research note, Phase 0. Reference: `gitlab-org/gitlab` (CE+EE) @ `0f651619c804` (19.8.0-pre, 2026-12-17).
> All paths are relative to that repository.

**Confidence markers**
- **[code]**: read directly from source.
- **[test]**: confirmed by an upstream spec.
- **[harness]**: executed against the *real* GitLab Ruby files with minimal stubs (local Ruby 3.3.6 with the `re2` gem; same approach as [`tools/oracle-spike`](../../how-to/run-the-oracle-spike.md)).
- **[doc]**: taken from the docs.
- **[UNCERTAIN]**: inferred and not verified.

Configuration processing (`Gitlab::Ci::Config#build_config`) is described in [processing-pipeline.md](processing-pipeline.md) and not repeated here.

---

## 1. Pipeline creation chain

### 1.1 Step order and classification

The sequence is defined in `app/services/ci/create_pipeline_service.rb:13-50`. `Chain::Sequence#build!` runs the steps in order and stops at the first `break?` (`lib/gitlab/ci/pipeline/chain/sequence.rb:15-35`). All step classes live under `lib/gitlab/ci/pipeline/chain/`.

| # | Step | Kind | Notes |
|---|------|------|-------|
| 1 | `Build` | setup | Assigns source, ref, sha, before_sha, MR, trigger, schedule, user and pipeline variables onto the pipeline. |
| 2 | `Validate::Abilities` | validation | Permissions. EE adds DAST, mirror and policy bypass checks. |
| 3 | `Validate::Repository` | validation | Errors: `'Ref is ambiguous'`, `'Reference not found'`, `'Commit not found'`. |
| 4 | `Build::Associations` | setup | Pipeline variables, with permission, count and duplicate checks. |
| 5 | `Limit::RateLimit` | limit | Skipped when linting. |
| 6 | `Validate::SecurityOrchestrationPolicy` | EE validation | |
| 7 | `AssignPartition` | setup | |
| 8 | `PipelineExecutionPolicies::EvaluatePolicies` | EE | Builds the policy pipelines. |
| 9 | `NoPipeline` | gate | `ci.no_pipeline` push option. |
| 10 | `Skip` | gate | `SKIP_PATTERN = /\[(ci[ _-]skip\|skip[ _-]ci)\]/i` on the commit message (or the MR title); `ci.skip` push option. Lint passes `ignore_skip_ci: true`. |
| 11 | `Validate::Config` | validation | Input count and size. |
| 12 | `Config::Content` | config | `ProjectConfig` source selection. Error: `'Missing CI config file'`. |
| 13 | **`Config::Process`** | **config** | **YamlProcessor runs here** (`config/process.rb:14-17`). Include rules, extends, `!reference`, Entry validation and YamlProcessor logical validation all happen here. If the config is empty only because of include rules, the failure is `filtered_by_rules`. Otherwise `result.errors.first` is reported with `failure_reason: :config_error`. Any other `StandardError` becomes `"Undefined error (#{correlation_id})"` (`config/process.rb:33-41`). |
| 14 | `StopLinting` | gate | Breaks when `linting: true` (the new CI Lint "validate" mode). |
| 15 | `Validate::AfterConfig` | validation | Composite identity; EE identity verification. |
| 16 | `RemoveUnwantedChatJobs` | config | |
| 17 | `SeedBlock` | hook | |
| 18 | **`EvaluateWorkflowRules`** | **rules** | See 1.2. |
| 19 | `Limit::JobCandidates` | limit | Counts config jobs *before* rules (`limit/job_candidates.rb:59-63`). |
| 20 | **`Seed`** | **rules + seeding** | Job `rules`, `only`/`except`, needs checks and variable expansion all happen here. See 1.3. |
| 21 | `Limit::Size` | limit | |
| 22 | `Limit::ActiveJobs` | limit | |
| 23 | `Limit::Deployments` | limit | |
| 24 | `Validate::External` | validation | Calls the external pipeline validation HTTP service. **It runs in dry_run too.** |
| 25 | `SetBuildSources` | seeding | |
| 26 | **`Populate`** | seeding | `pipeline.stages = seed.stages` (`populate.rb:18`). If the pipeline is empty, `::Ci::Pipeline.rules_failure_message` is reported with `failure_reason: :filtered_by_rules` (`populate.rb:24-26`). `.pre`/`.post`-only pipelines count as empty, and so does a pipeline whose stages hold only rules-parse-failure jobs. Error: `'Failed to build the pipeline!'` (`populate.rb:31`). |
| 27 | `PopulateMetadata` | seeding | Sets `workflow:name`: expanded with `ExpandVariables.expand` over the *Global* context's `variables_sorted_and_expanded`, then masked and truncated (`populate_metadata.rb:26-50`). Sets `auto_cancel` as config merged with the workflow-rule result, with the rule winning (`populate_metadata.rb:54-63`). |
| 28 | `ApplyPolicies` | EE | Merges policy jobs. |
| 29 | `StopDryRun` | gate | Breaks when `dry_run`. |
| 30-33 | `EnsureEnvironments`, `EnsureResourceGroups`, `Create`, `CreateCrossDatabaseAssociations` | persistence | |
| 34-38 | `CancelPendingPipelines`, `Metrics`, `TriggerBuildHooks`, `ComponentUsage`, `Pipeline::Process` | post | Ends with `InitialPipelineProcessWorker`. |

Command flags:
- `Command#readonly?` is `dry_run? || linting?`.
- `allocate_pipeline_iid?` is `!readonly?` (`chain/command.rb:23-33`). As a result, **`CI_PIPELINE_IID` is `""` in dry runs** and during workflow rules (see §4.5).

`Chain::Helpers#error` sanitizes messages with `tags: []` (`chain/helpers.rb:8-29`), which strips markup and links.

User-visible failure messages [code] (`app/models/concerns/ci/has_completion_reason.rb`; links removed by sanitize):
- `filtered_by_rules`: "The resulting pipeline would have been empty. Review the rules configuration."
- `filtered_by_workflow_rules`: "The pipeline did not run. Review the workflow:rules configuration for the pipeline."

### 1.2 `EvaluateWorkflowRules` (`chain/evaluate_workflow_rules.rb`)

- The rules object is `Gitlab::Ci::Build::Rules.new(workflow_rules_config, default_when: 'always')` (`:52-54`).
- It is evaluated against `Context::Global.new(pipeline, yaml_variables: root yaml variables)` (`:57-60`).
- When the result does not `pass?`, the step errors with `filtered_by_workflow_rules` (`:31`).
- EE pipeline execution policies can force creation to continue (`:16-26`, `pipeline_creation_forced_to_continue`). Project jobs are then dropped.
- **A ParseError inside workflow rules is silently swallowed.** `Rules#evaluate` turns it into `Result(when: 'never', errors: [...])` (`lib/gitlab/ci/build/rules.rb:49-50`). The workflow step only checks `pass?` (`:43-48`), so the user just sees "did not run". [code]
- Context variables are `stub_build.scoped_variables`, minus keys matching `/\ACI_(JOB|BUILD)/` (`lib/gitlab/ci/build/context/global.rb:16-24`). That gives pipeline-level predefined, yaml (root), user and secret variables, plus job-time extras of a stub build. See §4.3.

### 1.3 `Seed` (`chain/seed.rb`) and `Seed::*`

Step entry (`chain/seed.rb`):
- `ensure_project_iid!` runs only when `allocate_pipeline_iid?` (`:26`).
- `pipeline.protected = @command.protected_ref?` (`:32`).
- `root_variables` is `merge_variables(yaml_processor_result.root_variables, workflow_rules_result.variables)` (`:115-120`). **Variables from workflow rules win over root `variables:`** (`Helpers.merge_variables` is `(new + current).uniq { key }`, `lib/gitlab/ci/variables/helpers.rb:8-15`).
- Seeding has a timeout: `'Pipeline creation timed out while evaluating rules. Pipelines with many jobs defined in the configuration can take longer to evaluate.'` (`chain/seed.rb:17-18`). The default is 900 s, overridable with env `GITLAB_CI_PIPELINE_SEED_TIMEOUT_SECONDS` and clamped to 1..1800 (`:95-103`).
- Seed errors are joined with `"\n"` and reported as `config_error`.

`Seed::Build` (`lib/gitlab/ci/pipeline/seed/build.rb`):
- **`included?` (`:66-81`)**:
  - if `rules` are present: `rules_result.pass?`;
  - else if `only`/`except` are present: `all_of_only? && none_of_except?`;
  - else `true`.
  - `rules` and `only`/`except` are mutually exclusive at config validation.
- **`errors` (`:83-94`)** are, in order:
  - `rules_errors`: `"Failed to parse rule for #{name}: #{msg}"`;
  - `needs_errors`;
  - `variable_expansion_errors`: `"#{name}: #{errors}"`;
  - null-byte errors.
- **`needs_errors` (`:168-194`)**:
  - Over the limit: `"#{name}: one job can only need #{max} others, but you have listed #{n}. See needs keyword documentation for more details"`. The limit is the `ci_needs_size_limit` plan limit; the spec default is 50.
  - `optional: true` needs are skipped.
  - A missing need gives: `"'#{name}' job needs '#{need}' job, but '#{need}' does not exist in the pipeline. This might be because of the only, except, or rules keywords. To need a job that sometimes does not exist in the pipeline, use needs:optional."`
  - A need on a job whose rules failed to parse gives the variant `"... but the rules for '#{need}' could not be evaluated: ..."`.
  - Lookup covers jobs in previous stages *and* the current stage.
- **Gap.** `@needs_attributes` is captured in `initialize` before rules are applied (`:19`). **`rules:needs` replacements are therefore not existence-checked at seed time.** They are only checked statically by YamlProcessor (`lib/gitlab/ci/yaml_processor.rb:114-120`). [code; behaviour at runtime UNCERTAIN, presumably the processing layer then drops or fails the need]
- **`rules_attributes` (`:258-267`)**: `rules_result.build_attributes` merged with `yaml_variables: merge_variables(job yaml_variables, rules_result.variables)`, so **rule variables win**. `Result#build_attributes` (`lib/gitlab/ci/build/rules.rb:11-21`) sets:
  - `when`;
  - `options.start_in`;
  - `allow_failure`;
  - `scheduling_type: :dag` if `needs[:job]` is present;
  - `needs_attributes` (job needs only; `needs&.dig(:job)`);
  - `interruptible`.
  - `nil`s are compacted, so rules only override keys they set.
- `allow_failure_criteria` (`allow_failure:exit_codes`) is cleared when the rule sets `allow_failure` (`:310-315`).
- `calculate_yaml_variables!` is `inherit_yaml_variables(from: root_variables (global + workflow-rule vars), to: job vars, inheritance: inherit:variables)` (`:327-331`; `helpers.rb:29-41`). Job vars win over root vars, and `inherit:variables` can be `true`, `false` or a list.
- The evaluation context is `Context::Build.new(pipeline, @seed_attributes)`, i.e. seed attributes *before* rules.
- Tags are expanded with `ExpandVariables.expand_existing` over the unexpanded `variables_hash`.

Base attributes come from `YamlProcessor::Result#build_attributes` (`lib/gitlab/ci/yaml_processor/result.rb:152-178`):
- `when: job[:when] || 'on_success'`.
- `allow_failure: job[:ignore]`, where `ignored?` is `allow_failure` if it is set, else `manual_action?` (`lib/gitlab/ci/config/entry/job.rb:231-233`).
- **`ignore` is computed from the job-level `when`, not from the rule's `when`.** So `rules: [{when: manual}]` gives `allow_failure: false` unless the rule sets it. This matches the documented "when: manual in rules defaults allow_failure to false". [code; doc-consistent]

`Seed::Stage` (`lib/gitlab/ci/pipeline/seed/stage.rb:91-104`):
- If the stage has at least one included build, only included builds are kept.
- If *no* build in the stage is included, builds whose rules raised a ParseError are kept as `rules_parse_failure!` jobs: `when: on_success`, `status: failed`, `failure_reason: rules_parse_failure`, `allow_failure: true`, plus a job message.
- In stages with included builds, the same parse error instead becomes a pipeline-level seed error (via `errors`).
- Spec coverage: "when every build is excluded by a rules parse error" in `spec/lib/gitlab/ci/pipeline/seed/stage_spec.rb`. [test]
- `Populate` treats a pipeline made only of such stages as empty. [code]

### 1.4 CI Lint: static lint versus `dry_run` (`lib/gitlab/ci/lint.rb`, `lib/api/lint.rb:69,77`)

**Legacy static** (`legacy_static_validation`):
- Runs `YamlProcessor` directly with the project, sha (`find_ref`) and user.
- It uses an *unsaved* `Ci::Pipeline.new(source: nil)` context for config variables (`lib/gitlab/ci/config.rb:44`).
- The job list is *every* config job, with `only`/`except`/`needs`/`when`/`allow_failure` as written.
- No workflow rules, job rules, seed checks or limits are evaluated.

**`validate` without dry run** (new path): `CreatePipelineService` with `linting: true`. It stops at `StopLinting` (after `Config::Process`), so the coverage is the same as static plus the chain validations before step 14.

**`dry_run: true`**:
- Runs `CreatePipelineService.execute(:push, ignore_skip_ci: true, dry_run: true, content:)` with ref = `dry_run_ref` or the default branch.
- Everything up to `StopDryRun` runs: workflow rules, job rules/only/except, needs checks, variable expansion, limits, **external validation**, and EE PEP/SEP merging.
- Jobs are reported from `pipeline.stages` with their effective `when` and `allow_failure`.
- **Simulated state:**
  - source is always `push`;
  - no MR, so `CI_MERGE_REQUEST_*` is absent and `changes` has no MR diff;
  - `before_sha` is blank, so `changes` without `compare_to` resolves to `true` ([UNCERTAIN] whether a push-diff is computed; `branch_updated?` needs push data, so `changed_paths` is likely `nil` and gives `true`);
  - no pipeline/trigger variables;
  - `CI_PIPELINE_IID` is `""`.

---

## 2. Expression language (`rules:if`, `workflow:rules:if`, `include:rules:if`, `only/except:variables`, `spec:inputs` rules)

### 2.1 Code locations

| Part | File |
|------|------|
| Lexer + lexemes | `gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexer.rb`, `.../lexeme/*.rb` (moved into the gem) |
| Parser, Statement | `lib/gitlab/ci/pipeline/expression/parser.rb`, `lib/gitlab/ci/pipeline/expression/statement.rb` (still in `lib/`) |
| Regexp wrapper | `gems/gitlab-utils/lib/gitlab/untrusted_regexp.rb`, `.../untrusted_regexp/ruby_syntax.rb` (not in the sparse checkout; read via `git show`) |
| RE2 binding | `re2` gem 2.29.0 (`Gemfile.lock:2009`) |

### 2.2 Lexer

**Scan loop.** `Lexer#tokenize` (`lexer.rb:51-71`):
1. `@scanner.skip(/\s+/)`. Ruby `\s` is `[ \t\r\n\f\v]`, which includes `\v`; a `\v` separator was verified to work [harness].
2. Try each lexeme in `LEXEMES` order (`lexer.rb:12-28`); the **first lexeme whose anchored `scan` matches wins**. This is not longest-match.
3. If no lexeme matches: `Lexer::SyntaxError 'Unknown lexeme found!'` (`:66`).
4. More than `MAX_TOKENS = 100` tokens raises `'Too many tokens!'` (`:34,70`). The check is off by one, so **99 tokens is OK and 100 raises** [harness].

**Lexeme order and patterns** (each scanned with `StringScanner#scan`, so anchored at the current position):

| # | Lexeme | PATTERN | Type | Builds / evaluates to |
|---|--------|---------|------|-----------------------|
| 1 | ParenthesisOpen | `\(` | `:parenthesis_open` | |
| 2 | ParenthesisClose | `\)` | `:parenthesis_close` | |
| 3 | Input | `/\$\[\[\s*inputs\.(?<name>[\w-]+)\s*\]\]/` (`input.rb:9`) | value | `variables[:inputs].fetch(name, nil)` (`input.rb:15-21`) |
| 4 | Variable | `/\$(?<name>\w+)/` (`variable.rb:9`) | value | `variables.with_indifferent_access.fetch(name, nil)` (`variable.rb:11-17`) |
| 5 | String | `/(?:"(?<string>.*?)")\|(?:'(?<string>.*?)')/` (`string.rb:9`) | value | the literal; **no escapes** |
| 6 | Pattern | `%r{^\/(([^\/]\|\\/)+[^\\]\|[^\/\\])\/[ismU]*}` (`pattern.rb:9`) | value | `UntrustedRegexp` |
| 7 | Null | `/null/` (`null.rb:9`) | value | `nil` |
| 8 | Boolean | `/\b(?:true\|false)\b/` (`boolean.rb:9`) | value | `true` / `false` |
| 9 | Equals | `/==/` | binary | |
| 10 | Matches | `/=~/` | binary | |
| 11 | NotEquals | `/!=/` | binary | |
| 12 | NotMatches | `/\!~/` | binary | |
| 13 | And | `/&&/` | binary | |
| 14 | Or | `/\|\|/` | binary | |
| 15 | Not | `/!/` (`not.rb:9`) | unary | `!operand.present?` (`not.rb:19-21`); introduced in 18.11 (`doc/ci/jobs/job_rules.md`) |

Lexer consequences [harness unless noted]:
- **Variables.** `${VAR}` is **not** supported ("Unknown lexeme found!"). `$1A` lexes as variable `1A`. `$A-B` fails because `-` is unknown.
- **Strings** have no escape sequences. `"a\"b"` is lexed as `"a\"` followed by garbage, which fails. A double-quoted string may contain `'` and vice versa. There are no numeric literals (`123` fails).
- **`null` has no word boundary.** `nullx` lexes as `null` then `x`, which fails. A variable named `$nullable` is fine because Variable comes earlier in the order.
- `!=` / `!~` are tried before `!`, so `!$A` is Not and `$A!=$B` is NotEquals.
- `==`, `=~` and the other operators need no surrounding whitespace (`$A=="a"` works).
- The `Input` lexeme `$[[ inputs.NAME ]]` is used by `spec:inputs` rules. `Statement#input_names` collects the input names (`statement.rb:38-58`). It is read from the `:inputs` key of the variables hash, not from CI variables.

### 2.3 Parser (shunting-yard → RPN → tree)

The parser is `lib/gitlab/ci/pipeline/expression/parser.rb:56-80`. Precedence comes from each lexeme's `self.precedence`; lower binds tighter:

| Operator | Precedence |
|----------|-----------|
| `!` | 1 |
| `==` `!=` `=~` `!~` | 10 |
| `&&` | 11 |
| `\|\|` | 12 |
| `)` | 900 |
| `(` | 901 |

`Base.consume?(top)` is `top && precedence >= top.precedence` (`lexeme/base.rb:31-33`). All binary operators are left-associative. `!` binds tighter than comparisons, as in Ruby.

Algorithm (`parser.rb:56-80`):
- A value goes to output.
- A binary operator pops while `consume?`, then pushes itself.
- `(` and unary operators are pushed with no popping.
- `)` pops while `consume?` (everything except `(`). Then `'Unmatched parenthesis'` is raised if the stack is empty; otherwise the `(` is popped.
- At the end, the remaining operators are appended.

Tree building (`parser.rb:15-45`):
- Values are pushed.
- A unary operator pops 1 operand; a binary operator pops right, then left.
- A leftover `(` raises `"Unprocessable token found in parse tree: parenthesis_open"`.
- More than one result raises `'Unreachable nodes in parse tree'`; none raises `'Empty parse tree'`.
- Operand checks: `OperatorError 'Invalid left operand'` / `'Invalid right operand'` (`logical_operator.rb:17-20`), and `'Invalid operand'` for unary.
- An empty or whitespace-only statement raises `StatementError` (`statement.rb:16`).

Effective grammar, approximately. The real parser is more permissive (see quirks below):

```
expr     := or
or       := and ( "||" and )*
and      := cmp ( "&&" cmp )*
cmp      := unary ( ("=="|"!="|"=~"|"!~") unary )*      # chains left-assoc: a == b == c
unary    := "!" unary | primary
primary  := "(" expr ")" | VARIABLE | INPUT | STRING | PATTERN | "null" | "true" | "false"
```

Quirks a faithful port must reproduce [harness]:
- **RPN acceptance is looser than infix.** These are all *valid*:
  - `$A "a" ==` evaluates to true;
  - `== $A "a"` evaluates to true;
  - `$A !` is valid.
  - The parser only checks the stack discipline, not token adjacency, so `Statement#valid?` accepts them and config validation passes them.
- Comparison chaining works: `$A == "a" == true` is `($A == "a") == true`, which is true.
- `!$A == "b"` is `(!present?($A)) == "b"`, which becomes `"false" == "b"` (boolean↔string coercion), i.e. false. `!$E == true` is true.
- `$A == "a" || $B == "x" && $E` is true (`&&` binds tighter). `($A == "a" || $B == "x") && $E` gives `""`, which is falsy.
- Error-message samples: `!` gives "Invalid operand"; `(` and `($A` give "Unprocessable token found in parse tree: parenthesis_open"; `$A)` gives "Unmatched parenthesis"; `$A $B` gives "Unreachable nodes in parse tree".

### 2.4 Evaluation semantics

Values are Ruby `nil`, `String`, `true`/`false`, or `UntrustedRegexp`. Variable values are always strings, or nil when undefined.

| Construct | Semantics | Source |
|-----------|-----------|--------|
| `$VAR` | `variables.fetch(name, nil)`. Undefined is `nil`. **The value is the raw, unexpanded string** (see §3.3). | `variable.rb:11-17`; `context/base.rb:21-25` |
| `a == b` | Ruby `==`, but if one side is boolean and the other a String, both become strings first (`true` → `"true"`). `nil == nil` is true; `"" == nil` is false. | `equals.rb:11-16`; `logical_operator.rb:35-57` |
| `a != b` | Negation of the above. | `not_equals.rb` |
| `a =~ b` | If `b` is falsy (nil), the result is **false**. If `b` is a String: when it matches `RubySyntax` and compiles, it becomes a regexp; **otherwise it falls back to a literal substring test `b.include?(a.to_s)`** (note the argument order: *right contains left*). A regexp tests `regexp.match?(a.to_s)`, a partial match, with nil coming out as `""`. | `matches.rb:11-25`; `pattern.rb:33-44` |
| `a !~ b` | Mirror of `=~`. If `b` is nil the result is **true**. | `not_matches.rb:11-25` |
| `a && b` | Ruby `&&`: returns `a` if `a` is nil or false, else `b`. `""` is truthy here. | `and.rb:11-13` |
| `a \|\| b` | Ruby `\|\|`. | `or.rb:11-13` |
| `!a` | `!a.present?`. Uses ActiveSupport blank semantics. | `not.rb:19-21` |
| Statement result | `truthful?` is `evaluate.present?`, and **any `ExpressionError` becomes false**. | `statement.rb:25-29` |
| Validation | `valid?` evaluates with `{}` variables and rescues `ExpressionError`. | `statement.rb:31-36` |

ActiveSupport `present?`:
- `nil`, `false`, `""` and whitespace-only strings are blank. The whitespace test is `/\A[[:space:]]*\z/` (Unicode-aware).
- `UntrustedRegexp` is present, so `if: /a/` is true [harness].

Consequences [harness]:
- `$E && "x"` (E="") gives `"x"`, which is truthy, because `""` is Ruby-truthy inside `&&`.
- `$E || "x"` gives `""`, which is **false** at the end.
- `$WS` (spaces) is falsy. `!$WS` is true. `$WS && "x"` is true.
- Docs mention the `&&` caveat (`doc/ci/jobs/job_rules.md:392-575`).
- `$U == null` is true. `$E == null` is false. `$A != null` is true.
- `$T == true` (T="true") is true. `$A == "true"` with A=true (boolean) is also true.
- `$REF == "$A"` (REF="$A") is **true**: there is no expansion.
- `$UNDEF =~ /^$/` is true (nil becomes `""`).
- `$X =~ $BADPAT` (BADPAT="/a(/") is **false**, through the substring fallback `"/a(/".include?("abcde")`. `"a(" =~ $BADPAT` is **true**.
- `"bcd" =~ $X` (X="abcde") is true (substring). `$X =~ "/^ab/"` is true: a string *literal* in regexp syntax is compiled.
- **Multi-line RubySyntax quirk.** `RubySyntax::PATTERN = %r{^/(?<regexp>.*)/(?<flags>[ismU]*)$}` uses Ruby line anchors (`ruby_syntax.rb:9`). A variable value like `"junk\n/^ab/"` therefore matches its *second line*, and `$X =~ $ML` is true.
- Non-ExpressionError crashes:
  - `$A =~ true` raises `NoMethodError` (`true.gsub` in `Pattern#initialize`).
  - `/a/ == "a"` raises `NoMethodError` (`UntrustedRegexp#==` calls `other.source`).
  - These are not rescued by `truthful?` or `valid?`. In pipeline creation they would surface as `"Undefined error (<correlation id>)"` from `Config::Process` (`config/process.rb:33-41`), because Entry validation runs inside YamlProcessor. [harness for the raise; end-to-end path UNCERTAIN]

### 2.5 Regex literals and `UntrustedRegexp`

Literal form: `/body/flags`, with flags from `[ismU]*`.

Lexing (`pattern.rb:9`):
- The body is either `([^/]|\\/)+[^\\]` or a single char `[^/\\]`. A body cannot end with a backslash.
- The body cannot contain an unescaped `/`. Exception: the `([^/]|\\/)+` alternation backtracks, so `/a//` lexes with body `a/` [harness].
- `Pattern#initialize` replaces `\/` with `/` (`pattern.rb:11-15`).
- The whole thing is re-parsed by `RubySyntax.fabricate!` (`ruby_syntax.rb:29-36`): `PATTERN = %r{^/(?<regexp>.*)/(?<flags>[ismU]*)$}`, greedy `.*`, Ruby line anchors.
- Flags are applied by **prepending `(?flags)`** to the body (`ruby_syntax.rb:38-42`).
- The result is `UntrustedRegexp.new(body, multiline: false)`, i.e. `RE2::Regexp.new(pattern, log_errors: false)` with default RE2 options (`untrusted_regexp.rb:25-32`).
- Errors: an RE2 compile error raises `RegexpError(regexp.error)`. In the Pattern lexeme this becomes `Lexer::SyntaxError 'Invalid regular expression!'` at **parse-tree build** (`pattern.rb:14`), so `valid?` fails and config validation reports "Invalid expression syntax".
- `RubySyntax` errors: `'Pattern is not string!'` and `'Invalid regular expression!'` (`ruby_syntax.rb:30,33`).
- Compiled regexps are cached per request: `SafeRequestStore` key `"…#unsafe_regexp:#{value}"` (`pattern/regular_expression.rb:18-22`).

Matching:
- `UntrustedRegexp#match?` returns false for nil.
- Otherwise it is `scan_regexp.match?(text)`. `scan_regexp` wraps the source as `"(#{source})"` when there are no capture groups (`untrusted_regexp.rb:77-83,118-124`). This is an **unanchored partial match**.

RE2 semantics:
- `^`/`$` are **text** anchors unless `(?m)` is set. This is unlike Ruby, where they are always line anchors. So `"x\na" =~ /^a$/` is false and `/^a$/m` is true [harness].
- `s` makes `.` match `\n`. `U` swaps greedy and lazy. `i` is case-insensitive.
- `x` is not accepted by the lexer ("Unknown lexeme found!") [harness].
- RE2 rejects lookaround and backreferences: `/(?=a)/` is invalid [harness].
- RE2 rejects repeat counts over 1000: `/a{1001}/` is invalid [harness].
- Named groups `(?<n>a)` and `(?P<n>a)` are OK. `\x61`, `\pL` and `\Q..\E` are OK [harness for the first three].
- `.` matches one UTF-8 code point: `"ä" =~ /^.$/` is true [harness].

Where regex-like strings appear outside `if:`:
- **only/except refs** use `RubySyntax.fabricate` (non-raising), and only for branch or tag pipelines (`policy/refs.rb:36-47`).
- `rules:changes:regexp` and `rules:exists:regexp` use **Ruby Onigmo, not RE2**. See §3.3.4.

### 2.6 When expression errors are detected

| Phase | What happens |
|-------|--------------|
| Config time (Entry validation) | `ExpressionValidator` → `Statement.new(value).valid?` with *empty* variables (`lib/gitlab/config/entry/validators.rb:486-491`). This catches every lexer and parser error and every invalid regex *literal*. Message: `'Invalid expression syntax'`, e.g. `'jobs:build:rules:rule if invalid expression syntax'` (`spec/lib/gitlab/ci/config_spec.rb:446`) [test]. Applies to `rules:if`, `workflow:rules:if`, `include:rules:if` and `only/except:variables` [UNCERTAIN for the last; it uses the same `ExpressionValidator` per `entry/policy.rb`]. |
| Runtime | Regexes held in *variables* are never validated. They take the substring fallback, which is silent. `truthful?` swallows any remaining `ExpressionError` and returns false. Only non-ExpressionError exceptions escape. |
| Runtime clause errors | `Rules::Rule::Clause::ParseError` from `changes`/`exists` (invalid compare_to, inaccessible project, regexp errors) is caught in `Rules#evaluate` (`rules.rb:49-50`). |

---

## 3. Rules evaluation

### 3.1 Algorithm (`lib/gitlab/ci/build/rules.rb`, `rules/rule.rb`, `rules/rule/clause.rb`)

```
evaluate(pipeline, context):
  rule_list nil            -> Result(when: default_when)                         # rules.rb:34-35
  first rule r with all clauses satisfied (YAML key order, all? short-circuit)
                           -> Result(when: r.when || default_when, start_in, allow_failure,
                                     variables, needs, auto_cancel, interruptible) # :36-45
  none matched             -> Result(when: 'never')                              # :46-47
  Clause::ParseError e     -> Result(when: 'never', errors: [e.message])         # :49-50
pass? := when != 'never'                                                         # :23-25
```

Clause fabrication and matching:
- `Rule#initialize` walks the rule hash in **insertion (YAML) order**. Keys for which `Clause.fabricate(type, value)` returns a clause become clauses; everything else becomes attributes (`rule.rb:13-24`).
- `Clause.fabricate` does `"…Clause::#{type.to_s.camelize}".safe_constantize` (`clause.rb:84-86`). Only `If`, `Changes` and `Exists` exist.
- `matches?` is `clauses.all?`. **A rule with no clauses (e.g. `- when: manual`) always matches.**
- **Clause order affects cost and errors.** `if` before `changes` short-circuits, so a broken `compare_to` behind a false `if` is never raised.

`default_when`:
- Jobs: the job-level `when`, else `'on_success'` (seed passes `default_when: attributes[:when]`, from YamlProcessor's `job[:when] || 'on_success'`) [code; exact line in `seed/build.rb` initialize].
- Workflow: `'always'`.
- Include: `'always'` when there are no rules (`config/external/rules.rb`).

### 3.2 Allowed rule keys and `when` values (config validation)

| Context | Keys | `when` values | Source |
|---------|------|---------------|--------|
| job `rules` | `if changes exists when start_in allow_failure variables needs interruptible` | `on_success on_failure always never manual delayed` | `lib/gitlab/ci/config/entry/processable.rb:64-65` |
| `workflow:rules` | `if changes exists when start_in allow_failure variables needs auto_cancel` (the code comment says start_in/allow_failure/needs "should not be allowed") | `always never` | `entry/workflow.rb:22-29` |
| `include:rules` | `if exists when changes` | `never always` | `entry/include/rules/rule.rb:13-14` |

Further config-time constraints:
- `start_in` requires `when: delayed` and is capped at 1 week (`entry/rules/rule.rb:39-41`).
- `rules:variables` and `workflow:rules:variables` values must be scalars ("must be a string" for complex values) (`entry/variable.rb:59-68`).
- Job and root variables accept the hash form:
  - jobs: `value`, `expand` (`processable.rb:70`);
  - root: `value description expand options` (`root.rb:53`).
  - `expand: false` becomes `raw: true` (`variable.rb:82-86`).
- `Entry::Rules` validates `presence: true` and `type: Array` (`entry/rules.rb:10-13`). So **`rules: []` is a config error** ("can't be blank"; exact composed text UNCERTAIN). An empty list at seed level gives `'never'` [test, seed build_spec].

### 3.3 Clauses

#### 3.3.1 `if` (`rules/rule/clause/if.rb`)

`Statement.new(expression, context.variables_hash).truthful?`.

**`variables_hash` is the *unexpanded* collection** (`context/base.rb:21-25` → `variables.to_lazy_hash`). With `REF: "$A"`, `$REF == "a"` is false [harness].
- Duplicate keys resolve to the last one appended (`Collection#[]` is `all(key).last`, `collection.rb:89-91`).
- Contrast: `changes`/`exists` paths, `compare_to`, `project` and `ref` use `variables_hash_expanded` (`context/base.rb:27-42`).

#### 3.3.2 `changes` (`rules/rule/clause/changes.rb`)

- The config form `changes: [..]` is normalised to `{paths: [...]}`. Also accepted: `compare_to` and `regexp`, with `paths`/`regexp` mutually exclusive (`entry/rules/rule/changes.rb`).
- **compare_to.** Expanded with `ExpandVariables.expand_existing(…, variables_hash_expanded)`, then `pipeline.project.commit(compare_to)`. If that is nil: `ParseError 'rules:changes:compare_to is not a valid ref'` (`changes.rb:122-130`).
- **Changed path source** (`changes.rb:112-120`):
  - with compare_to: `pipeline.modified_paths_since(sha)`, which is `diff_stats(merge_base(compare_to_sha, pipeline.sha), pipeline.sha).paths` (`app/models/ci/pipeline.rb:1821-1825`);
  - otherwise `pipeline.changed_paths&.map(&:path)` (`pipeline.rb:1836-1846`):
    - MR pipeline: `merge_request.changed_paths`;
    - `branch_updated?`: the push's changed paths between before_sha and sha;
    - external PR: its diff;
    - **else nil**.
  - `Gitlab::Git::Push#branch_updated?` requires a branch ref that was neither created nor deleted, so **new-branch pushes, tags, schedules, API, web and trigger pipelines give nil**.
- **Results:**
  - nil paths give **true**, which is documented: changes is always true for non-push/non-MR pipelines;
  - an empty path list gives false;
  - empty globs give false (`:21-27`).
- **Glob match** (`:65-71`):
  - globs are expanded and uniq'd;
  - `File.fnmatch?(glob, path, FNM_PATHNAME | FNM_DOTMATCH | FNM_EXTGLOB)`, where EXTGLOB means `{a,b}` braces;
  - true if any path matches any glob.
  - **Fail-open:** `paths.size * globs.size > 50_000` returns true (`:11,35-47`).
- Results are cached per (project, sha, compare_sha, sorted globs) in `SafeRequestStore` (`:49-63`).
- `only/except:changes` (`policy/changes.rb:12-20`):
  - uses `pipeline.modified_paths`, which is diff-display limited (`pipeline.rb:1809-1819`);
  - nil gives true;
  - same fnmatch flags;
  - **no variable expansion and no comparison limit**.

#### 3.3.3 `exists` (`rules/rule/clause/exists.rb`)

- Config form: `exists: [..]` or `{paths, regexp, project, ref}`. `ref` requires `project`. `paths` is limited to 50 entries: `"has too many entries (maximum %{count})"`. The simple include-rules form disables that limit (`entry/rules/rule/exists.rb`).
- No globs: false (`:27`).
- If `project` is given, `change_context` (`:183-194`) expands the project path and requires `:read_code`. Errors:
  - `"rules:exists:project `#{path}` not found or access denied"` (`:204-207`);
  - `"rules:exists:ref `#{ref}` is not a valid ref in project `#{full_path}`"` (`:220-224`).
  - Masked variable values are masked in these messages (`:229-237`).
  - Without `ref`, the project's default HEAD commit is used (`:213-218`).
- Globs are expanded with `expand_existing` over expanded variables (`:77-81,239-241`).
- **File listing** (`:31-34,83-98`):
  - if *every* glob is top-level (no `/` and no `**`): `repository.tree(sha).blobs`, i.e. **top-level files only, never directories**;
  - otherwise `repository.ls_files(sha)`, i.e. all *files* recursively (`pipeline.rb:1848-1858`; `config/external/context.rb:78-88`).
- **Three glob classes** (`:100-181`):
  - *exact* (no `* ? [ {`): binary search over the sorted path list, so the match is literal. A trailing `/` means "any path with this prefix", i.e. directory exists.
  - *extension* (`**/*.ext`, where the remainder starts with `.` and has no `/` or metacharacters): `path.end_with?(".ext")`.
  - *pattern*: `File.fnmatch?` with `PATHNAME|DOTMATCH|EXTGLOB`. **Fail-open** when `paths.size * pattern_globs.size > 50_000` (`:130-145`).
- Note: exact-class literalness differs from fnmatch for backslash escapes. `a\b` as an exact glob is literal, while fnmatch would treat `\b` as `b`. This is an edge case.

#### 3.3.4 `changes:regexp` / `exists:regexp` (`rules/rule/clause.rb:18-82`, `rules/rule/clause/regexp_matcher.rb`)

These use **Ruby `Regexp` (Onigmo), not RE2** (`doc/ci/yaml/_index.md:5576-5630`). Guards:
- Config-time max length 255. Config error: `"regexp is invalid: …"`.
- Compile-time rejections:
  - subroutine calls: `'uses a subroutine call (\g), which is not allowed'`;
  - repeats over 1000: `"repeats N times, over the 1000 limit: /pat/"`;
  - compiled size over 1 MiB: `"compiles to N bytes, over the 1048576 byte limit"`.
- Runtime limits: 50 ms per path and a 2 s total budget. Runtime ParseErrors:
  - `"rules:changes:regexp is too long (maximum is 255 characters after variable expansion)"`;
  - `"…:regexp exceeded the time budget (2s) while evaluating paths"`;
  - `"…:regexp timed out (over 0.05s on a single path)"`;
  - `"…:regexp is invalid: …"`.
- More than 50,000 paths fails open to true.
- `exists:regexp` always uses the full `ls_files` (`exists.rb:44-54`).

#### 3.3.5 Rule attributes

These come from the matched rule only. Unset keys fall back to job values via `compact` (§1.3).
- `variables`: rule variables override job variables (`seed/build.rb:258-267`).
- `needs`: replaces the job's needs; only `needs[:job]` is used (`rules.rb:12-18`).
- `interruptible`, `allow_failure`, `start_in`: as described in §1.3.
- `auto_cancel`: workflow rules only (`populate_metadata.rb:54-63`).

### 3.4 only/except (`lib/gitlab/ci/build/policy/*.rb`)

Default `only`:
- `DEFAULT_ONLY = { refs: %w[branches tags] }` (`entry/policy.rb:14`).
- It is applied to a job *unless*:
  - the job has `rules`; or
  - the root has `workflow:rules`; or
  - the **project setting `ci_skip_branch_pipelines_for_mrs?`** is on (beta in 19.2; `entry/processable.rb:91-106`, `app/models/project.rb:3416`, `db/structure.sql:29912`, `doc/ci/pipelines/settings.md:90+`).
- `Policy#value` deep-merges the default *into* the user's `only` (`entry/policy.rb:65-67`). **`only: variables: [...]` therefore implicitly keeps `refs: [branches, tags]`.**
- Warning: a job whose last rule is when-only, with no `workflow:rules`, triggers a duplicate-pipeline warning (`processable.rb:113-124`).

Evaluation:
- `all_of_only?` requires every spec key (refs, variables, changes, kubernetes) to be satisfied.
- `none_of_except?` requires none of the except spec keys to be satisfied (`policy/specification.rb`, `seed/build.rb:66-81`).

Policy specs:

| Spec | Semantics |
|------|-----------|
| refs | Any pattern matches (`policy/refs.rb:12-19`). See below. |
| variables | `any?` of `Statement(expr, context.variables_hash).truthful?` (`policy/variables.rb:12-21`) |
| changes | See §3.3.2 (`policy/changes.rb`). |
| kubernetes | `active` → `pipeline.has_kubernetes_active?` (`policy/kubernetes.rb:12-14`) |

refs matching:
- `pattern@path` requires `pipeline.project_full_path == path`.
- Pattern rules, in order (`:29-48`):
  1. `tags` matches if `tag?`;
  2. `branches` matches if `branch?`;
  3. workload sources match everything;
  4. the source name minus `_event`, or its plural, matches (`api`, `pushes`, `merge_requests`, `schedules`, `triggers`, `web`, `external`, `pipelines`, `chat`, …);
  5. otherwise, **for branch or tag pipelines only**, `RubySyntax.fabricate(pattern)` then `match?(ref)`, or else exact `pattern == ref`.
- Regex patterns are therefore never tried for MR pipelines.

### 3.5 Include rules (`lib/gitlab/ci/config/external/rules.rb`, `mapper.rb:35-45`, `mapper/filter.rb`)

- Evaluated at **config time** inside the External processor. Pipeline order: `Normalizer` → `Filter` (rules) → `LocationExpander` → `VariablesExpander`.
- The expression is evaluated against `External::Context#variables_hash` (unexpanded `config_variables` plus inputs). `exists` uses the context's project and sha. `changes` is allowed [UNCERTAIN: changes evaluated against `context.pipeline` if present].
- No rules means `'always'`.
- A ParseError becomes `InvalidIncludeRulesError`, reported as `"include:#{message}"`.
- If every include is filtered, `mark_all_includes_filtered_by_rules!` is called. `Config::Process` then reports `filtered_by_rules` instead of "empty config".

### 3.6 Inputs to rules: server state vs config

| Input | Origin |
|-------|--------|
| Expressions, globs, `compare_to`, `when` and attributes | config |
| Variable values | mixed: config (yaml), project/group/instance settings, pipeline/trigger/schedule input, predefined |
| `changed_paths` / `modified_paths_since` | git plus pipeline source/MR/push data (server) |
| `ls_files`, top-level tree | git at `pipeline.sha` (or another project/ref) |
| Cross-project access | permissions (server) |
| Default `only` removal | project setting (server) |
| `ci_needs_size_limit`, seed timeout, job candidate limits | plan limits / env (server) |
| `protected` ref | protected-branch/tag settings (server); also filters protected variables |

---

## 4. Variables

### 4.1 Three different expansion syntaxes

| Engine | Regexp | Used by |
|--------|--------|---------|
| `Collection::Item::VARIABLES_REGEXP` | `/\$\$\|%%\|\$(?<key>[a-zA-Z_][a-zA-Z0-9_]*+)\|\${\g<key>?}\|%\g<key>%/` (`collection/item.rb:10`) | `Collection#sort_and_expand_all` / `expand_value`, plus dependency detection (`item.rb:50-57`) |
| `ExpandVariables::VARIABLES_REGEXP` | `/\$([a-zA-Z_][a-zA-Z0-9_]*+)\|\${\g<1>}\|%\g<1>%/` (`lib/expand_variables.rb:6`) | `expand` (undefined → `""`) and `expand_existing` (undefined kept): rules `changes`/`exists`/`compare_to`, include locations, tags, `workflow:name`, environment names |
| Expression `Variable` lexeme | `/\$(?<name>\w+)/` | `rules:if` (no `${}`, no `%X%`, a digit may come first) |

Item semantics [harness]:
- `$$` and `%%` are matched and **left verbatim** (not collapsed). For input `$A-${A}-%A%-$$A-%%-$UNDEF-${}-end` with A=a, the result is `a-a-a-$$A-%%--${}-end`.
- `${}` is left alone.
- Undefined variables are **removed** (`keep_undefined: false`).
- `$A_` refers to `A_`, not `A`.

`ExpandVariables` semantics [harness]:
- It has no `$$` escape: `expand('$$A $A')` gives `"$v v"`.
- `expand('x-$A-${A}-%A%-$$A-$UNDEF-end')` gives `"x-1-1-1-$1--end"`; `expand_existing` gives `"x-1-1-1-$1-$UNDEF-end"`.
- An unterminated `${A` stays as is.
- 10 MB size guard (`collection.rb:9,31`). `fail_on_masked` raises `'masked variables cannot be expanded'` (`expand_variables.rb:56-69`).
- A file variable expands to its *content* when `expand_file_refs: true` (`expand_variables.rb:64`).

### 4.2 `Collection#sort_and_expand_all` (`lib/gitlab/ci/variables/collection.rb:127-160`)

Algorithm:
1. `Sort` (TSort) builds a graph. Edges go from an item to **every** item with a referenced key, including all duplicates (`collection/sort.rb:53-58`).
2. Cycles are strongly connected components of size > 1. They give the error `"circular variable reference detected: #{cyclic_vars.join(', ')}"`, e.g. `circular variable reference detected: ["A", "B"]` (`sort.rb:24-31`) [harness].
   - **A self-reference is not a cycle.** `P: "$P:x"` alone gives `":x"`.
   - A self-reference with an earlier duplicate resolves to the earlier value: `P=low`, `P=$P:high` gives `low:high` [harness].
3. Items are appended in tsort order. Each item with dependencies is expanded against the *already appended* items, using last-wins `Collection#[]`. Undefined references are removed.
4. Raw items:
   - `raw?` items have no `depends_on` and are not expanded (`item.rb:50-53`).
   - When referenced, a raw item's value is **inlined as is**: `C: $R`, `R: "r-$A"` (raw) gives `C="r-$A"` [harness].
   - A lazy item has no `depends_on` either (`collection/lazy_item.rb`): its value is kept as written and inlined as is, and closes no cycle.
   - With `expand_raw_refs: false`, the `$R` text is kept instead. That mode is for runner payloads (`collection.rb:186-201`).
5. File variables are inlined as their content (`expand_file_refs: true` default) [harness].
6. Errors:
   - On a cycle error the *original, unexpanded* collection is returned with `errors` set.
   - If the expanded size exceeds 10 MiB: `"expanded variables exceed the limit of 10 MiB at variable `#{key}`"` (`collection.rb:146-154`).
   - Seed reports both as `"#{job}: #{errors}"`.

Surprising ordering effects [harness]:
- Duplicates are reordered: `[P=$P:high, P=low]` comes out as `[P=low, P=low:high]`. **The last value is `low:high` in the expanded hash but `low` in the unexpanded `variables_hash`.** `rules:if` and `changes`/`exists` can therefore see different values for the same key.
- `[A=x, B=$A, A=y$B]` is a **cycle error** (B depends on both A items).
- Order independence: `[B=$A, A=a1, A=a2]` gives `B=a2`.

`Collection#[]` is `all(key).last` (`collection.rb:89-96`). `LazyHash` also gives the last value [harness: `fetch('A')` returns `"2"`].

### 4.3 Sources and precedence

**Seed-time job context** (`Context::Build` → `Builder#scoped_variables_for_pipeline_seed`, `lib/gitlab/ci/variables/builder.rb:62-90`). Items are appended in this order; **later wins**:

1. `predefined_variables_from_job_attr`:
   - `CI_JOB_NAME`, `CI_JOB_NAME_SLUG`, `CI_JOB_GROUP_NAME`, `CI_JOB_STAGE`;
   - `CI_JOB_MANUAL` (if the job-level `when` is manual);
   - `CI_PIPELINE_TRIGGERED` and `CI_TRIGGER_SHORT_TOKEN` if triggered;
   - `CI_NODE_INDEX`/`CI_NODE_TOTAL`;
   - `CI_ENVIRONMENT_NAME/ACTION/TIER/URL`, where the environment name is expanded from attributes (`context/build.rb:41-48`).
2. `project.predefined_variables` (`app/models/project.rb:2834-2935`).
3. `pipeline_variables_builder.predefined_variables` (`lib/gitlab/ci/variables/builder/pipeline.rb`).
4. Kubernetes/deployment variables for the seed environment.
5. **`yaml_variables`**: root (+ workflow-rule vars) merged with job vars, then rule vars (§1.3).
6. `GITLAB_USER_ID/EMAIL/LOGIN/NAME` (`builder.rb:143-151`).
7. `user_defined_variables` (`builder.rb:326-346`):
   - instance → group (env-scoped, inheritance order) → project (env-scoped) secret variables;
   - protected ones only if `protected_ref?`;
   - then `run_variables`: `pipeline.variables` (API/trigger/web/manual pipeline variables), then schedule variables, then job variables.
8. `release_variables`.
9. EE: security / pipeline-execution policy variable overrides (`ee/lib/ee/gitlab/ci/variables/builder.rb`).

So pipeline, trigger and schedule variables override yaml, and yaml overrides predefined. This matches the doc precedence list (`doc/ci/variables/_index.md:513-549`).

**Workload pipelines:** only `predefined_project_variables` plus yaml (`builder.rb:64-75`).

**Workflow-rules context:**
- `Context::Global` → `stub_build.scoped_variables` (the job-time builder, `builder.rb:20-60`) with `CI_JOB_*`/`CI_BUILD_*` removed.
- `yaml_variables` = root variables only. Workflow-rule variables are not yet applied.

**Job-time (runner) only:**
- `predefined_traceparent_variables`;
- runner variables;
- `dependency_variables` (dotenv from `needs`/`dependencies`, after user variables and before run variables);
- persisted variables from `Ci::Build#base_variables`: `CI_JOB_ID`, `CI_JOB_TOKEN`, `CI_JOB_URL`, `CI_PIPELINE_ID`, `CI_PIPELINE_URL`, `CI_JOB_STARTED_AT`, …;
- persisted environment variables.

These are **not available to rules**, as documented in `doc/ci/variables/where_variables_can_be_used.md`.

**Downstream (bridge) pipelines** (`lib/gitlab/ci/variables/downstream/generator.rb`):
- The child's *pipeline variables* are: bridge yaml variables (if `forward:yaml_variables`), dotenv, and the parent's pipeline and schedule variables (if `forward:pipeline_variables`).
- In the child they therefore sit at the "run variables" precedence level.

### 4.4 `config_variables` (config time: `include` locations and `include:rules`)

Defined in `builder.rb:92-101`:
- `project.predefined_variables`;
- `pipeline predefined`;
- `user_defined_variables(options: {}, environment: nil)`, i.e. *non-environment-scoped* (`*` scope) secrets plus run variables.

It excludes:
- yaml variables;
- `GITLAB_USER_*`;
- job predefined variables, **including `CI_PIPELINE_TRIGGERED`**. That contradicts `doc/ci/yaml/includes.md:407-436`, which lists trigger variables as usable in `include` [code vs doc; flag].

It is used by `Ci::Config#build_context` (`lib/gitlab/ci/config.rb:262-290`). Static lint passes an unsaved `Ci::Pipeline.new(source: nil)` (`config.rb:44`), so `CI_PIPELINE_SOURCE` is empty there.

### 4.5 Predefined variables: availability for rules

Pipeline builder (`builder/pipeline.rb`):

| Variable | At rules time |
|----------|---------------|
| `CI_PIPELINE_IID` | `""` until the iid is allocated. **It is `""` in workflow rules** (allocation happens in `Seed`, which comes after) **and in dry run/lint.** It is set in job rules for real pipelines. |
| `CI_PIPELINE_SOURCE` | available |
| `CI_PIPELINE_CREATED_AT` | nil/empty at creation |
| `CI_PIPELINE_NAME` | available |
| `CI_PIPELINE_SCHEDULE_DESCRIPTION` | available for schedules |
| `CI_CONFIG_REF_URI` | available |
| `CI_COMMIT_*` | `CI_COMMIT_BRANCH` only when `branch?`, i.e. not a tag, MR or workload. `CI_COMMIT_TAG`/`CI_COMMIT_TAG_MESSAGE` only for tags. |
| `CI_MERGE_REQUEST_*` | MR pipelines only, including `merge_request.predefined_variables` |
| upstream / external PR | when applicable |
| `CI_OPEN_MERGE_REQUESTS` | branch pipelines |
| `CI_KUBERNETES_ACTIVE`, `CI_DEPLOY_FREEZE`, FIPS | when applicable |

- Project predefined variables come from `project.rb:2834-2935`: `CI_PROJECT_*`, `CI_SERVER_*`, `CI_DEFAULT_BRANCH`, `CI_REGISTRY*`, `CI_PAGES_*`, …
- The docs' availability column (Pre-pipeline / Pipeline / Job-only) is in `doc/ci/variables/predefined_variables.md`. Pre-pipeline variables are the ones usable in `include` (§4.4).

### 4.6 `expand` flag

- `expand: false` in YAML becomes `raw: true` on the variable (`entry/variable.rb:82-86`).
- Raw variables are not expanded server-side and are inlined verbatim when referenced (§4.2).
- `rules:if` never expands anything, so raw and non-raw look identical there.

---

## 5. Proposed offline evaluation context (explicit inputs)

```yaml
EvaluationContext:
  pipeline:
    source: push|web|api|trigger|schedule|merge_request_event|external_pull_request_event|pipeline|parent_pipeline|chat|webide|ondemand_dast_scan|security_orchestration_policy|...  # CI_PIPELINE_SOURCE + refs policy
    ref: "main"                 # short ref
    ref_type: branch|tag|merge_request|workload     # drives branch?/tag?, CI_COMMIT_BRANCH/TAG presence, refs regex eligibility
    sha: "<40hex>"
    before_sha: "<40hex>|0000…"   # 0000 => new branch => branch_updated? false
    push: { created: bool, deleted: bool }          # Gitlab::Git::Push#branch_updated?
    protected_ref: bool         # filters protected secret variables
    iid: null|int               # null => CI_PIPELINE_IID "" (policy: workflow phase always null)
    created_at: null
    name: null
    trigger: { present: bool, short_token: str }    # CI_PIPELINE_TRIGGERED (job phase only)
    schedule: { description: str, variables: [Var] }
    mode: create|dry_run|lint_static                # dry_run => source push, no MR, iid ""
  project:
    full_path, id, default_branch, visibility, namespace..., predefined: {CI_PROJECT_*: ...}
    settings: { ci_skip_branch_pipelines_for_mrs: bool }     # default-only removal
    has_kubernetes_active: bool
    deploy_freeze_active: bool
  server: { CI_SERVER_*: ..., fips: bool }
  merge_request:                # null unless ref_type == merge_request
    iid, source_branch, target_branch, source_project_path, event_type (detached|merged_result|merge_train),
    labels, draft, title, diff_base_sha, approved, …  # → CI_MERGE_REQUEST_* (+ Skip checks title for [ci skip])
  external_pull_request: null|{...}
  user: { id, email, login, name }                  # GITLAB_USER_*
  commit: { message, title, description, author, timestamp, tag_message? }   # CI_COMMIT_*, Skip step
  variables:                    # every item: {key, value, masked, protected, raw, file, environment_scope?, source}
    instance: [Var]
    group: [Var]                # already ordered by group hierarchy
    project: [Var]
    pipeline: [Var]             # API/web/trigger/manual-run variables
    inputs: {name: value}       # spec:inputs and $[[ inputs.x ]] in rules
  environments:                 # for CI_ENVIRONMENT_TIER/URL fallbacks & env-scoped variables
    - { name, tier, external_url }
  git:                          # pluggable resolvers; record every call for explanation
    changed_paths: null|[path]  # MR/push/ext-PR diff; null => changes == true
    resolve_ref(project, ref) -> sha|null
    diff_since(compare_sha, sha) -> [path]           # diff_stats(merge_base(compare, sha), sha)
    ls_files(project, sha) -> [path sorted]
    top_level_blobs(project, sha) -> [path]
    can_read_code(user, project) -> bool
  limits: { ci_needs_size_limit: 50, max_tokens: 100, glob_comparisons: 50000,
            seed_timeout_s: 900, job_candidates: ... }
  flags: {}                     # feature flags that alter behaviour, if any
```

Notes:
- Environment-scoped variables need the *expanded environment name* of each job. That name comes from config plus variables (`context/build.rb:41-48`), so the resolution is recursive.
- EE policy pipelines (PEP/SEP) need their own configs and variable overrides. Model them as an optional extra input or declare them out of scope.

---

## 6. Implications for a Go reimplementation

### 6.1 Deterministic offline, given the context above

**Fully deterministic:**
- Lexing, parsing and evaluation of `if` expressions.
- `only/except:refs/variables/kubernetes`.
- Default-only injection.
- `when`/`allow_failure`/`start_in`/`needs`/`interruptible`/`variables` resolution.
- Variable layering, sort and expansion.
- Workflow rules, and include rules (minus fetching).
- The seed needs checks.
- Stage-emptiness and parse-failure-job logic.
- `workflow:name` and `auto_cancel` merging.

**Deterministic only given git oracles:**
- `changes` (changed path list, `compare_to` resolution and merge-base diff).
- `exists` (`ls_files` / top-level tree, cross-project access).
- With *no* oracle, the tool must say "unknown" rather than guess. GitLab's own "nil → true" rule applies only when the source genuinely has no diff (tag, schedule, API, new branch).

**Not reproducible offline:**
- `Validate::External` (HTTP).
- Rate and plan limits beyond the configured values.
- EE policy injection.
- Timing-based limits: the 2 s/50 ms regexp budget and the seed timeout.
- iid allocation (model it as a policy).

### 6.2 RE2 (`Gitlab::UntrustedRegexp`) versus Go `regexp`

Go's `regexp/syntax` is an RE2 dialect, so most patterns behave identically. Required adaptations:

1. **Literal syntax.**
   - Lex `/body/flags` with the exact `pattern.rb:9` regex.
   - Unescape `\/`.
   - Re-validate with the RubySyntax form `^/(.*)/([ismU]*)$`. Inside the lexer the input is single-line, so no anchor issue arises there.
   - Prepend `(?flags)` and compile.
   - `i`, `m`, `s` and `U` are all supported by Go (`(?U)` swaps greediness in both RE2 and Go).
   - Reject `x` and any other flag at the lexer level.
2. **Regex held in a variable** (`$X =~ $PAT`):
   - Emulate Ruby's **line-anchored** `^/(?<regexp>.*)/(?<flags>[ismU]*)$`. `(?<regexp>.*)` is greedy within a single line, and the match can occur on *any* line of a multi-line value. In Go, use `(?m)^/(.*)/([ismU]*)$` with `FindStringSubmatch`; this takes the first matching line, as Ruby `String#match` does.
   - On a non-match or compile error, **fall back to `strings.Contains(right, left)`**.
   - A nil right side gives false (`!~` gives true).
   - A non-string right side (boolean, regexp) is a crash in Ruby. Treat it as an evaluation error and flag it in the explanation rather than silently mimicking.
3. **Anchors.** RE2 and Go agree that `^`/`$` are text anchors without `(?m)`. Users coming from Ruby expect line anchors, which is worth a lint hint.
4. **Named groups.** `(?<name>…)` needs Go ≥ 1.22. `(?P<name>…)` works everywhere.
5. **Repeat limit 1000.** Same in Go (`syntax.ErrInvalidRepeatSize`).
   - RE2's default `max_mem` (8 MiB program budget) may reject huge patterns that Go accepts, and Go has its own size limits ("expression too large"). The sets differ at the margins [UNCERTAIN]; treat them as equivalent and note it.
6. **Escapes and classes.**
   - `\C` (any byte) is accepted by RE2 and **rejected by Go**.
   - `\pN`, `\p{Greek}`, `\Q…\E`, `[[:alpha:]]`, `\x{…}`, `\z` and `\A` exist in both.
   - Go `\s` is `[\t\n\f\r ]`. **RE2's `\s` is the same** (Perl class without `\v`), so this is consistent. This is unrelated to the lexer's whitespace rule (Ruby `\s` includes `\v`).
   - `\b` in both is ASCII word boundary.
7. **UTF-8.** RE2 in UTF-8 mode and Go both iterate code points. Invalid UTF-8 in variable values: Go decodes each bad byte as U+FFFD (width 1), while RE2's behaviour differs subtly [UNCERTAIN]. Values come from YAML or the API and are almost always valid UTF-8.
8. **Error text.** RE2 compile errors never reach users in `rules:if` (only "Invalid expression syntax"), so Go's error strings can differ freely. Keep the exact GitLab error strings for lexer and parser errors (§2.3).

**Onigmo surfaces** (`changes:regexp`, `exists:regexp`, and `only/except` *are* RE2, so they are not in this list):
- Go cannot reproduce these exactly. Options:
  - `github.com/dlclark/regexp2`: .NET flavour, close to Onigmo for lookaround and backrefs, but different `\h`, `\R`, possessive and `(?<name>)` semantics in places;
  - cgo Onigmo bindings.
- Ruby defaults to line anchors and `(?m)` means dotall (different from RE2's `(?m)`!).
- Recommendation: regexp2 with a translation layer for `(?m)` → `(?s)` and `^`/`$` → line mode, marking results as "approximate". Also port the guards: `\g` rejection, 1000-repeat check, length 255, and the 50k fail-open.

### 6.3 Other porting hazards

- **`present?`.** Blank means nil, false, `""`, or a string matching `\A[[:space:]]*\z`. Ruby `[[:space:]]` on a Unicode string matches Unicode White_Space characters; Go's `unicode.IsSpace` covers the Latin-1 and White_Space set and is close enough [UNCERTAIN on U+180E and U+200B edge cases]. `&&` and `||` must use Ruby truthiness (nil/false only), **not** `present?`.
- **Value model.** A sum type: Nil, Str, Bool, Regexp. `==` coerces only Bool↔Str. Regexp equality against a non-regexp crashes in Ruby; report it as an error.
- **Parser.** Port the shunting-yard implementation literally, including:
  - acceptance of prefix/postfix RPN forms (`$A "a" ==`);
  - the exact error strings and their *order of detection*;
  - the 99-token effective limit;
  - lexeme *priority order*, which is not longest-match (`null` before `true`/`false`, `!=` before `!`).
  - A "nicer" Pratt parser would reject configs that GitLab accepts.
- **Whitespace in the lexer.** Ruby `\s` is `[ \t\n\v\f\r]`; include `\v`. `\w` in Variable/Input is ASCII `[A-Za-z0-9_]`.
- **`File.fnmatch` with `FNM_PATHNAME|FNM_DOTMATCH|FNM_EXTGLOB`.** Go's `path.Match` lacks `**` and braces. `doublestar` differs on dotfiles and `**` edge cases. Write a dedicated port of Ruby's `fnmatch` (`dir.c` `fnmatch_helper`/`fnmatch`):
  - `**/` matches zero or more directories only when followed by `/`;
  - `*` does not cross `/`;
  - with DOTMATCH, leading dots *are* matched;
  - `{a,b}` brace expansion happens first (EXTGLOB);
  - backslash escapes;
  - `[!…]`/`[^…]` classes;
  - case-sensitive.
  - Port Ruby's `spec/ruby/core/file/fnmatch_spec.rb` as tests.
- **`exists` fast paths.**
  - Exact globs: binary search over a *sorted* path list, so ordering must be byte-wise like Ruby `String#<=>`.
  - Trailing-`/` directory semantics.
  - Extension globs use `end_with?`.
  - Top-level-only listing must exclude directories.
- **Expansion regexes.** Go has no `\g<key>` or possessive `*+`. Hand-write three scanners (Item, ExpandVariables, expression lexer) with the exact token classes:
  - names are `[a-zA-Z_][a-zA-Z0-9_]*` (no leading digit) in expansion but `\w+` in expressions;
  - `$$`/`%%` are preserved by Item but not by ExpandVariables;
  - an empty `${}` is kept;
  - undefined references are removed (`expand`, Item) or kept (`expand_existing`).
- **TSort.** Reproduce Ruby `TSort#each_strongly_connected_component` ordering (Tarjan, iterating nodes in collection order, children in reference order then duplicate order):
  - the resulting append order determines which duplicate "wins" in the expanded view (§4.2);
  - an SCC of size 1 with a self-loop is *not* a cycle.
- **Two views of variables.** `variables_hash` (raw, last-wins in original order) for `if` and `only:variables`. `variables_hash_expanded` (tsort order, last-wins) for `changes`, `exists`, `compare_to`, `project` and `ref`.
- **Ordered maps.** Rule clause order is YAML key order. The YAML layer must preserve mapping order, which this project's node-level YAML already does.

### 6.4 Explanation data to record per step

**Workflow.**
- Whether `workflow:rules` exist.
- For each rule: index, each clause result in YAML order, and the short-circuit point.
- The matched rule index, or "none → never", or "parse error swallowed → never". Show the swallowed message even though GitLab hides it.
- Resulting `when`, variables (with overrides) and `auto_cancel`.

**Default only.**
- Whether `DEFAULT_ONLY` was injected or removed, and why: job rules, workflow rules, or the project setting.

**Per job.**
- Mode: rules, only/except, or default.
- For rules:
  - per-rule, per-clause results;
  - for `if`: the AST, the value of every variable read, and the operator results, including "substring fallback used" and "regex compiled from variable".
  - for `changes`: the path source (MR diff / push diff / compare_to (sha, merge base) / nil → true), the expanded globs, the first matching (glob, path), and any fail-open hit (comparisons > 50,000).
  - for `exists`: project@sha, listing mode (top-level / ls_files), glob class (exact / extension / pattern), the first match, and any fail-open hit.
  - the matched rule and the resulting attributes, as a diff against job-level values (`when`, `allow_failure` including exit_codes clearing, `start_in`, `needs` replacement, `interruptible`, variables).
- For only/except: each spec key with its result; for refs, which pattern and how it matched (keyword / source / regex / exact / @path).

**Variables.**
- For every key consulted, the full layer stack: each source (predefined-project, predefined-pipeline, predefined-job, k8s, yaml-root, workflow-rule, job, rule, GITLAB_USER, instance/group/project secret with scope/protected, pipeline/trigger/schedule/manual, release, EE policy) with its value and whether it was shadowed.
- Raw vs expanded value, and the expansion trace (which references resolved, which were removed as undefined).
- Masked values are redacted in the explanation.

**Seed.**
- Inclusion decision.
- Needs checks: missing, optional-skipped, over limit, need-on-parse-failure.
- Variable expansion errors (cycle, size).
- Stage emptiness and rules-parse-failure job creation.
- The final empty-pipeline reason (`filtered_by_rules` vs `filtered_by_workflow_rules`) with GitLab's verbatim message.

**Include rules** (config time). Per include, the same clause trace, plus whether all includes were filtered.

**Assumptions.** Every oracle answer used (git listing, diff, ref resolution, permission) and every context default assumed (iid empty, mode dry_run, …), so the explanation states what it depended on.

---

## 7. Open questions / uncertainty

1. **`rules:needs` at seed.** The replacements bypass `needs_errors` (`seed/build.rb:19`). What happens downstream for a missing rule-needed job (processing failure vs silent drop) is not traced. [UNCERTAIN]
2. **dry_run and `changes`.** Lint `dry_run` with source `push` but no push data probably yields `changed_paths == nil`, so `changes` is true. Not verified end-to-end.
3. **`only:variables` validation.** Assumed to use the same `ExpressionValidator` (not re-read).
4. **`$A =~ true` end-to-end.** The `NoMethodError` was verified at Statement level; that it ends as "Undefined error (…)" during pipeline creation (or a 500 in static lint) is inferred.
5. **RE2 `max_mem` vs Go size limits, and invalid UTF-8 matching.** Edge cases not tested.
6. **`config_variables` vs docs.** The `CI_PIPELINE_TRIGGERED` discrepancy rests on code reading. The include docs may describe a different code path (e.g. trigger pipeline variables passed as pipeline variables).
7. **Exact composed message for `rules: []`.** Derived from `presence: true`; the text was not run.
8. **EE.** PEP/SEP variable overrides and policy job injection were only skimmed. Out of scope for rule semantics, but they affect final job lists in dry_run.
