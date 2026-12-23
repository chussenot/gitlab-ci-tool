# Design: pipeline simulation

## Context

The engine composes, validates and normalises a configuration without any runtime fact
([ADR-0009](../../../docs/explanation/decisions/0009-scope-config-processing-vs-pipeline-simulation.md)).
Slice 4 added the `--context` file, `internal/expr` (the whole language; 213 recorded cases when
this change started, 387 now), `internal/vars` (one flat list) and `internal/rules`
(`include:rules` only). GitLab evaluates job rules later, in the pipeline creation chain, against variables and a diff that come from
the server.

Constraints: standard library only; no network and no environment variable in the engine;
`simulate` is L4 and does not feed back into the engine; nothing from GitLab's `doc/` or `ee/`
is copied; every ported file is listed in `docs/upstream-map.yaml`; the Ruby at the pin wins
over the research notes.

## Goals / Non-Goals

**Goals:** the set of created jobs GitLab would create for a given context, with `when`; a
decision record for each inclusion and exclusion; an honest "undecided" when the context is
not enough; comparison at O4.

**Non-Goals:** running or scheduling jobs; predicting a pipeline from the local git state (the
tool does not read the branch or the diff by itself); anything in D11.

## Decisions

### D1. A filtered job or pipeline is an answer, not an error

`simulate` exits 0 whenever it could decide everything. GitLab's own "did not run" and "would
have been empty" are messages in `data.pipeline`, not diagnostics. This follows `diff`, whose
exit code does not say whether the sides differ, and keeps 1 for "certain error".
*Rejected:* exit 1 for an empty pipeline. A script that wants it reads `pipeline.outcome`.

### D2. The context schema stays v1

All new fields are optional and a file without `pipeline` keeps its meaning, so
`gitlab-ci-tool/context/v1` stays. This answers slice 4's question whether the schema warrants
an ADR: no, since the versioning rule is already set. The whole format:

```json
{"schema": "gitlab-ci-tool/context/v1",
 "server_fqdn": "gitlab.example.com",
 "project": {"full_path": "group/app", "sha": "0123456789abcdef0123456789abcdef01234567",
             "default_branch": "main", "kubernetes_active": false},
 "pipeline": {"source": "merge_request_event", "ref_protected": false,
              "merge_request": {"iid": 7, "source_branch": "feature", "target_branch": "main",
                                "event_type": "detached", "title": "Add x", "draft": false,
                                "labels": ["backend"]}},
 "changed_paths": ["src/a.rb"],
 "diffs": {"main": ["src/a.rb"], "gone": null},
 "existing_files": ["Dockerfile", "src/a.rb"],
 "inputs": {},
 "variables": [
   {"key": "DEPLOY", "value": "1", "origin": "project", "protected": true,
    "environment_scope": "prod/*", "raw": false, "masked": false, "file": false},
   {"key": "CI_OPEN_MERGE_REQUESTS", "value": null}]}
```

A fact gets a field only when it decides something by itself or determines several variables.
Every other predefined value is a `variables` entry, so the format does not have to grow with
GitLab's list.

### D3. Not given is not the same as not set

This is the rule that keeps the tool from guessing. A name read is set, null for certain,
undecided, or simply unset (`variables` spec). The table of predefined names separates the
third from the fourth: `$CI_COMMIT_MESSAGE` always has a value in GitLab, so its absence from
the context is a missing fact; `$DEPLOY` may not exist, and GitLab would read null too.
An unknown name is reported by the existing `info` diagnostic and does not make the result
incomplete, as in slice 4. The residual risk, a project variable the user forgot, cannot be
detected offline; the output lists such names.

### D4. The first undecided clause ends the decision

Clauses and rules are tried in GitLab's order, with its short circuits. When one reads a
missing fact, the decision is `undecided`. *Rejected:* three-valued logic (a later false clause
would make the rule false whatever the missing one is). It would decide a few more cases, and
its records would no longer follow GitLab's order. It can be added later without a format
change.

A job's own decision does not depend on the other jobs. Only the pipeline's outcome does: one
undecided job makes it `undecided`, unless an error of decided jobs is already certain.

### D5. Variables carry an origin and are ranked by it

The position in the file orders entries of one origin only; between origins GitLab's rank
decides. A flat ordered list cannot express that the YAML's variables come between predefined
and instance ones, nor scopes and protection. An entry without `origin` is ranked as
`predefined` or `project` by its name, which is what slice-4 files mean.

### D6. Derived variables are seen by every command

With `pipeline`, `check` sees `CI_COMMIT_BRANCH` in `include:rules` too. Otherwise `simulate`
would compose another configuration than `check` for one context. The include context sees
only what GitLab's `config_variables` hold (no user variables of a scope other than `*`, an
empty `CI_PIPELINE_IID`).

### D7. `simulate` starts from the normalised jobs

