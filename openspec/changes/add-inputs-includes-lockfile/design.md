# Design: inputs, the remaining include forms and the lockfile

## Context

See proposal.md for the motivation. The stages and packages are fixed in
[architecture.md](../../../docs/explanation/architecture.md) (§3: interpolation runs inside
stage 1 for each file, before that file's own `include:` list is expanded; §4: `interp`,
`include`, `rules` at L2, `expr` and `vars` at L1; §6: `INP`, `SRC`, `INC` codes; §7: `lock`,
`diff` and the global flags). The derivations `interpolate` and `input-default` already exist
in [provenance.md §3](../../../docs/explanation/provenance.md). The offline rule is
[ADR-0005](../../../docs/explanation/decisions/0005-explicit-external-resolution.md); the
lockfile format is [ADR-0014](../../../docs/explanation/decisions/0014-lockfile-format.md)
(accepted 2026-12-18). Earlier changes are built on and not restated: certainty and the
two views (ADR-0006), first-error selection of includes (`local-includes`), the CI Lint format.

Evidence: [research/yaml-and-interpolation.md §C](../../../docs/explanation/research/yaml-and-interpolation.md),
[research/includes.md](../../../docs/explanation/research/includes.md) (§2 mapper, §3 file
types, §4 rules and inputs, §6 components, §7 `spec:include`, §10 offline resolvability),
[research/rules-expressions-variables.md](../../../docs/explanation/research/rules-expressions-variables.md)
(§2 expressions, §3.5 include rules, §4.4 `config_variables`). Ruby read at the pin:
`lib/gitlab/ci/config/yaml/{loader,result}.rb`, `lib/gitlab/ci/config/header/*`,
`lib/gitlab/ci/config/interpolation/**`, `lib/ci/inputs/*`,
`lib/gitlab/ci/config/external/**`, `lib/gitlab/template/**`.

Constraints:

- Pin 19.7.0-ee (`e550935b1397`). CE behaviour is read in `lib/` and `app/`; nothing from
  `doc/` or `ee/` is copied. EE behaviour (template categories, project and component access
  rules) is taken from the EE oracle's recorded output only.
- The GitLab view is byte-exact; what the tool does not reproduce is a `TOOL` diagnostic and
  an incomplete result (ADR-0006).
- No network during analysis (ADR-0005). No new runtime dependency.
- Feature flags come from the `gitlabversion.Profile` at their upstream defaults:
  `ci_spec_include_own_context` on; `ci_inputs_default_interpolation`,
  `ci_limit_interpolated_config_size`, `ci_limit_spec_inputs_count`,
  `ci_validate_spec_input_rules` off.

## Goals / Non-Goals

**Goals:**

- Every `header.*`, `inputs.*`, `interp.*`, `spec.include` and `include.*` feature id of
  `tools/compatgen/features.txt` passes at O1–O3 or is a listed known difference.
- External includes resolve from a committed lockfile with the network disabled.
- `lock` is explicit and deterministic; `diff` reviews changes to shared templates.

**Non-Goals:**

- The full expression language, variable precedence and job rules: slice 5. Slice 4 builds
  `expr` and `vars` only as far as `include:rules:if` and input `rules:if` need.
- Child-pipeline analysis, where `artifact:` includes are valid.
- `rules:changes:compare_to` (needs the git history of the pipeline): `TOOL`.
- The behaviour of flags that are off at the pin, when turned on: `TOOL`.
- Bundled components (`Ci::Catalog::BundledResource`): no recording exists; `TOOL` if met.

## Decisions

### D1. Scope is the code at the pin, not the research notes

The research notes cite `0f651619c804` (19.8.0-pre). Where they differ from the pin the pin
wins, and the differences found while writing this change are recorded here so no port
follows the notes: the pin has **no** `slugify` interpolation function (the functions are
`truncate`, `expand_vars`, `posix_escape`, `split`, `default`, `functions_stack.rb:18-24`),
and the `spec` header accepts `inputs`, `include`, `component` and `description`
(`header/spec.rb:11-12`). A port reads the file at the pin first (`rules.md`) and lists it in
`docs/upstream-map.yaml`.

### D2. Interpolation is per file, inside stage 1, and keeps two origins

`Yaml::Loader#load` interpolates one file with its own inputs before the file's own
`include:` list is expanded (`loader.rb:19-35`, `external/file/base.rb:151-158`), so
`internal/interp` runs in `loaded`, called by `internal/include` per document, and
`include:` entries may themselves contain `$[[ inputs.x ]]`. An interpolated value gets an
`interpolate` derivation whose inputs are the template site (the `parse` of the string that
held the block) then the input value's own derivation (the `parse` at the include site, the
`input-default` of the header, or an external origin for pipeline inputs from `--context`).
A value inside a string is a composite: the derivation lists every inserted input in order.
A spliced array item keeps the derivation of its input element. No new operation is needed,
so the provenance model is unchanged (no ADR).

