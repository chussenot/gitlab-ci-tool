# Design: record a context file from a real pipeline

## Context

A context describes a pipeline **when GitLab creates it**. A job sees its environment later: with
variables of its own (`CI_JOB_*`, `CI_RUNNER_*`), credentials, the project's variables after
expansion, whatever its image sets, and no mark that says which is which. `internal/evalctx` holds the table of the predefined names of the pin, and says for each whether GitLab sets it for the
pipeline or for a job only (`Predefined.Job`).

## Goals / Non-Goals

**Goals:** a file the tool accepts unchanged; no credential in it; `simulate` with it either gives
the pipeline GitLab created or says which fact is missing, never another pipeline.

**Non-Goals:** the network; a complete context (some facts no job sees); recording for `lock`.

## Decisions

### D1. A command that reads its own environment, in a documented job

The job runs `gitlab-ci-tool record-context > context.json` and keeps the file as an artifact.

*Rejected:*
- *A shell script with `jq` in the job.* The allowlist, the empty-or-null cases and the JSON would
  live in YAML that nothing tests, and would drift from the tool's table.
- *A job that dumps `env` to an artifact, converted later on a workstation.* The dump holds every
  credential of the job, and is an artifact before anything filters it. `KEY=value` lines are also
  ambiguous for a commit message of several lines. So the command takes no file: it offers no way to
  ask for that dump.

Every other command still reads no environment variable, but for the token of `lock`. The name is flat, as `where-used`: the tool has no nested commands.

### D2. What becomes of each variable of the job

| Variable | In the file |
|---|---|
| `CI_SERVER_FQDN`, `CI_PROJECT_PATH`, `CI_COMMIT_SHA`, `CI_DEFAULT_BRANCH`, `CI_KUBERNETES_ACTIVE`, `CI_PIPELINE_SOURCE`, `CI_COMMIT_BRANCH`, `CI_COMMIT_TAG`, `CI_COMMIT_REF_PROTECTED`, `CI_MERGE_REQUEST_IID` and the two branch names | the matching field |
| Another name of the table that is not a job's | an entry, unless a field already determines it |
| Such a name that the job does not have | an entry with the value `null`: GitLab does not set it in this pipeline |
| `CI_PIPELINE_NAME`, `CI_PIPELINE_CREATED_AT` | left out: they do not exist yet when rules are evaluated |
| `GITLAB_USER_ID`, `_LOGIN`, `_NAME` | an entry: rules read them. `GITLAB_USER_EMAIL` is a private address: left out unless asked for |
| The other names of a job, and those GitLab or the runner adds once the job exists | left out: rules do not see them |
| Any other name | the key alone (D4) |

`null` for a missing name is right only in a whole environment, so the command refuses one without
`GITLAB_CI`, `CI_JOB_ID` and `CI_PIPELINE_SOURCE`. It also refuses a job with an environment, which
sees variables that other jobs do not.

The runner writes a null value as an empty string. For the names whose value can be null in GitLab
(the project's description and classification label, a merge request's description and diff base, a
schedule's description) an empty value is left out: `== null` and `== ""` differ.

A name whose value contradicts what a field determines was overridden by a variable of the project:
it is recorded by its key alone.

### D3. The facts that are no variable

| Fact | Source |
|---|---|
| Ref protected | `CI_COMMIT_REF_PROTECTED` |
| Open merge requests | `CI_OPEN_MERGE_REQUESTS`, or null; as of when the job ran |
| `changed_paths` of a push to a branch | null when `CI_COMMIT_BEFORE_SHA` is zeros (GitLab has no diff), else `git diff-tree` from it to `CI_COMMIT_SHA` |
| `changed_paths` of a merge request | the same from `CI_MERGE_REQUEST_DIFF_BASE_SHA` to the head of the source branch |
| `changed_paths` of another pipeline | left out: GitLab has none, which is what leaving it out means |
| `diffs` | left out: not known. The refs are in the configuration, not in the job |
| `existing_files` | left out: `simulate` then reads the working tree |
| `inputs` | not visible; the file cannot say so, so the how-to and standard error do |
| Variables with an `environment_scope` | not visible either; the how-to says so |

A shallow clone may lack the first commit. git runs offline (`internal/source/gitrepo`), so
`changed_paths` is then left out, never empty, and standard error says why.

### D4. The schema stays v1, with an entry that has only a key

`simulate` takes a name that no entry gives as null. So a file without the project's variables would
decide `if: $DEPLOY` wrongly. v1 could not say "it exists, the value is not given": the smallest
addition is an entry with only a `key`, which was a usage error. What reads that name is undecided, as
for `TRIGGER_PAYLOAD` (bead `gct-b43.4`), and the same code does it.

This needs no `v2`: the rule of ADR-0009 (amendment of 2026-12-22) keeps v1 for additions, no
accepted file changes its meaning, and an older build refuses the entry by name rather than misread
it. The entry takes no other field: the origin, the mask and the rest are what a job cannot see. The oracle's reader refuses it, since a recording needs a value; the shared table holds rows for both.

*Rejected:* a separate `unknown_variables` list: a second way to name a variable.

### D5. Secrets

- An **allowlist** decides (D2), derived from the table. A name GitLab adds in a later version is
  recorded by key until the table has it.
- A **secret list** is never recorded, not even by name, and `--value` refuses it: the job token
  and the values made of it, the deploy and registry passwords, Kubernetes credentials, the short
  tokens, the old JWTs.
- **Values the user asks for**: `--value NAME` records one, `--masked-value NAME` records it marked `masked`,
  so that no output prints it. A job cannot see whether GitLab masks a variable, so the command
  cannot decide this. A file variable is refused: the job has a path, not the content.
- **Values inside values**: the runner expands `$NAME` in a commit message or a title, so an allowed
  variable can hold a credential. A value that holds the value of a listed secret is left out, and
  so is a text people write (a message, title or description) that holds the value of any variable recorded by key.
  Values under 8 characters, which GitLab cannot mask, are not looked for: `main` is in many texts.
- Error messages and standard error name variables, never values.

### D6. The proof is offline

No runner is available. `oracle job-env` runs GitLab's creation chain on a `dry_run` case, then
GitLab's own `Variables::Builder#scoped_variables` for a job of that pipeline, and prints what a
runner would export. A Go test feeds it, with the job-only variables added, to the recorder and
compares `simulate` with the recording of the case, twice: with every value asked for, and with
none, when the answer must be the recorded one or undecided. What this does not show: the runner's own expansion and variables.

Of the 242 cases, 8 have variables GitLab refuses, so no pipeline. With the values, 210 of the other
234 give the recorded pipeline and 22 are undecided. With names only, 143 give it and 81 are
undecided. The rest are what no job can show, listed with the reason in the test: variables of an
environment, a project variable named `CI_PIPELINE_NAME`, the inputs, and the message of an include
error that depends on whether a variable is masked.

## Risks / Trade-offs

- [The job runs after creation: a merge request opened, retitled or labelled since then is seen] →
  the job runs first (`.pre`), and the how-to says it.
- [A project variable named as a predefined one is recorded with its value] → the how-to tells the
  user to read the file before sharing it.
- [The added job is part of the recorded pipeline, and can make GitLab create one] → the how-to
  says so.
