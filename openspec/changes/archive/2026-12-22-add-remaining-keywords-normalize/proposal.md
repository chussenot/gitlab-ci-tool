# Proposal: remaining keywords, normalisation and Result#builds

## Why

Slice 2 reproduces GitLab up to `Config#jobs` (observation point O2) for the core keywords,
and runs the five stage-8 checks those keywords need. Every other keyword is reported as not
checked, and no job is ever compared as GitLab builds it: on the corpus at the slice-2 exit,
1 044 of 1 487 cases pass only at O2 (`stages` and `jobs` not compared) and 345 are not
implemented. Slice 3 closes the entry tree, adds stage 7 (`Config::Normalizer`: `parallel`
and `parallel:matrix`) and the stage-8 checks of the new keywords, and compares
`Result#builds`, so a case passes at O3 and `not_compared` is empty
([implementation-plan.md §4](../../../../docs/explanation/implementation-plan.md#4-later-slices)).

The main risks are exact message parity for keys GitLab validates with `json_schemer`, and the
EE keywords, whose behaviour may only be taken from the oracle's output. The CE behaviour stated
here was read from the Ruby at the pin (19.7.0-ee, `e550935b1397`, `lib/` only); a requirement
counts as met only through recorded cases.

## What Changes

What remains was established from the code and the corpus, not from the plan alone:

- **Evidence.** `internal/entry/keyword` declares every job key of the pin; those below are
  declared `Unsupported` (`keyword.other`), skipped (`JSONSchema`) or absent. Running the slice-2
  tool over the 345 not-implemented cases attributes them to these `TOOL` diagnostics (a case can
  have several): `rules:if` 100 and `only`/`except:variables` 21 (expressions, slice 5),
  `parallel` 44, `trigger` 37, `image`/`services` `docker`/`kubernetes` (JSON schema) 37,
  `release` 25, `pages` 19, `include:template` 17 (slice 4), `run` (JSON schema) 16, `hooks` 8,
  `spec:` header 7 (slice 4), `id_tokens` 7, `publish` 6, job `inputs` 6, `coverage` 5,
  root `include` entry 1. The entry files of `lib/gitlab/ci/config/entry/` with no port at the
  pin are `coverage`, `hooks`, `id_token`, `pages`, `publish`, `release` (+ `assets`, `links`,
  `link`), `trigger` (+ `forward`), `includes`, `include` (+ `rules`, `rules/rule`,
  `concerns/base_include(s)`), `job_input`, `base_input` and `product/` (`parallel`, `matrix`,
  `variables`, `matrix_value`).
- The remaining CE entries: `release`, `pages`, `publish`, `coverage`, `hooks`, `id_tokens`,
  job `inputs` (structure), `trigger` with `forward` and the `Includes`/`Include` entries it
  shares with the root `include:`, and `parallel` (`parallel: N`, `parallel:matrix`, a need's
  `parallel`).
- The EE entries `secrets` (and its providers), `identity` and `dast_configuration`, specified
  from EE oracle recordings only.
- The keys GitLab checks against a JSON schema (`run`, `image`/`services` `docker` and
  `kubernetes`, `environment:kubernetes:managed_resources` and `:dashboard`): their observable
  behaviour, checked by a port of `json_schemer` 2.4.0 over the vendored schema files
  (ADR-0012, decided by `gct-zu8`).
- Stage 7, normalisation: jobs expanded per `parallel` instance and matrix row, generated names
  and order, `needs` and `dependencies` rewritten, matrix interpolation in `needs`, the
  normaliser's joined error, and a `matrix-expand` derivation naming the row.
- The stage-8 checks of slice-3 keywords: `trigger:include` jobs, `pages:publish`, the need
  name length after expansion, needs and dependencies on expanded jobs, EE `identity`.
- O3: the tool builds `Result#builds` (the oracle's `jobs`), the runner compares `stages` and
  `jobs`, `dump --stage normalized` works, and every entry class of the pin is either
  implemented or explicitly unsupported in the matrix.
- Three slice-2 leftovers: uncertain errors no longer mixed into `errors` of
  `check --format gitlab` (`gct-auo.16`); `explain`/`trace` show the in-place rewrite of a job's
  own `retry`, `allow_failure`, `image` and `reports` (`gct-auo.17`); not-implemented cases are
  tagged with the feature that blocks them (`gct-auo.20`).
- Unchanged and still `TOOL`: CI expressions (`rules:if`, `only`/`except:variables`,
  `include:rules:if`), Onigmo regexps, `include:` forms other than `local`, `spec:` headers and
  interpolation, the input typing behind job `inputs` defaults, the normaliser's needs-size
  limit and matrix value aliases (both behind flags that are off by default). Nothing is
  approximated.

## Capabilities

### New Capabilities

- `entry-job-options`: `release`, `pages`, `publish`, `coverage`, `hooks`, `id_tokens` and job
  `inputs`.
- `entry-trigger`: `trigger`, `trigger:forward`, and the `Includes`/`Include` entries.
- `entry-parallel`: `parallel`, `parallel:matrix` and a need's `parallel`, at stage 6.
- `entry-ee`: `secrets` and its providers, `identity`, `dast_configuration`, from EE recordings.
- `schema-validated-keys`: what the tool reports for the JSON-schema keys.
- `normalization`: stage 7, its errors, its derivations and `dump --stage normalized`.
- `builds-parity`: `Result#builds`, the O3 comparison and the entry-class inventory.

### Modified Capabilities

None in `openspec/specs/`. The capabilities `logical-validation`, `entry-stage` and
`entry-parity` belong to the unarchived change `add-entry-validation`; this change adds
requirements to them (ADDED only) and supersedes two of their statements: `dump --stage
normalized` stops being a usage error (`entry-stage`), and `stages` and `jobs` stop counting as
not implemented (`entry-parity`). Archive `add-entry-validation` first.

## Impact

- `internal/entry/keyword` gains the entries; new package `internal/normalize` (L2);
  `internal/logic` gains checks and reads normalised jobs; `internal/engine` runs stage 7 and
  builds `Result#builds`; `internal/cli` (`dump --stage normalized`, `check --format gitlab`,
  `explain`, `trace`); `internal/compat` compares `stages` and `jobs`.
- `internal/diag` registers `NRM` codes and more `KEY`/`LOG` codes; the diagnostics page is
  regenerated. `tools/compatgen/features.txt` splits `keyword.other` into per-keyword ids.
- `tools/oracle`: EE recordings (`gct-1xd`), the `identity` crash (`gct-t3a.1`).
- `docs/upstream-map.yaml` gains one line per ported file, gem files included. No runtime
  dependency is added (ADR-0012).