### D3. Ruby formatting comes from `rubycompat/inspect`, at the profile's Ruby version

Inside a string, a non-string value is rendered with Ruby's `to_s` (`Array#to_s` is
`inspect`); Ruby 3.4 changed `Hash#inspect` (`{"k" => 1}` against 3.3's `{"k"=>1}`).
[ADR-0011](../../../docs/explanation/decisions/0011-ruby-version-is-a-profile-setting.md) makes
the Ruby version a profile setting (3.3.14 by default), so `internal/interp` calls
`rubycompat/inspect` (`gct-jjk`) with the profile's version; the table test of `gct-jjk` is
recorded from both versions.

### D4. Input typing reuses the YAML 1.1 constructor and ports `Ci::Inputs` coercion

Values given by `include:inputs` are already typed by the includer's YAML (Psych 1.1:
`1.10` is a Float, `on` is `true`); the tool uses the value tree `yamlx` built, with its
`coerce` derivation. Values that `Ci::Inputs::BaseInput` coerces (`Gitlab::Json.parse(value.to_s)`,
falling back to the value) go through Ruby `to_s` (D3) and a JSON parse with
`Gitlab::Json`'s acceptance; a case where they differ from `encoding/json` is a recorded
known difference or a `TOOL`, never a guess.

### D5. Expressions: a subset of `internal/expr`, `TOOL` outside it

`include:rules:if` and input `rules:if` use `Gitlab::Ci::Pipeline::Expression::Statement`.
`gct-nxr` ports the lexer, parser and evaluator with Ruby truthiness and RE2 regexps
(`regexp` in Go is RE2), far enough for the recorded include and input cases. A lexeme or
construct the port does not implement gives a `TOOL` naming it, and the include is neither
kept nor dropped: the analysis stops being complete at that point. The full language is
slice 5.

### D6. Server-side facts come from an explicit context file

Variables (for locations, `rules:if` and `expand_vars`), pipeline inputs, `server_fqdn` and
changed paths come from `--context FILE` (`evaluation-context` spec), never from the
environment. Without a context, the variable collection is empty and changed paths are
unknown; GitLab's own rules then apply (an unknown variable expands to `""` in locations and
is `nil` in expressions; `changes` is true with no diff information). Each variable read but
not set is listed in one `info` diagnostic of the extended view, as ADR-0005 decision 3
requires. The result stays complete: it is complete *for the context given*, which is an
input like the configuration. Pipeline inputs from the context travel on the synthetic wrapper
include, so they apply in `pipeline` mode only; in `lint` mode the root file gets none, as the
CI Lint API passes none. Alternative rejected: reporting every unset variable as
incomplete, which would make `check` exit 2 on nearly every configuration with
`include:rules`.

### D7. Local wildcards keep GitLab's regexp translation; `File.fnmatch` is for rules

The task and bead `gct-80f` name `File.fnmatch` for include wildcards, but the code at the
pin does not use it there: a `local:` wildcard is translated to an anchored RE2 regexp by
`Repository#search_files_by_wildcard_path` (`app/models/repository.rb`) and run by Gitaly,
which slice 1 already ports (`internal/include/wildcard.go`, nine `include.local.wildcard`
cases replay). `File.fnmatch?(glob, path, FNM_PATHNAME | FNM_DOTMATCH | FNM_EXTGLOB)` is what
`rules:exists` and `rules:changes` use (`lib/gitlab/ci/build/rules/rule/clause/exists.rb:159`).
So `rubycompat/fnmatch` is ported for rules, and the `local-includes` spec gains the wildcard
requirement slice 1 built. `gct-80f` keeps its acceptance (an fnmatch table recorded from Ruby,
wildcard fixtures pass); `gct-jde` uses its fnmatch.

### D8. The lockfile pins requests, not edges (ADR-0014, accepted)

ADR-0014 refines ADR-0005 decision 2: one entry per external request after variable
expansion, keyed canonically; content in `.gitlab-ci-tool/store/sha256/<hex>`; GitLab-visible
failures recorded as outcomes so `check` reproduces their messages offline; transient
failures never locked; timestamps excluded from comparisons. The `lockfile` spec gives every
field. Alternative rejected in the ADR: a per-edge record, which renumbers on every unrelated
edit and duplicates what the analysis recomputes.

### D9. A missing, mismatched or stale lock entry is never a GitLab error

D1 of the exit codes stands: 1 only for a certain GitLab-view error. A request with no entry,
or whose store object is missing or does not match its digest, is a `SRC` error of the
extended view, the include is not followed, and the result is incomplete (exit 2); what
follows it in GitLab's order is uncertain. A stale entry (lockfile pinned to another GitLab
version or another context digest, or a template whose bundle digest changed) is a `SRC`
warning and is still used; with `--locked` it is a `SRC` error and the entry is not used
(exit 2). A recorded failure outcome *is* a GitLab error (GitLab reports it), certain, exit 1.
A malformed lockfile or an unknown `lockfile_version` is a usage error (exit 3): the tool
cannot read one of its own inputs.