`simulate.Run(Result, Context)` reads `Result#builds` and the composed `workflow` and
`variables`, evaluates workflow, then each job, then `needs`, then the emptiness rule. It adds
no stage and rewrites no value: the plan is a separate structure whose values point to the
derivations of the configuration. The code is split as the beads are: `expr` and `vars`
(L1) know nothing of rules, `rules` (L1) returns decisions, `simulate` (L4) seeds.

The spike observed on GitLab what the requirements read from the Ruby: a job whose rule cannot
be parsed is created already failed when it is alone in its stage, and gives `config_error`
beside another job; a `rules:needs` naming a dropped job gives no error (cases 13 and 14 of the
[results](../../../tools/oracle/spike-o4/results.md)).

### D8. `regexp` clauses: a checked subset

`changes:regexp` and `exists:regexp` run on Ruby's engine, which the standard library does not
have. A pattern is evaluated with RE2 when it holds only: literal characters and escaped
punctuation; `.`; bracket classes of literals, ranges, `\d` and `\w` (`[\w-]`, `[^\d.]`), negated or not, without
nesting, `&&` or POSIX classes; `\d` and `\w` outside a class (ASCII in both engines, whatever the path); groups `( )` and
`(?: )`; `|`; the anchors `^`, `$` (line anchors in Ruby, so compiled with `(?m)`), `\A` and `\z`; and one quantifier per item among
`*`, `+`, `?`, their lazy forms, `{n}`, `{n,}` and `{n,m}`. Only "does it match" is read, so
leftmost-first differences do not matter. Everything else is `TOOL`: look-around, back-references,
possessive and stacked quantifiers, a quantifier on a group that holds one, a bound above 100
or written with a leading zero, `{,n}`, an unescaped `-` in the middle of a class (`[\w-.]`), `\D`, `\W`, `\h`, `\s`, `\b`,
properties, inline flags. Two kinds of pattern are GitLab's error instead, because GitLab
refuses them on their text before Ruby compiles them: a subroutine call (`\g`), and a repeat
bound above 1000, in a character class too.

The restrictions on repeats do not keep every pattern away from GitLab's limits on time (50 ms
for a match, 2 s for a clause): three `a{1,100}` in a row time out on a path of 256 characters.
The code therefore estimates the cost of a match from the pattern and the length of the path,
and leaves the clause undecided (`TOOL`) when Ruby could need half of either limit.
`internal/rubycompat/onigmo` holds the list, compared with recorded answers of both Rubies.
*Rejected:* porting Onigmo (large, for one clause) and treating every pattern as RE2 (silently
wrong).

### D9. O4 compares what GitLab shows

