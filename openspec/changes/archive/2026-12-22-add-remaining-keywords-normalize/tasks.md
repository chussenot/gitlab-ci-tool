# Tasks

Each numbered group is one bead; the bead id is in the heading. Groups 5, 13 and 14 are slice-2
leftovers (children of `gct-auo`) carried into this change; every other group is a child of the
Slice 3 epic (`gct-t3a`). Groups are in dependency order. `tasks.md` is right about scope, beads about
status ([agent-workflow.md](../../../../docs/explanation/agent-workflow.md)). "Cases pass" means
against tier-1 recordings at 19.7.0-ee, at O3 once group 11 lands. Every ported Ruby file gets
an `// Upstream:` header and a line in `docs/upstream-map.yaml`; nothing from `doc/` or `ee/`
is copied.

## 1. Specify the slice (gct-35r)

- [x] 1.1 Write proposal, design and the ten capability specs of this change from the code, the corpus and the Ruby at the pin; verify `openspec validate add-remaining-keywords-normalize --strict` passes
- [x] 1.2 Map every task group to a bead of `gct-t3a` (or a named slice-2 leftover); verify no group lacks a bead id

## 2. Record EE keywords with the EE oracle (gct-1xd)

- [x] 2.1 Boot the tier-1 oracle with EE code loaded and record one `secrets:` case; verify its stamp says `edition: ee`
- [x] 2.2 Write the rule for what may be read and committed from `ee/` (nothing copied, behaviour from output only) in testing.md §3; verify it agrees with decision `gct-czm` and the `entry-ee` spec

## 3. Fix the oracle crash on identity (gct-t3a.1)

- [x] 3.1 Make the oracle record `identity: google_cloud` instead of raising `NameError` on `Gitlab::Settings` (through `Gitlab::Saas.enabled?`); verify an `identity` case records its errors with `edition: ee`

## 4. Record slice-3 fixtures (gct-d74)

- [x] 4.1 Add valid and invalid cases for each keyword of the `entry-job-options`, `entry-trigger`, `entry-parallel` and `schema-validated-keys` specs, hand-written or mined from `spec/` and `lib/`; verify each feature id has both
- [x] 4.2 Add hand-written cases for every scenario of the `normalization` and `logical-validation` specs (numbered and matrix expansion, needs and dependencies rewriting, matrix interpolation, the joined normaliser error, need name length, `trigger:include` jobs, `pages:publish`, shared needs lists, cycles through generated names) and a 200-instance matrix; verify `jobs` (`Result#builds`) is recorded for every valid case
- [x] 4.3 Record the EE cases of the `entry-ee` spec with the oracle of group 2; verify their stamps and that no input comes from `ee/` or `doc/`

## 5. Tag blocked cases by feature (gct-auo.20)

- [x] 5.1 Split `keyword.other` in `tools/compatgen/features.txt` into the per-keyword ids of the `entry-parity` spec and retag the cases; verify `mise run compat-matrix-check` passes
- [x] 5.2 Add a check that every `TOOL` diagnostic the tool reports on a case names a feature the case declares, run in `mise run check`; verify it fails on a case declaring `keyword.core.image` that hits the `image:docker` schema

## 6. Decide how JSON-schema keys are checked (gct-zu8)

- [x] 6.1 Record `json_schemer` messages for every schema key and compare at least two Go libraries and a hand port of the schemas on them; verify the comparison table is in the ADR
- [x] 6.2 Write the ADR in `docs/explanation/decisions/` with the person's decision (ADR-0012, option 1: a port of `json_schemer` over the vendored schemas, for every key); verify it is listed in the index

## 7. Implement the remaining entries (gct-d4r)

- [x] 7.1 Port `Release` (with `Assets`, `Links`), `Pages`, `Publish`, `Coverage`, `Hooks`, `IdToken`, `JobInput`/`BaseInput` (structure; typing `TOOL`), and the `release` in-place rewrite of `merged`; verify the `entry-job-options` scenarios and that the slice-2 `release:assets` mask is gone
- [x] 7.2 Port `Trigger` (all strategies), `Trigger::Forward`, `Includes`, `Include`, `Include::Rules` and `Rule` for both `trigger:include` and the root `include`; verify the `entry-trigger` scenarios, the lint wildcard case among them
- [x] 7.3 Port `Product::Parallel`, `Matrix`, `Variables`, `MatrixValue` on jobs, bridges and needs, with aliases `TOOL` when their flag is on; verify the `entry-parallel` scenarios
- [x] 7.4 Script the entry-class inventory of the `entry-parity` spec and run it in `mise run check`; verify every entry file at the pin is ported or listed as unsupported with a reason

