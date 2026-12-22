# Design: remaining keywords, normalisation and Result#builds

## Context

See proposal.md for the motivation and the evidence of what remains. The stages, packages
and data model are fixed in [architecture.md](../../../../docs/explanation/architecture.md) (§3
stages 7 and 8, §4 `normalize` and `logic` at L2, §6 the `NRM` and `LOG` codes); the
`matrix-expand` operation is in [provenance.md §3](../../../../docs/explanation/provenance.md).
Slice 2's change `add-entry-validation` (framework, D1–D10) is built on and not restated:
gating, message formatting, certainty (D5) and the CI Lint format (D10) apply unchanged unless
a decision below says otherwise.

Constraints:

- Pin 19.7.0-ee (`e550935b1397`). CE behaviour is read in `lib/` and `app/` (MIT). Nothing from
  `doc/` or `ee/` is copied into the repository; EE behaviour is taken from the EE oracle's
  recorded output (decision `gct-czm`).
- The GitLab view is byte-exact; anything the tool does not reproduce is a `TOOL` diagnostic
  and an incomplete result, never an approximation (ADR-0006).
- No new runtime dependency: ADR-0012 ports the part of `json_schemer` the pinned schemas use.
- Feature flags and settings come from the `gitlabversion.Profile`, at their upstream
  defaults (`ci_parallel_matrix_value_alias` and `ci_check_limits_during_job_normalization`
  off).

## Goals / Non-Goals

**Goals:**

- Every entry class of the pin implemented, or listed as unsupported with a reason.
- Stage 7 as `Config::Normalizer`, and stage 8 complete for every keyword of the pin.
- O3: `Result#stages` and `Result#builds` equal GitLab's; `not_compared` empty on passing cases.

**Non-Goals:**

- CI expressions (`rules:if`, `only`/`except:variables`, `include:rules:if`) and Onigmo
  regexps: slice 5, still `TOOL`. They block about 120 of the 345 cases not implemented today;
  those cases stay not implemented, tagged with `expr`.
- `include:` forms other than `local`, `spec:` headers and interpolation, input typing: slice 4.
- A CE profile; the needs-size limit and matrix value aliases (flags off by default).
- The `jobs` key of `check --format gitlab` (see Open Questions).

## Decisions

### D1. Scope is what the code and the corpus show, not the plan's list

The plan's list (`release`, `pages`, `id_tokens`, `hooks`, `secrets`, `coverage`,
`dependencies`, `trigger`, `parallel`, `publish`, `manual_confirmation`, `run`) was checked
against the code. `dependencies` (structure and its stage-8 check, `gct-auo.13`) and
`manual_confirmation` are already implemented by slice 2 and are not respecified. Added to the
list: job `inputs`, the `Includes`/`Include` entries (needed by `trigger:include`, and the same
class GitLab uses for the root `include:`), EE `identity` and `dast_configuration`, and the
`executor_opts`/`kubernetes` schema keys. The inventory check (`entry-parity` spec) keeps this
complete at the next pin. Alternative rejected: follow the plan's list, which would leave
`trigger:include` unvalidated and the root `include` entry a `TOOL`.

### D2. EE keywords are black-box, case by case

`secrets`, `identity`, `dast_configuration` and the EE attributes of `Result#builds` are
specified only by recorded EE cases (spike `gct-1xd` makes the oracle record them with
`edition: ee`). The port may follow the structure of the CE framework, but every message and
value comes from a recording, and a shape without a recording stays `TOOL`;
the header of each Go file and `tools/upstream/unsupported-entries.txt` name the recordings they were derived from (no `ee/` path is mapped). Alternative rejected: reading `ee/` to write the port, which the
licence decision excludes.

### D3. JSON-schema keys: a port of json_schemer over the vendored schemas (ADR-0012)

ADR-0012 (accepted, option 1) settles the mechanism: the four schema files of the pin are
vendored verbatim (MIT, from `lib/` and `app/`, none from `ee/`) and the subset of
`json_schemer` 2.4.0 they use is ported (keyword evaluation order, `classic` error flattening,
message templates), so the GitLab view of these keys is byte-exact, order and duplicates
included. A schema that uses a keyword the port lacks fails when it is loaded, in a test, and is
never approximated. No dependency is added. The recorded messages (`run object at `/0` is
missing required properties: step`, `executor opts object property at `/kubernetes/opt` is a
disallowed additional property`) are the fixtures. Alternatives rejected in the ADR: a Go JSON
Schema library (validity only, not the messages), a hand port per schema, and a comparison by
category (permanent known differences).

### D4. Normalisation builds new jobs that point back at the composed ones

`internal/normalize` takes the composed jobs and returns an ordered list of jobs. Unchanged
jobs are the composed nodes. An expanded job is a new node whose values carry a
`matrix-expand` derivation (instance, total, generated name, matrix row and combination) over
the composed value; a rewritten need or dependency carries a `normalize` derivation. GitLab
shares one needs list between jobs with equal lists once any job is expanded, and
`validate_needs_specification!` checks a list once per stage by identity; the normaliser
records that sharing so stage 8 can reproduce which job reports a shared error. Alternative
rejected: copying lists per job, which reports the error on every generated job in the
extended view where GitLab's check reaches only the first.

### D5. Stage 8 reads stage 7 and loses its parallel TOOL

