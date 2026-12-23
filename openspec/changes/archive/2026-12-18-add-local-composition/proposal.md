# Proposal: local composition with provenance, end to end

## Why

GitLab's first observable result is `merged_yaml`: the configuration after YAML loading,
includes, `extends`, `!reference` and edge stages (observation point O1). Slice 1 makes the
tool produce exactly that result, or exactly GitLab's first fatal error, for configurations
made of local files, and explain every value in it. It crosses every layer (I/O boundary,
parser, composition, provenance, diagnostics, CLI, oracle), so data-model mistakes show up
while they are cheap, and it delivers the project's differentiator, cross-file provenance,
before the long tail of keyword validation
([implementation-plan.md §3](../../../../docs/explanation/implementation-plan.md#3-slice-1-local-composition-with-provenance-end-to-end)).

The scope is exactly implementation-plan.md §3.1. Anything outside it produces a `TOOL`
diagnostic and an incomplete result; it is never approximated.

## What Changes

- Loading a document the way GitLab does: `MultiDocYaml` split, Psych YAML 1.1 scalars,
  anchors, merge keys, duplicate and typed keys, symbolisation, `!reference` construction,
  size and depth limits, Psych-format errors.
- `include:local` in string, hash and array form, nested, with GitLab's merge order, the
  `include:` deletion rule, the 150-include and total-size limits, lint and pipeline modes.
- `extends` and `!reference` in full; `.pre`/`.post` edge stages.
- A provenance model: every value carries a derivation back to source positions through
  the operations `parse`, `coerce`, `alias`, `yaml-merge`, `duplicate-key`,
  `include-merge`, `override`, `extends`, `reference`, `inject`.
- Diagnostics with stable codes, a GitLab view and an extended view, `Certain` marking and
  recovery after a fatal error.
- Commands `dump`, `includes`, `explain`, `trace`, `check`; `version` reports the pinned
  GitLab. `check` exits 2 in this slice for a configuration without fatal errors, because
  keyword validation (stage 6) does not exist yet.
- **BREAKING** for the harness binary: a usage error exits 3, not 2, so that 2 can mean
  "incomplete" for every command (architecture.md §7).

## Capabilities

### New Capabilities

- `yaml-loading`: turning one document's bytes into a value tree as GitLab's loader does,
  with its errors and limits.
- `local-includes`: resolving `include:local`, nesting, merge order, limits and modes.
- `extends`: resolving `extends:` bases.
- `reference-tags`: resolving `!reference` tags.
- `edge-stages`: injecting `.pre` and `.post` into `stages:`.
- `provenance`: positions, documents, include edges and derivations carried by every value,
  and their invariants.
- `diagnostics`: the diagnostic model, codes, the two views, `Certain`, recovery and
  unsupported-feature reporting.
- `cli`: the commands, global flags, output formats, determinism and exit codes.

### Modified Capabilities

None: `openspec/specs/` is empty. The compatibility harness it is measured with is specified
in the change `add-compat-harness`.

## Impact

- New packages under `internal/`: `prov`, `tree`, `diag`, `gitlabversion`, `evalctx`,
  `yamlx` (with a vendored `yamlx/libyaml`, MIT), `source`, `include`, `extends`,
  `reference`, `edgestages`, `engine`, `render`, `explain`, `cli`.
- `cmd/gitlab-ci-tool` gains the commands; `docs/reference/cli.md` and a first tutorial are
  rewritten; a generated reference page of diagnostic codes is added.
- `NOTICE` gains the libyaml and go-yaml notices; `docs/upstream-map.yaml` maps each ported
  file. No new module dependency.
- About 300 new compatibility cases under `testdata/compat/{yaml,include,extends,reference,stages,templates}`.
