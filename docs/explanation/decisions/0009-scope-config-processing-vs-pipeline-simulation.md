---
title: "ADR-0009: Separate deterministic configuration processing from context-dependent pipeline simulation"
description: "Deterministic configuration processing is separate from context-dependent pipeline simulation."
audience: contributors
---

# ADR-0009: Separate deterministic configuration processing from context-dependent pipeline simulation

- Status: accepted (2026-12-22, owner; amended 2026-12-22 and 2026-12-23)
- Date: 2026-12-17

## Context

GitLab splits work between two layers
([research/rules-expressions-variables.md](../research/rules-expressions-variables.md)):

1. **Configuration processing** (`Gitlab::Ci::Config` + `YamlProcessor`): YAML, includes,
   `extends`, `!reference`, `default:`, validation, `parallel` expansion. Its inputs are
   the content plus a small set of facts (variables for include expansion, the repository
   for includes, include rules).
2. **Pipeline creation** (`Ci::CreatePipelineService` chain): `workflow:rules`, job
   `rules`/`only`/`except`, `needs` pruning, variable precedence, seeding. It depends heavily
   on runtime context: pipeline source, refs, merge request, changed files, CI/CD variables.

The brief excludes a pipeline *execution* engine but asks the tool to explain "why is this job
included or excluded", which belongs to pipeline *creation*.

## Decision

- Layer 1 (`engine`) is deterministic given its explicit inputs, and is the default for
  `check`, `dump`, `trace`, `includes`, `diff`.