Compared: outcome, error messages, created jobs in order with stage, `when`, `allow_failure`,
`failure_reason`, `needs` and `start_in`. The outcome is a value (`created`, or GitLab's failure reason), so
`filtered_by_workflow_rules` and `filtered_by_rules` are told apart without the message;
`failure_reason` tells a job that GitLab creates already failed. Not compared: the reasons
(GitLab gives none), variable values, and anything after creation. The reasons are checked indirectly, because each feature is recorded in contexts
that lead to different answers.

### D10. The `Decision` record says what it could not: ADR-0015

`Decision` had no way to say "undecided", a clause's result was a bare boolean, and a
variable read had one source but not those it shadowed (a criterion of `gct-lup`). The model is
binding, so the additions are
[ADR-0015](../../../docs/explanation/decisions/0015-decision-records-can-be-undecided.md),
which the owner accepted on 2026-12-22 with the clause result and the variable state made
three-valued instead of a flag beside a boolean. The types are in `internal/prov/decision.go`
and the `provenance` delta states them as requirements. This is about what a record holds:
D4 still ends a decision at the first undecided clause.

### D11. What is left out, and why

| Left out | Why | What the user sees |
|---|---|---|
| Child and multi-project child pipelines (`parent_pipeline`), policy, DAST, external and workload sources | their configuration or variables come from another pipeline or from EE services | usage error: source not simulated |
| `chat` pipelines | GitLab keeps only the job the chat command names, and the context has no field for the command (found by the oracle spike, `gct-djd`) | usage error: source not simulated |
| `exists:project` in job rules | needs another project's tree; `lock` collects requests of includes, not of job rules, and the project name can depend on the job | `TOOL`, job undecided |
| Ruby patterns outside D8 | no such engine in the standard library | `TOOL`: the whole configuration when it is written with the pattern, the job alone when a variable brings it |
| `compare_to: null` | GitLab compares with the default branch, a diff the tool does not look up | `TOOL`, job undecided |
| The pipeline the Web IDE creates (`webide`) | GitLab builds it from the Web IDE's own terminal configuration, as one terminal job, and never from `.gitlab-ci.yml` (`app/services/ci/create_web_ide_terminal_service.rb`) | usage error saying why: a rule that tests for `webide` never matches in a pipeline of this file |
| EE pipeline execution policies and compliance injections | not in the repository, server-side | documented |
| Permissions, rate and size limits other than the needs limit, external validation, the seeding timeout | depend on the server's state | documented |
| `[skip ci]`, the `ci.skip` push option, and the project setting that skips branch pipelines when a merge request is open (assumed off, its default) | they precede the configuration; the user asked about a pipeline that starts | documented |
| `workflow:name`, `auto_cancel`, `resource_group`, tags, environments and deployments | they do not change which jobs are created; the values are in `dump --stage normalized` | not in the output |
| `CI_ENVIRONMENT_TIER`, `CI_ENVIRONMENT_URL` when GitLab reads them from the database, Kubernetes and deployment variables | stored on the server | undecided unless given as entries |
| `only:changes` display limits on very large diffs | depend on how the server stores the diff | documented |
| Feature flags that are off at the pin | as in every slice | `TOOL` when turned on |

### D12. O4 is recorded outside Rails and calibrated on a real GitLab

Decided by the amendment of 2026-12-22 to
[ADR-0008](../../../docs/explanation/decisions/0008-oracle-strategy.md), accepted by the owner:
GitLab's own creation chain (the ten steps `Build` to `StopDryRun`), on the tier-1 boot with
small stand-ins for the models, records the fixtures. `Ci::CreatePipelineService` with `dry_run`
in the tier-2 container calibrates every recorded case the container can be put in. On the
spike's 41 contexts both created the same jobs; three predefined variables differed (below).

Both routes ran: `push` of a branch or a tag, `web`, `api`, `trigger`, `schedule`, `pipeline`
and detached merge requests; `changed_paths`, `diffs` with an unresolved ref,
`existing_files`; `project`, `group`, `pipeline` and `schedule` variables. A case that shows which
of 126 predefined variables are unset, empty or set is recorded in each kind of context, because
only it caught a wrong stand-in.

What no recording can show stays `Partial` (`simulation-parity`). `CI_PIPELINE_IID` is empty in
every dry run and set in a created pipeline, so both routes answer a job rule that tests it
wrongly; three other variables depend on the instance or on a background job (`variables`).
*Rejected:* the CI Lint API as calibration. It can be asked 25 of the 41 contexts, no merge
request, schedule or trigger among them, and always simulates a push without a previous commit.

### D13. A case is `mode: dry_run` with `context.json`

`case.yaml` says `mode: dry_run`. The context is a member `context.json`, a `--context` file that
is not a repository file, so the tool and the recorder read the same bytes. In this mode
`variables` of `case.yaml` and `changes` and `compare_to` of `external.yaml` are refused, since
the context has them. The recording adds `pipeline`: `outcome`, `errors` and `jobs`, each job with
`name`, `stage`, `when`, `allow_failure`, `failure_reason`, `needs` and `start_in`.

## Risks / Trade-offs

- [The table of predefined names has an error: a name wrongly "null for certain" gives a wrong
  answer silently] → each row cites its Ruby line; the table is recorded against GitLab in the
  contexts the oracle can create; a doubtful row is "not determined".
- [The oracle can only create some contexts] → `simulation-parity`: other scenarios are goldens
  and are named as unrecorded; the matrix shows `Partial` where that leaves a gap.
- [Many real configurations read `CI_OPEN_MERGE_REQUESTS` or `CI_COMMIT_MESSAGE`, so first runs
  are often undecided] → the diagnostic lists all missing facts at once with the entry to add.
- [A lockfile records the digest of its context file, so several contexts with one lockfile
  report it as stale] → unchanged from slice 4: entries are keyed by request and still resolve;
  `--locked` refuses. The how-to says to lock with the context used in CI.
- [Protected variables may be forgotten in the context] → they are entries like others; the tool
  can only list unset names.

## Migration Plan

Archive `add-entry-validation`, `add-remaining-keywords-normalize` and
`add-inputs-includes-lockfile` first: this change modifies `evaluation-context` and
`include-rules`, which the last one adds, and removes a requirement of `cli`. Existing context
files and lockfiles stay valid. `simulate` was an error before.

## Open Questions

The oracle spike and the owner answered the six questions first listed here: 1 and 2 (which
oracle, which contexts) in D12, 3 (which fields) in D9, 4 (the fixture
layout) in D13, 5 (ADR-0015) in D10, 6 (parse failures, `rules:needs`) in D7. Still open:

- **Contexts neither route tried**: `origin: instance`, `protected`, `environment_scope`, a
  `ref_protected` other than GitLab's default, a `default_branch` other than `main`,
  `kubernetes_active` and `event_type: merged_result`. A scenario whose context the recorder
  cannot create becomes a golden (task 3.3).
- **A push to a branch that has an open merge request** cannot be recorded: the recorder refuses
  a value of `CI_OPEN_MERGE_REQUESTS`. Its value comes from the context, or is not known.
