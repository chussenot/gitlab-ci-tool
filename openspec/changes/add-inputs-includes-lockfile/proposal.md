# Proposal: inputs, the remaining include forms and the lockfile

## Why

Slices 1–3 compose and validate configurations made of local files. Everything that reaches
outside them is a `TOOL` diagnostic and an incomplete result (exit 2): a `spec:` header and
`$[[ inputs.x ]]` interpolation, `include:inputs`, `spec:include`, `include:rules`, variables in
include locations, and the `template`, `project`, `remote`, `component` and `artifact` include
forms. On the corpus at the slice-1 exit, 17 of GitLab's own templates are unsupported only
because they include another template and one because it declares `spec:` inputs; real
configurations use `project:` and `component:` includes routinely. Slice 4 closes these at
O1–O3 ([implementation-plan.md §4](../../../docs/explanation/implementation-plan.md#4-later-slices))
without giving up the offline rule of [ADR-0005](../../../docs/explanation/decisions/0005-explicit-external-resolution.md):
nothing is fetched during analysis; a `lock` command resolves external sources explicitly and
a lockfile pins them.

The behaviour stated here was read from the Ruby at the pin (19.7.0-ee, `e550935b1397`,
`lib/` only) and from the research notes; a requirement counts as met only through recorded
cases. Where the research notes (written against 19.8.0-pre) and the pin differ, the pin wins
(design D1).

## What Changes

- **Interpolation** (`internal/interp`): header detection and the `spec:` schema; input
  declarations (`type`, `default`, `options`, `regex`, `description`, `rules`) and their
  validation; input values from `include:inputs`, pipeline inputs and defaults, typed and
  coerced as `Ci::Inputs` does; `$[[ ]]` blocks in keys and values, with type preservation,
  rendering inside strings with Ruby's `to_s`/`inspect`, array splicing; access expressions;
  the five functions of the pin (`truncate`, `expand_vars`, `posix_escape`, `split`,
  `default`); limits; error selection and messages; `interpolate` and `input-default`
  derivations. The slice-1 `TOOL` for headers goes.
- **`include:inputs` and `spec:include`**: per-include inputs, pipeline inputs on the
  synthetic wrapper include, header-level includes of input definitions with their own
  matcher, merge rule and duplicate check.
- **`include:rules` and variables in locations**: the rules entry, `if` (through a subset of
  `internal/expr`), `exists` (Ruby `File.fnmatch`), `changes`, the filter's "all filtered"
  rule, skipped edges in the include graph; `$VAR` expansion in locations with GitLab's two
  expanders and masking. Their server-side facts come from an explicit `--context` file.
- **External include forms**: `template:` from a bundle vendored at the pin; `project:`,
  `remote:` and `component:` from the lockfile only; `artifact:` reproduced as GitLab's error
  outside a child pipeline; the nested context of each type; `include:integrity` checked on
  locked bytes; `includes` metadata for every type.
- **Lockfile and sources**: `.gitlab-ci-tool.lock` (format specified field by field,
  [ADR-0014](../../../docs/explanation/decisions/0014-lockfile-format.md), proposed) with a
  content-addressed store; what `check` reports when an entry is missing, mismatched or stale;
  the `lock` command with `--allow-network`, `--offline` and the `http`, `gitlab` and
  `gitrepo` sources; `check --locked`.
- **`diff`**: semantic diff of two composed configurations, of two files or two git revisions
  read through the `gitrepo` source, job by job with the provenance of each changed value.
- **Unchanged and still `TOOL`**: expression constructs `internal/expr` does not yet
  implement, `rules:changes:compare_to`, child-pipeline analysis (where `artifact:` is
  valid), the behaviour behind feature flags that are off at the pin when turned on
  (`ci_inputs_default_interpolation`, `ci_limit_interpolated_config_size`,
  `ci_limit_spec_inputs_count`, `ci_validate_spec_input_rules`), and EE-only behaviour with no
  recording. Nothing is approximated.

## Capabilities

### New Capabilities

- `interpolation`: the `spec:` header, input declarations and values, `$[[ ]]` blocks,
  functions, limits, errors and derivations.
- `include-inputs`: `include:inputs`, pipeline inputs and `spec:include`.
- `include-rules`: `include:rules`, the expression subset it needs, and variables in include
  locations.
- `external-includes`: `template`, `project`, `remote`, `component` and `artifact`, their
  nested contexts and metadata.
- `lockfile`: the lockfile format, the store, offline resolution, `check` and `lock`.
- `evaluation-context`: the `--context` file and the facts slice 4 reads from it.
- `semantic-diff`: the `diff` command.

### Modified Capabilities

- `local-includes`: wildcards, built in slice 1 but specified as unsupported, are specified;
  the requirement listing unsupported include forms is removed and replaced by what slice 4
  leaves out and a requirement that every include form of the pin is processed.
- `cli`: `diff` and `lock` stop being not implemented; the global flags gain `--context`,
  `--locked`, `--offline` and the `lock` flags; the `includes` requirement is replaced by two
  that show each edge's source and skipped or unfollowed edges.
- `diagnostics`: the `TOOL` requirement, whose example was a `spec:` header, is replaced by one
  that also sends unreadable sources, unlocked external includes among them, to `SRC`.

The unarchived changes `add-entry-validation` and `add-remaining-keywords-normalize` modify
other requirements of `cli`; archive them first.

## Impact

- New packages: `internal/interp` (L2), `internal/expr` and `internal/vars` (L1),
  `internal/rules` (L2, include context only in this slice), each listed in
  `internal/archtest`. `internal/rubycompat` gains `inspect` (`gct-jjk`) and `fnmatch`.
- `internal/source` gains `lock`, `templates`, `gitrepo`, `http` and `gitlab` resolvers and
  the `Request` fields of the other kinds (its doc comment already reserves them);
  `internal/include` gains the mapper's filter, expanders and the five file types;
  `internal/evalctx` gains the context file.
- `internal/cli`: `lock`, `diff`, `--context`, `--locked`, `--offline`, `--allow-network`,
  `--allow-private-network`, `--token-env`; `internal/explain` gains the diff.
- `internal/diag` registers `INP` codes and more `SRC` and `INC` codes; the diagnostics page is
  regenerated. `docs/upstream-map.yaml` gains one line per ported file.
- The template bundle (`lib/gitlab/ci/templates/` at the pin, MIT, nothing from `ee/`) is
  vendored with its upstream path and commit.
- No runtime dependency is added: JSON, HTTP, SHA-256 and RE2 (`regexp`) are in the standard
  library. ADR-0014 (lockfile format) is drafted as `proposed` and needs the owner's
  acceptance before `gct-b79` starts.
