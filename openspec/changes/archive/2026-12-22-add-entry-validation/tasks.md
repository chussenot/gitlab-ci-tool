# Tasks

Each numbered group is one bead of the Slice 2 epic (`gct-auo`); the bead id is in the
heading. Groups are in dependency order. `tasks.md` is right about scope, beads about status
([agent-workflow.md](../../../../docs/explanation/agent-workflow.md)). Every group lands its own
tests and cases; "cases pass" means against tier-1 recordings at 19.7.0-ee, at O2 where
stages 7 and 8 are involved (entry-parity spec). Every ported Ruby file gets an
`// Upstream:` header and a line in `docs/upstream-map.yaml`.

## 1. Specify the slice (gct-yay)

- [x] 1.1 Write proposal, design and the eight capability specs of this change; verify `openspec validate add-entry-validation --strict` passes
- [x] 1.2 Check every keyword of the slice-2 row of implementation-plan.md §4 against the specs; verify each has a requirement and each out-of-scope check a `TOOL` scenario

## 2. Mine entry specs into fixtures (gct-7ke)

- [x] 2.1 Add the `composed` field (`Config#stages`, `Config#jobs` when `Config` is valid) to the oracle protocol and the fixture format; verify a case with a logical error records `composed` and null `jobs`
- [x] 2.2 Run `spec/lib/gitlab/ci/config/entry/**`, `spec/lib/gitlab/config/**` and `yaml_processor_spec.rb` under the tier-1 bootstrap with a recorder prepended to `YamlProcessor#execute` and `Config#initialize`; de-duplicate and write cases with feature ids and `source:` lines; verify the committed script gives the same cases on a second run
  - Checked in gct-x5u: `tools/oracle/mine --no-record` writes the same candidates twice. It does not run `spec/lib/gitlab/config/**`: with `--spec` on that directory it captures no entry input and no configuration, so nothing is missing.
- [x] 2.3 Tag cases needing slice-3 keywords; verify every core-keyword feature id has a valid and an invalid case

## 3. Port ChronicDuration (gct-6vc)

- [x] 3.1 Port `gitlab_chronic_duration` 0.13.0 `parse` into `internal/rubycompat/duration` in raising mode; verify a table of at least 100 inputs recorded from the gem through the oracle, and that the package imports only the standard library

## 4. Implement the entry framework (gct-58d)

- [x] 4.1 Implement nodes, factories with class and declared defaults, unspecified and undefined children, and the `:new`, child creation, composition, `:composed` and inheritance order in `internal/entry`; verify unit tests for research/entries.md §1.5–1.9, gating and the spurious composed error of an invalid bridge
- [x] 4.2 Implement the validator catalogue of `validators.rb` and the ActiveModel built-ins with their messages; verify one table test per validator against recorded messages
- [x] 4.3 Implement message formatting (humanize, whole-string downcase, the `jobs … config should implement` rewrite), locations without indexes, error and warning ordering without de-duplication, and shape-dispatched entries; verify lowercased job names and the duplicated `workflow` type check
- [x] 4.4 Implement value composition as views on tree nodes with `normalize` and `inject` derivations, `TOOL` reporting of unimplemented checks and the certainty rule, and profile-backed flags; verify every composed value passes `Derivation().Check()`

## 5. Implement the root entries (gct-fdt)

- [x] 5.1 Implement `Root` with reserved keys and job classification, `Jobs`, `Hidden`; verify the classification cases, including `default:` and `workflow:` as jobs
- [x] 5.2 Implement `Stages`, `Stage`, `Workflow` (structure, `auto_cancel`) and `Variables`/`Variable` in each context; verify the root-keyword cases pass

## 6. Implement Job, Bridge and the job-level keywords (gct-6sa)

- [x] 6.1 Implement `Processable`, `Job` and `Bridge` (structure) with their own attributes and value key order; verify bridge-versus-job classification matches GitLab on every case
- [x] 6.2 Implement `Commands`, `when`, `AllowFailure`, `Tags` (with the tag parser), `Timeout`, `Retry` and `interruptible`; verify their cases, messages included
- [x] 6.3 Implement `Needs` with CE and EE strategies, `Rules` and `Rule` (structure) and `Policy`, with `TOOL` for expressions, Onigmo regexps and need `parallel`; verify their cases

## 7. Implement image, services, cache, artifacts and environment (gct-kgc)

