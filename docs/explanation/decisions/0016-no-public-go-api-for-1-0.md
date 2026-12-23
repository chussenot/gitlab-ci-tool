---
title: "ADR-0016: Keep every Go package internal for 1.0"
description: "Version 1.0 publishes no Go API; other programs use the JSON outputs of the command line."
audience: contributors
---

# ADR-0016: Keep every Go package internal for 1.0

- Status: accepted (2026-12-23, owner)
- Date: 2026-12-23

## Context

Every package but the command is under `internal/`, so Go refuses an import from another module.
[Architecture §9](../architecture.md#9-public-api) named the likely consumers of a Go API (a language
server, policy tools, template catalogue tooling) and left the question open until every stage had
used `tree`, `prov` and `diag`. Every stage now does. Bead `gct-brn` asks whether the three are stable
enough to publish, and under which promise.

**They still change.** On 2026-12-23,
`git log --oneline -- internal/tree internal/prov internal/diag | wc -l` gives 90. Of these, 66 came
after slice 4 started (`d6969a2`, 2026-12-18); without merges that is 43 commits: 35 touch `diag`, 6
`tree` and 5 `prov`. Three of them would have broken a consumer:

| Commit | Change | Effect on a consumer |
|---|---|---|
| `a2703e9` (2026-12-22) | In `prov`, `ClauseTrace.Result` goes from `bool` to `ClauseResult`, and the boolean `VarRead.Defined` is replaced by `State` ([ADR-0015](0015-decision-records-can-be-undecided.md)) | Code that reads either field no longer compiles |
| `185d5ae` (2026-12-23) | `prov.ClauseVariables` is removed | Code that names it no longer compiles |
| `2a49d6e` (2026-12-22) | In `tree`, a non-ASCII `!!binary` key is no longer equal to the text key with the same bytes | Code compiles, and a comparison gives another answer |

Two of the three followed GitLab's behaviour or a decision on the model, not a wish for a tidier API.
The next GitLab pin or decision can do the same.

The evidence is not all on one side. Since slice 4 started, no exported function or type of `tree` or
`diag` was removed or changed its signature: they grew.

**Nobody has asked.** The consumers above are guesses. No bead or page names a real one, so nothing says
which part of the packages to publish. No version has been released either.

## Decision

Version 1.0 publishes no Go API. Every package stays under `internal/`.

A program that needs the tool's results runs the command and reads its JSON:

| Need | Command | Shape |
|---|---|---|
| The composed configuration, with the provenance of every value on request | `dump --format json`, `dump --provenance --format json` | The [envelope](../../reference/output-formats.md#1-the-envelope), schema `gitlab-ci-tool/v1` |
| Where one value comes from | `explain PATH --format json` | The same envelope; [`explain`](../../reference/output-formats.md#5-explain) |
| The verdict, as GitLab's CI Lint API gives it | `check --format gitlab` | [GitLab's shape](../../reference/cli.md#check---format-gitlab) with the tool's additions; no envelope and no schema version |
| The diagnostics, as a Code Quality report | `check --format codequality` | [GitLab's shape](../../reference/cli.md#check---format-codequality); no envelope and no schema version |

**The question is reopened when both hold:**

1. a named consumer needs something that the JSON outputs cannot give;
2. one minor release has gone out with no change to `internal/tree`, `internal/prov` and
   `internal/diag`.

The new decision then lists the exported names and the compatibility promise.

## Alternatives considered

1. **Publish `tree`, `prov` and `diag` only.** The smallest useful surface: positions, provenance and
   diagnostics. At 1.0 it promises that the types above no longer change, days after they did, or
   that each such change is a new major version. Rejected for 1.0; it is the first candidate when the
   question is reopened.
2. **Publish the engine too.** A consumer could then compose a configuration without starting a
   process. It also freezes the request, the result and what they reach, which is more of the code for
   the same absent consumer. Rejected.

## Consequences

- The model can follow GitLab without a major version of the Go module.
- A Go program pays for a process and for parsing JSON, and gets no Go types.
- The JSON outputs are the interface other programs depend on, so a change to their shape matters
  more than a change to a Go type.