## 8. Implement the JSON-schema keys (gct-2hn)

- [x] 8.1 Vendor the four pinned schema files (upstream path and commit recorded) and port the subset of `json_schemer` 2.4.0 they use, with its MIT notice, in a leaf package listed in `internal/archtest`; verify a test loads each schema and fails on a keyword the port lacks
- [x] 8.2 Check `run`, `executor_opts` (image and services) and the kubernetes schemas with the port, with the 64 KiB size limit of the kubernetes keys; verify the `schema-validated-keys` scenarios byte-exact and that the corpus cases blocked only by these keys pass

## 9. Implement the EE entries (gct-xi9)

- [x] 9.1 Implement `secrets` and its providers from the EE recordings only; verify the `secrets` cases pass with `edition: ee` and an unrecorded shape gives `TOOL`
- [x] 9.2 Implement `identity` and `dast_configuration` from the EE recordings; verify their cases and that no message string comes from `ee/`

## 10. Implement normalisation (gct-e5d)

- [x] 10.1 Implement `internal/normalize` (L2, in `internal/archtest`): the identity case, numbered and matrix expansion in place, generated names, deep-merged attributes and variables; verify the `parallel.*` cases: names, order and variables equal GitLab's
- [x] 10.2 Rewrite needs (with need `parallel:matrix`) and dependencies, interpolate `$[[ matrix.NAME ]]` in needs, share equal needs lists, and join the de-duplicated errors as one `NRM` error; verify the `normalization` scenarios
- [x] 10.3 Give generated values `matrix-expand` derivations and rewritten needs `normalize` derivations; verify `Derivation().Check()` on every value, `trace` naming the matrix row, and a 200-instance matrix within the benchmark budget

## 11. Implement the logical checks of slice-3 keywords (gct-moy)

- [x] 11.1 Run `internal/logic` on the normalised jobs, skip it after a normaliser error, and drop the parallel `TOOL`s; verify the slice-2 `logic.*` cases still pass and a dependency on a `parallel` job is now certain
- [x] 11.2 Port the need-name length check, `validate_dynamic_child_pipeline_dependencies!`, `validate_job_pages_publish!` and the once-per-stage check of shared needs lists; verify the `logic.*` cases: the first error equals GitLab's and later ones appear only in the extended view
- [x] 11.3 Add the EE `identity` check from recordings, `TOOL` until group 3 lands; verify its cases with `edition: ee`

## 12. Wire stages 7–8 and compare Result#builds (gct-mg7)

- [x] 12.1 Run stage 7 in the engine, register the `NRM` codes and regenerate the diagnostics page; implement `dump --stage normalized`; verify a golden per exit code
- [x] 12.2 Build `stages` and `jobs` as `Result#build_attributes` does, with derivations, EE attributes from recordings; verify the recorded plain-job build and provenance invariants on every case
- [x] 12.3 Compare `stages` and `jobs` in the runner and drop the pass-at-O2 status for complete runs; verify O3 on the slice-3 fixtures and no `not_compared` on any passing case

## 13. Separate uncertain errors in the CI Lint format (gct-auo.16)

- [x] 13.1 Put only certain errors in `errors` of `check --format gitlab` and the others in `uncertain_errors`; verify the 20 corpus templates no longer print `jobs config should contain at least one visible job` in `errors` and the certain-error golden is unchanged
- [x] 13.2 (gct-t3a.3) Print `jobs` in `check --format gitlab` as `Lint#yaml_processor_result_to_jobs` builds it: the list on exit 0, `[]` on exit 1, absent on exit 2; verify it equals the reshaped `stages` and `jobs` of every recorded case answered completely (no live answer with `include_jobs` is recorded)

## 14. Show own-value rewrites in explain and trace (gct-auo.17)

- [x] 14.1 Make `explain` and `trace` show the in-place rewrite and its `normalize` derivation for a job's own `retry`, `allow_failure`, `image` and `artifacts:reports`; verify `explain a.retry.when` prints `[always]` as `dump` does

## 15. Document the slice (gct-2ak)

- [x] 15.1 Update the CLI, keyword and diagnostic references for the new keywords, `dump --stage normalized`, `uncertain_errors` and the `NRM` codes with the docs-curator agent; verify `mise run check-docs` and `mise run docs-build` pass and the matrix shows every keyword's real status

## Workflow follow-up

- Close the exit gate `gct-o0b` once its criteria are observed on main.
- Archive `add-entry-validation` first, then this change after review.