- [x] 7.1 Implement `Image`, `Services`/`Service` and `PullPolicy`, with `TOOL` for `docker` and `kubernetes`; verify string and mapping forms give the same typed view
- [x] 7.2 Add `ci_max_caches_per_job` to the profile and implement `Caches`, `Cache`, `Key`, `Files`, `Prefix` with cache defaults; verify their cases
- [x] 7.3 Implement `Artifacts`, `Reports` and `CoverageReport`, and `Environment` and `Kubernetes`, with `TOOL` for the JSON-schema keys; verify their cases

## 8. Implement default: inheritance, inherit: and implicit defaults (gct-i59)

- [x] 8.1 Implement `Default`, the top-level move with its conflict error, and shared-entry inheritance into jobs with `default` derivations; verify duplicated `default:` errors and warnings match GitLab's count and order
- [x] 8.2 Implement `Inherit` and the job's received variables with `inherit-variables` derivations; verify `inherit:default` and `inherit:variables` in boolean and list form
- [x] 8.3 Mark every implicit default with an `inject` derivation and show inherited and implicit values in `trace`; verify the three-file `trace --job build` golden ends with `stage test`

## 9. Emulate the in-place value rewrites (gct-auo.1)

- [x] 9.1 Apply the `artifacts:reports`, `retry` and `allow_failure:exit_codes` rewrites to the GitLab-view `merged` when stage 6 is valid, with `normalize` derivations, and remove `internal/entryrewrite`'s guard; verify the recorded case and that the 40 withheld templates compare on `merged`

## 10. Calibrate tier 1 against tier 2 (gct-5na)

- [x] 10.1 Script a run of the corpus through a GitLab EE container's CI Lint comparing `valid`, `errors`, `warnings`, `merged_yaml` and `includes`; verify zero unexplained differences and document the explained ones in the oracle how-to

## 11. Implement the stage-8 checks of the core keywords (gct-auo.8)

- [x] 11.1 Port the stage, needs and environment checks of `YamlProcessor#run_logical_validations!` (with the EE reserved-stage check) into `internal/logic`, first error in the GitLab view and every error in the extended view as `LOG` diagnostics; verify the `logic.stages`, `logic.needs` and `logic.environment` cases of slice 2, messages byte-exact
- [x] 11.2 Port `YamlProcessor::Dag` (Ruby `TSort`: self-dependency, then the first strongly connected component in push order); verify the `logic.dag` cases and the scenarios of the `logical-validation` spec
- [x] 11.3 Report the stage-8 checks of later-slice keywords through their stage-6 `TOOL` diagnostics and mark `LOG` diagnostics not certain after any `TOOL`; verify a `dependencies` case exits 2 and a `rules:if` case reports its need error as not certain
- [x] 11.4 Port `validate_job_dependencies!` (gct-auo.13): undefined dependency and stage order, after the stage check and before the needs check, and remove its `TOOL`; verify the four recorded dependency errors and the two valid cases match GitLab exactly and a dependency on a `parallel` job stays not certain

## 12. Wire stage 6 into the engine and the CLI (gct-mn1)

- [x] 12.1 Run stages 6 and 8 in the engine after `merged`, register the `KEY` and `LOG` codes and regenerate the diagnostics page; verify provenance invariants on every case
- [x] 12.2 Implement `dump --stage composed`, the wording and exit codes of `check` (0 only when every stage ran and nothing was out of scope), and the exit codes of `dump`, `trace` and `explain`; verify a golden per exit code
- [x] 12.3 Compare `warnings`, `composed`, `errors` and `valid` in the runner, with the pass-at-O2 status; verify the slice-2 results in the generated matrix

## 12b. Implement check --format gitlab (gct-auo.9)

- [x] 12b.1 Print the CI Lint object (`valid`, `errors`, `warnings`, `merged_yaml`, `includes`, no `jobs`) from the GitLab view; verify goldens for a valid configuration, a certain error and warnings against the recorded GitLab strings
- [x] 12b.2 On exit 2 print `valid: false` with `not_checked`, one entry per incomplete diagnostic; verify `valid` is never true on exit 2 and `not_checked` is absent on exit 0 and on a complete exit 1

## 13. Document the slice (gct-e5q)

- [x] 13.1 Update docs/reference/cli.md (`dump --stage composed`, `check` in slice 2) and the keyword and diagnostic references with the docs-curator agent; verify `mise run check-docs` and `mise run docs-build` pass and the matrix shows every core keyword's real status

## Workflow follow-up

- Close the exit gate `gct-c1p` once its criteria are observed on main.
- Archive this change after review; its nine specs become `openspec/specs/`.
