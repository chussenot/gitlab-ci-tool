# Proposal: pipeline simulation with an explicit context

## Why

Slices 0–4 say whether GitLab accepts a configuration and what each job looks like. They do
not say which jobs a push, a tag or a merge request would create, which is what `rules`,
`only`/`except`, `workflow:rules` and `needs` are written for. GitLab only answers by creating
a pipeline, and never says why a job is missing. Slice 5 adds `simulate --context FILE`: the
jobs one pipeline would create, and for every job, created or not, the rule and the variable
values that decided it
([implementation-plan.md §4](../../../docs/explanation/implementation-plan.md#4-later-slices),
[ADR-0009](../../../docs/explanation/decisions/0009-scope-config-processing-vs-pipeline-simulation.md)).

The behaviour stated here was read from the Ruby at the pin (19.7.0-ee, `e550935b1397`, `lib/`
and `app/` only) and from
[research/rules-expressions-variables.md](../../../docs/explanation/research/rules-expressions-variables.md),
which was written against 19.8.0-pre; where they differ, the pin wins. A requirement counts as
met only through recorded cases.

## What Changes

- **`simulate --context FILE`**: text and JSON; the pipeline's outcome, the `workflow:rules`
  decision, and one decision record per job. The exit codes are those of `check`; a pipeline or
  a job that rules filter out is an answer (exit 0), not an error.
- **`explain --why-not JOB --context FILE`**: the one decision that kept a job out.
- **The context file** (still `gitlab-ci-tool/context/v1`): new optional fields for the
  pipeline (source; branch, tag or merge request; ref protection), the default branch, diffs
  against other refs and existing files; variables gain `origin`, `protected`,
  `environment_scope` and `raw`. A context without `pipeline` keeps its slice-4 meaning.
- **Nothing is guessed**: a decision that reads a fact the context does not give is
  `undecided`, names the fact, and makes the result incomplete (exit 2).
- **Expressions**: the evaluator, complete since slice 4, records what it read, for all its
  uses.
- **Variables**: GitLab's precedence between sources, scopes and protection, the predefined
  variables that follow from the context, and dependency-ordered expansion.
- **Job `rules`**, **`only`/`except`**, **`workflow:rules`**, **pipeline seeding**: missing
  `needs`, the needs limit, optional needs dropped, empty pipelines, with GitLab's messages.
- **`include:rules`** gains `changes:compare_to` and the regexp subset, from the same code.
- **O4**: recorded pipeline creations compared with the simulated ones.
- **[ADR-0015](../../../docs/explanation/decisions/0015-decision-records-can-be-undecided.md)**
  (accepted by the owner on 2026-12-22): the additions to the `Decision` record this needs,
  with three-valued clause results and variable states.

Left out, with the reasons in [design.md](design.md) D11: child and multi-project pipelines,
EE policies, `exists:project` in job rules, Ruby regular expressions outside a checked
subset, limits and permissions, and anything after creation.

## Capabilities

### New Capabilities

- `simulation`: the `simulate` command, the pipeline plan, seeding errors and `needs`, and
  `explain --why-not`.
- `expressions`: the CI expression language and the trace of an evaluation.
- `variables`: the origins and precedence of variables, predefined variables, expansion.
- `job-rules`: `rules` of a job and its clauses.
- `only-except`: the `only` and `except` policies.
- `workflow-rules`: `workflow:rules` and what a matching rule changes.
- `simulation-parity`: observation point O4, what is recorded and compared.

### Modified Capabilities

- `evaluation-context`: the new fields, and what an absent fact means.
- `include-rules`: `compare_to` and `regexp` are evaluated as far as the context allows.
- `cli`: `simulate` stops being not implemented; `explain` gains `--why-not`.
- `entry-job`, `entry-stage` and `cli`: a `regexp` clause is no longer always "not checked";
  their scenarios name a pattern that still is.
- `diagnostics`: the `RUL` family, and the code for a fact the context does not give.
- `provenance`: what a decision record holds (ADR-0015).

## Impact

- New package `internal/simulate` (L4, already in `internal/archtest`). `internal/rules` gains
  the job, policy and workflow evaluators; `internal/vars` origins, scopes and sorted
  expansion; `internal/expr` a trace; `internal/evalctx` the new fields; `internal/prov` the
  `Decision` additions of ADR-0015.
- `internal/cli`: `simulate`, `explain --why-not`. `internal/diag`: the first `RUL` codes.
- `internal/compat` and `tools/oracle`: the O4 field and its recorder (`gct-djd`).
- `docs/upstream-map.yaml`: one line per ported file.
- No new runtime dependency, and no change to the stage order or the value tree.
