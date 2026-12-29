---
title: Validate a configuration in CI
description: Gate a pipeline on gitlab-ci-tool check, read its three answers by exit code, and decide what to do when it reports something not checked.
audience: users
---

# Validate a configuration in CI

Use `check` as a gate: it exits 0 only when it checked the whole configuration and found
no error. The exit codes and flags are in the [command line](../reference/cli.md).

## Gate on the exit code

Run it from the repository root, in a job that has the binary ([`examples/06-in-ci`](../../examples/06-in-ci/README.md)
has one to copy):

```console
$ gitlab-ci-tool check
```

| Exit | What to do |
|---|---|
| 0 | Nothing: the configuration is valid and every stage ran |
| 1 | Fix the errors printed under `GitLab view`: they are what GitLab itself would report |
| 2 | Read the `Not checked` list ([below](#when-check-exits-2)) |
| 3 | Fix the command line, the path of the entry file, or report a bug if the message says it is internal |

A certain error looks like this:

```console
$ gitlab-ci-tool check
GitLab view
-----------
  error: build job: chosen stage test does not exist; available stages are .pre, build, .post

Extended view
-------------
  .gitlab-ci.yml:3:10: error LOG001: build job: chosen stage test does not exist; available stages are .pre, build, .post

The configuration is invalid.
```

The `Extended view` adds the file, line and column, and a [diagnostic code](../reference/diagnostics.md).

## When check exits 2

Exit 2 means the tool found no certain error but did not check everything, so it will not
say "valid". The list says what was skipped:

```console
$ gitlab-ci-tool check
GitLab view
-----------
  nothing reported

Extended view
-------------
  .gitlab-ci.yml:5:11: warning RUL007: the context does not give diffs["main"], which this include reads: it is neither kept nor dropped; give `diffs["main"]`

Not checked (the result may differ from GitLab's, so this configuration is not reported as valid):
  - the context does not give diffs["main"], which this include reads: it is neither kept nor dropped; give `diffs["main"]`
```

A `SRC007` entry names an external include that is not in the lockfile: lock it
([Lock external includes](lock-external-includes.md)) and the analysis goes on. A `RUL007`
entry names a fact to give in the [context file](../reference/cli.md#context-file). A `TOOL001`
entry is a feature the tool does not check yet; [What `check` does not check](../reference/cli.md#what-check-does-not-check)
lists them, with the feature ids of the [compatibility matrix](../reference/gitlab-compatibility.md#matrix).
You cannot make the tool check it without changing the configuration. Decide per pipeline:

- To treat it as a pass, accept exit 2 in the gate: `gitlab-ci-tool check || [ $? -eq 2 ]`.
  Errors the tool did find still fail (exit 1), but a problem in what it skipped goes unseen.
- To treat it as a failure, gate on exit 0 alone. A configuration that uses the feature then
  never passes, until it is implemented.

To see the diagnostics on the merge request itself, publish them as a
[Code Quality report](report-code-quality.md).

## Read the answer in a script

`check --format gitlab` prints one line in the shape of GitLab's CI Lint API answer
(`valid`, `errors`, `warnings`, `merged_yaml`, `includes`, `jobs`), so a script written against
the API can read it:

```console
$ gitlab-ci-tool check --format gitlab
{"valid":false,"errors":["build job: chosen stage test does not exist; available stages are .pre, build, .post"],"warnings":[],"merged_yaml":"---\nstages:\n- \".pre\"\n- build\n- \".post\"\nbuild:\n  stage: test\n  script:\n  - make\n","includes":[],"jobs":[]}
```

- The format implies `--mode lint`, so the messages are the API's byte for byte. With an
  explicit `--mode pipeline` some errors are prefixed with `` `.gitlab-ci.yml`: ``.
- When the analysis is incomplete the object also has a non-empty `not_checked`: on exit 1
  GitLab may report more errors than `errors` lists. On exit 2 it is always there, and
  `valid` is `false` although `errors` may be empty. Read the exit code, not only `valid`,
  to tell the two apart.
- `errors` holds only the errors the tool is certain of. An error that comes after
  something not checked, which GitLab may not report, is listed under `uncertain_errors`
  instead, a key present only when it is not empty. An exit 2 can therefore come with
  `errors` empty and `uncertain_errors` set.
- `jobs` is what the API answers with `include_jobs=true`: the jobs on exit 0, `[]` on
  exit 1, and no key at all on exit 2.
- Four fields of each `includes` item (`blob`, `raw`, `context_project`, `context_sha`) are
  always `null`: they name a GitLab instance and project, which the tool cannot know offline.

For the tool's own fields, including `not_checked` as a list, use `--format json`
([Output formats](../reference/output-formats.md#8-check)).