`internal/logic` runs on the normalised jobs. The checks GitLab runs for this slice's keywords
(`trigger:include` jobs, `pages:publish`, the need-name length) are added in GitLab's order; the
`TOOL` diagnostics that stood for needs and dependencies of `parallel` jobs go, so those `LOG`
errors become certain. A normaliser error stops before stage 8, as GitLab raises it first. The
EE `identity` check is placed where the EE recordings show it (after the pages check of the job).

### D6. Result#builds is a projection with derivations

The engine builds `stages` and `jobs` from the normalised jobs as `build_attributes` does. A
build's keys, in order: `stage_idx`, `stage`, `tag_list`, `name`, `allow_failure`, `when`,
`environment`, `coverage_regex`, `inputs`, `job_variables`, `root_variables_inheritance`,
`needs_attributes`, `interruptible`, `only`, `except`, `rules`, `cache`, `resource_group_key`,
`scheduling_type`, `id_tokens`, `execution_config`, `options`; and of `options`: `image`,
`services`, `allow_failure_criteria`, `artifacts`, `dependencies`, `cross_dependencies`,
`job_timeout`, `before_script`, `script`, `manual_confirmation`, `after_script`, `hooks`,
`environment`, `resource_group_key`, `retry`, `parallel`, `instance`, `start_in`, `trigger`,
`bridge_needs`, `release`, `publish`, `pages`, `description` (`result.rb:152-207` at the pin).
Each attribute is a projection of a job value or an `inject`/`normalize` value, so `explain` and
`trace` answer for build attributes and the provenance invariants still hold. The runner then
compares `stages` and `jobs` exactly; `StatusPassO2` disappears from the results of a complete
run. Alternative rejected: building the builds only in the compat adapter, which would leave
the CLI unable to show them.

### D7. What stays TOOL in the new entries

Three places are `TOOL` by design, each with its reason: a non-hash `release:` (GitLab raises
a `TypeError`, not a validation error, and the oracle's answer is not a message to reproduce);
the checks GitLab makes by building job `inputs` (they share the input typing of slice 4); and
matrix value aliases and the needs-size limit when their flags are on (off upstream, and the
runner does not replay cases that set flags).

### D8. Uncertain errors leave `errors` of the CI Lint format

D10 of slice 2 kept uncertain errors in `errors`, so a template whose jobs the tool could not
include printed `jobs config should contain at least one visible job`, an error GitLab does
not give (20 corpus cases, `gct-auo.16`). `errors` now holds certain errors only, and a
tool-specific `uncertain_errors` key lists the others. Alternative rejected: dropping them,
which hides what the tool found from a user who wants the full picture.

### D9. Blocked cases are tagged, not inferred

`gct-auo.20` offered two ways: tag slice-3 cases, or document that "not implemented" is the
tag. Tagging is chosen: `keyword.other` is split per keyword, and a check makes a case declare
every feature the tool reports a `TOOL` for, so the matrix row of a slice-2 keyword stops
counting cases blocked by a slice-3 or later feature. Alternative rejected: documentation only,
which leaves the matrix rows of slice-2 keywords reporting failures that belong elsewhere.

### D10. `check --format gitlab` prints `jobs`, by exit code

Decided by the owner on 2026-12-18 (bead `gct-t3a.3`). The key is always the API's under
`include_jobs=true`, there is no flag: `Lint#yaml_processor_result_to_jobs` applied to
`Result#stages` and `Result#builds` (D6), so twelve keys per job (`name`, `stage`,
`before_script`, `script`, `after_script`, `tag_list`, `only`, `except`, `environment`,
`when`, `allow_failure`, `needs`), stage by stage. On exit 1 it is `[]`, as GitLab's for an
invalid result, also when the analysis is incomplete: a certain error makes GitLab's result
invalid. On exit 2 the key is absent: GitLab may list jobs the tool cannot build, and an
absent key cannot be mistaken for "no job". The dry-run shape (`dry_run_convert_to_jobs`,
without `only`, `except` and `needs`) is out of scope with pipeline simulation. The corpus
checks the key against the recorded `Result#builds` reshaped as `lint.rb` does; no answer of
a live instance with `include_jobs` is recorded, so the JSON printing of the API itself is
verified only for the other keys.

## Risks / Trade-offs

- [`json_schemer` messages are hard to reproduce for every schema] → ADR-0012 ports the
  library's evaluation for the keywords the pinned schemas use; a schema needing more fails a
  test at load time instead of being approximated.
- [The EE oracle cannot record some EE behaviour (`identity` crashes)] → those parts stay
  `TOOL`; the bug is its own bead.
- [Matrix expansion is quadratic in jobs × needs] → a 200-instance matrix is benchmarked
  (`gct-e5d` acceptance), and equal needs lists are expanded once, as GitLab memoises them.
- [Most real configurations use `rules:if`] → accepted; O3 is reached on the cases that do not.

## Migration Plan

Archive `add-entry-validation` before this change; its `logical-validation`, `entry-stage` and
`entry-parity` specs gain the requirements here. Recordings already hold `stages` and `jobs`;
EE cases are re-recorded with the EE oracle. The diagnostics page and the matrix are
regenerated. No user data to migrate.

## Open Questions

- Whether job `inputs` typing should come forward from slice 4 so that `inputs` cases can exit
  0 in this slice.