### D10. Only `lock` may use the network, and only when asked

The `http` and `gitlab` sources exist only behind `lock --allow-network`. `check`, `dump`,
`includes`, `explain`, `trace`, `where-used` and `diff` never construct them (tested with a
transport that fails the test on any call). `--offline` states the default explicitly and is a
usage error together with `--allow-network`. The `http` source refuses a redirect to another
host and any address in a loopback, private, link-local or unspecified range unless
`--allow-private-network` is given, caps a body at `max_yaml_size_bytes`, and sends no
credentials. The `gitlab` source reads a token from the environment variable named by
`--token-env` (default `GITLAB_TOKEN`) and never writes it anywhere. `/security-review` of the
`http` source is part of `gct-b79`.

### D11. Templates come from a bundle vendored at the pin

`lib/gitlab/ci/templates/` at the pin (134 files, MIT, outside `ee/`) is vendored with its
upstream path and commit, embedded in the binary, and looked up as
`Gitlab::Template::Finders::GlobalTemplateFinder#find` does (category directories, the
`SAST` → `Security` special case, path traversal refused, excluded patterns). The EE
edition changes the categories and exclusions (`ee/lib/ee/gitlab/template/gitlab_ci_yml_template.rb`,
named, not read); the EE lookup is taken from recordings: a template name whose lookup
differs between editions and has no recording is a `TOOL`. A test asserts the bundle's commit
equals the pin.

### D12. Component resolution follows the code at the pin, behind the lock

`lock` resolves a component address as the pin's code does (catalog version, then release
tag, then any ref, `lib/gitlab/ci/components/instance_path.rb`), through the `gitlab`
source, and records the address as written and the project, SHA, file path, version and
reference it resolved to. `check` never resolves: it reads the entry. The requirement is
written so it holds for the expected decision of `gct-3i4` ("follow the code at the pin");
if the owner decides otherwise, only `lock` and the `resolved` fields change (see Open
Questions).

### D13. `diff` compares composed trees and follows the exit codes of both sides

`diff A B` composes both sides as `check` does (same root, context and flags; each side reads
the lockfile of its own revision with `--rev`) and compares them at stage `composed`, job by
job, with the top-level keys that are not jobs (`stages`, `workflow`, `variables`, `default`,
`include` when it survives) as a global section. Its exit code is the worse of the two sides
under D1 (1 over 2 over 0); whether the sides differ is in the output (`"changed": true|false`
in JSON), not in the exit code, so 1 keeps its single meaning. Alternative rejected: `diff(1)`
semantics (1 = differ), which would collide with "certain error".

## Risks / Trade-offs

- [Component resolution is undecided (`gct-3i4`)] → requirements depend only on the lock
  entry's fields; `gct-t5o` is blocked by `gct-3i4` in beads.
- [Remote content is mutable and GitLab caches it per URL] → the lock pins bytes; `cache:`
  has no effect offline and is reported as an `info` diagnostic, not emulated.
- [`Gitlab::Json` and `encoding/json` differ on edge inputs (NaN, big numbers)] → D4: known
  difference or `TOOL`.
- [The component `FetchService` is not in the oracle's checkout (`app/services/` is
  partial)] → component cases are recorded with the oracle's stubbed service from the lock
  entry, and messages that only the service produces are taken from recordings.
- [The lockfile adds a committed store directory] → accepted (ADR-0014); `lock` prunes
  objects no entry references.
- [Expression coverage decides how many `include:rules` cases complete] → D5: `TOOL` outside
  the subset; slice 5 completes it.

## Migration Plan

Archive `add-entry-validation` and `add-remaining-keywords-normalize` first; this change
modifies other requirements of `cli`. Repositories with no external include see no change
other than headers and interpolation now being processed. No user data to migrate; the
lockfile is new.

## Open Questions

- **Component version resolution (owner, bead `gct-3i4`).** Expected: follow the code at the
  pin (D12). The alternatives in the bead (follow the documentation; refuse partial versions
  and `~latest` and require a full version or SHA in the lockfile) would change only `lock`'s
  resolution and what it refuses; the `lockfile` and `external-includes` requirements hold
  for all three.
  Answered on 2026-12-18: the owner accepted following the code at the pin
  ([ADR-0013](../../../docs/explanation/decisions/0013-component-version-resolution.md), option A).
- **ADR-0014 acceptance (owner).** The lockfile format, the separate store and keying by
  request were accepted by the owner on 2026-12-18.
- **Context file scope.** Slice 5 extends the `--context` schema (`simulate`); its versioning
  rule is set here (unknown field is a usage error, `schema` names the version). Whether the
  schema warrants its own ADR is left to slice 5.