- Layer 2 (`simulate`) evaluates `workflow:rules`, job rules, `only/except` and variable
  precedence **against an explicit evaluation context** (pipeline source, ref, tags, MR
  attributes, changed files, CI/CD variables, repository file list), and produces
  decisions with traces ([provenance.md §5](../provenance.md#5-decision-records)).
  It is invoked explicitly (`explain --context push-main.yaml`, `simulate`), never
  implicitly.
- Neither layer executes jobs, schedules runners, or persists anything.
- The include-time subset of layer 2 (`include:rules`, variable expansion in include
  locations) is needed by layer 1 and lives in shared packages (`expr`, `vars`,
  `rules`).

## Consequences

- "Will GitLab accept this file?" never depends on guessed runtime context.
- "What would a merge-request pipeline on branch X contain?" is answered precisely from a
  context the user controls, or that the tool records from a real pipeline.
- The evaluation context schema is a public, versioned contract.

## Amendment 2026-12-22: what the context file holds, and what a missing fact means (accepted, owner)

Slice 4 closed with two cases it could not decide, both about `changes:compare_to`, and the
[implementation plan](../implementation-plan.md) said that deciding them needed "a set of
refs in the evaluation model, which is a data-model change and an ADR". The slice 5 design
(`openspec/changes/add-pipeline-simulation/design.md`, D2, D3 and D5) decides them without a
set of refs, and says that no ADR is needed because the schema keeps its version. The
implementation (bead `gct-0uw`) landed on the pull request branch ahead of this decision.
This amendment wrote down what it had decided, and the owner accepted it on 2026-12-22 (bead
`gct-8ny`), before the format is released. The format itself is in the
[CLI reference](../../reference/cli.md#context-file).

Decision:

- **The schema stays `gitlab-ci-tool/context/v1`.** Every addition is optional, and a file
  written for slice 4 keeps its meaning: without a `pipeline`, a variable nothing sets is
  unset, as before.
- **New fields.** `pipeline` (its source, exactly one of a branch, a tag or a merge request,
  and whether the ref is protected), `diffs`, `existing_files`, the project's
  `default_branch` and `kubernetes_active`, and per variable its `origin`, `protected` and
  `environment_scope`.
- **The context does not model the repository's refs.** `diffs` maps a ref, as `compare_to`
  names it after expansion, to the files changed since the merge base with it, or to `null`
  when the ref does not resolve. GitLab asks only those two questions of a ref.
- **A fact is given, known to be absent, or not known.** Reading a fact that is not known
  leaves the include (and, with `simulate`, the job) undecided: a diagnostic names the fact
  and the exit code is 2. The tool never fills in a value. With a `pipeline`, a predefined
  variable is not known until the file gives it; the few the tool derives are listed in the
  reference.
- **Between entries of one variable, the origin decides**, in the order GitLab builds its
  configuration variables: predefined, instance, group, project, pipeline, schedule. The
  file's order decides only between entries of one origin.

### Alternatives considered

1. **A schema `v2`.** Rejected: no existing file changes meaning, and the versioning rule
   keeps `v1` for additions.
2. **A list of refs with their commits, and a diff per pair**, the set of refs the plan
   foresaw. Rejected: more for the user to write, for the same two answers.
3. **Reading the local Git repository.** Rejected by
   [ADR-0005](0005-explicit-external-resolution.md): the result would depend on the state of
   a clone, not on files the user gives.

### Consequences

- The two slice 4 limits are compared with GitLab's recordings and pass.
- A released context format is a public contract: a field can be added later, not changed.
- At this date, before `simulate` existed, only include locations, `include:rules` and
  `expand_vars` read these facts. [Since slice 5, `simulate` reads them too.]

## As built, 2026-12-22

The decision above stands as accepted; this section lists where what was built differs from the
text, without changing the decision.

Built differently:

- **What `--context` does.** [Decision](#decision) gives `explain --context push-main.yaml` as a way to
  invoke layer 2. `--context` is an input of every configuration command, and the file is JSON
  ([Context file](../../reference/cli.md#context-file)). It supplies facts to layer 1, for include
  locations, `include:rules` and `expand_vars`, and starts no simulation.

Not built:

- The `simulate` command of the [Decision](#decision) was not built at this date. [Built since:
  slice 5 of the [implementation plan](../implementation-plan.md) added it; see
  [`simulate`](../../reference/cli.md).]
- Recording a context from a real pipeline ([Consequences](#consequences)): the user writes the file.
  [Built since: see [as built, 2026-12-23](#as-built-2026-12-23-accepted-owner).]
  Planned after slice 5 as a change of its own (owner, 2026-12-23; decision `gct-n9i`, bead
  `gct-vsc.2`): first a job the user adds to a pipeline, which writes the context file from what
  the job can see, with no network access in the tool and no token. A command that reads a
  pipeline through the API would need the network, which only `lock --allow-network` uses
  ([ADR-0005](0005-explicit-external-resolution.md)), and is a decision of its own.

## As built, 2026-12-23 (accepted, owner)

**Accepted by the owner on 2026-12-23** (bead `gct-vsc.6`). The context recorder that the section
above lists as not built exists, and the context file gained two ways to say that a fact is not
known. The decision and the amendment of 2026-12-22 stand.

Built:

- **`record-context`** (`internal/cli/record.go`, `internal/evalctx/record.go`). It runs in a job
  the user adds to a pipeline, reads the job's environment and its clone, and prints the context
  file of that pipeline. It uses no network and no token. Standard error says, by name and never
  with a value, what the file does not hold. A predefined variable that GitLab has when it creates
  the pipeline becomes a field or an entry with its value, but for a text people write (a title, a
  description), which is recorded by name when the job cannot show that it is unchanged. Any other variable, such as the
  project's, is recorded by name only unless `--value` or `--masked-value` asks for it. The
  credentials of a job are never recorded
  ([reference](../../reference/cli.md#record-context),
  [how-to](../../how-to/record-a-context-file.md)).
- **An entry with only a `key` means "value not known".** The variable may be set, and the file does
  not say to what. Whatever reads it is undecided, also when only its presence counts
  ([variables](../../reference/cli.md#variables)).
- **`not_known`**, an optional list of facts the file does not have. It takes five names. The
  recorder always writes the first three, because no job sees these facts
  ([reference](../../reference/cli.md#not_known)):

    | Name | What the file does not say |
    |---|---|
    | `inputs` | The inputs the pipeline was started with |
    | `environment_scoped_variables` | The variables that have an environment scope |
    | `variables_named_like_job_variables` | The project's variables with the name of one that GitLab or the runner sets for a job, such as `CI_JOB_NAME` |
    | `pipeline_source` | What started the pipeline: the file has no `pipeline.source` |
    | `pipeline_ref` | The branch, the tag or the merge request: the file has none of the three |

    What reads such a fact is undecided until the user adds the facts, or finds that there are
    none, and removes the name. The recorder writes the last two when what the job says of the
    source or of the ref disagrees: a variable of the project can replace a predefined one.

What does not change:

- The schema is still `gitlab-ci-tool/context/v1`. Both additions are optional, and a file without
  them keeps its meaning.
- A fact is still given, known to be absent, or not known, and the tool never fills one in.
- No command reads a pipeline through GitLab's API: that needs the network and is a decision of
  its own.

The recorder's guarantee is bounded. The known cases where a recorded context can still be wrong
are in the
[how-to](../../how-to/record-a-context-file.md#when-a-recorded-context-can-be-wrong).
