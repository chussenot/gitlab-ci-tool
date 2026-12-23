---
title: Lockfile format
description: The fields of .gitlab-ci-tool.lock, its five entry types and their outcomes, the content store, and when the lockfile is stale.
audience: users, contributors
---

# Lockfile format

`gitlab-ci-tool lock` writes `.gitlab-ci-tool.lock` at the repository root and the content it
pinned under `.gitlab-ci-tool/store/`. Every other command reads external include content
from them and from nothing else. The steps are in
[Lock external includes](../how-to/lock-external-includes.md); the reasons for the format are
in [ADR-0014](../explanation/decisions/0014-lockfile-format.md).

## File

UTF-8 JSON, two-space indentation, keys in the order below, entries sorted bytewise by `key`,
a final newline. An absent optional field is omitted, never `null`, except `context_digest`.
A lockfile that does not parse, lacks a required field, holds an unknown field, repeats a
`key`, has another `lockfile_version`, or holds a malformed `resolved` value or one that
contradicts its entry's request ([Entry types](#entry-types)) is a usage error (exit 3).

| Field | Value |
|---|---|
| `lockfile_version` | `1`. Incremented by any change an older reader would misread |
| `tool` | The version of the tool that wrote the file, as `version` prints it. Never compared |
| `gitlab` | `{"version", "edition", "commit"}` of the pinned GitLab the entries were resolved for |
| `context_digest` | `sha256:<hex>` of the `--context` file given to `lock` (re-encoded with sorted keys, no insignificant space, without the `value` of a `masked` variable), or `null` without one |
| `generated_at` | RFC 3339 UTC time, to the second, of the last write. Never compared |
| `entries` | The entries, possibly `[]` |

## Entry

| Field | Value |
|---|---|
| `key` | The `type`, a space and the type's key fields; unique in the file |
| `type` | `remote`, `project-file`, `project-tree`, `component` or `template` |
| `request` | What was asked for, after variable expansion |
| `outcome` | `found`, or one of the type's failures |
| `failure` | Only when `outcome` is not `found`: the parameters of GitLab's message, possibly `{}` |
| `resolved` | Only when `found`: the resolved identity |
| `digest` | Only when `found`: `sha256:<hex>` of the content |
| `size` | Only when `found`: the content's length in bytes |
| `assumptions` | Server checks assumed to pass offline: `["download_code"]` on `project-file`, `project-tree` and `component`, `[]` otherwise |
| `resolved_at` | RFC 3339 UTC time of the resolution. Never compared |

An include any field of which was expanded from a variable the `--context` file marks
`masked` (a remote URL; a project, ref or file; a component address; a template name; a local file of another
project) is never requested and never locked, by `check` or `lock`, with or without
`--allow-network`: it is reported not checked (`TOOL001`, feature `include.masked-variable`,
exit 2), named as written. The same holds for a location with no variable in which a masked
value appears literally (`project: acme-group/proj` when a masked variable is `acme-group`),
also lowercased, uppercased or percent-encoded: its entry could only be written with
`[MASKED]` in its key, where no `check` would find it. The message names the variable and
shows the include with the value masked; when the value is no secret, do not mark the
variable `masked` in the context. A value that only the server's answer holds (a commit SHA)
is not locked either, and `lock` reports the request not resolved (`SRC013`). So no entry
holds a masked value in any form
([ADR-0014](../explanation/decisions/0014-lockfile-format.md), amendment of 2026-12-18). An
entry that holds a value since marked `masked`, or that an earlier build wrote with `[MASKED]`
in its key, matches no request: `lock` drops it, with its store object, even when the run is
incomplete, a request stays unresolved or the configuration has an error. The one exception is
`lock --locked` on a stale lockfile, which never writes: it names each such entry in a `SRC010`
error, exits 2, and the value stays on disk until `lock` runs without `--locked`. Marking a
variable `masked` changes `context_digest`, so it makes the lockfile stale.

A failure is recorded only when GitLab would report it with certainty, the same way on every
attempt. Timeouts, connection errors, HTTP 408, 425, 429 and 5xx, refused fetches, a list longer than `lock` reads, and a
project an anonymous request cannot see or whose repository it cannot read are never
recorded: the request is not resolved (`SRC013`). With a token, `project-not-found` is
recorded for a project the token's user cannot see or read, since GitLab's message is the
same for a missing project and a hidden one; a moved project is `project-not-found` for
anyone.

## Entry types

| `type` | Key fields | `request` | `resolved` | Content | Failures |
|---|---|---|---|---|---|
| `remote` | URL | `url` | `url` | The response body | `http-status` (`failure.status`: the 4xx code, not 408, 425 or 429), `empty-response` |
| `project-file` | `<project>@<ref>:<file>` | `project` (downcased), `ref` (as written, `HEAD` when absent), `file` (leading slashes removed) | `project`, `sha`, `file` | The file's bytes | `project-not-found`, `ref-not-found`, `file-not-found`, `file-empty` |
| `project-tree` | `<project>@<ref>` | `project`, `ref` | `project`, `sha` | The tree's blob paths, sorted bytewise, one per line | `project-not-found`, `ref-not-found` |
| `component` | The expanded address | `address` | `project`, `sha`, `path`, `name`, `version` (empty unless a catalog release or a bundled version), `reference` (the text after `@`), `step` | The template file | `component-error` (`failure.message`: GitLab's text after ``Component '<address>' - ``) |
| `template` | Template name | `name` | `name`, `path` (in the bundle), `gitlab_version` | The bundled file | None: a template not in the bundle is not locked |

In `resolved`, `url`, `file`, `name` and `reference` are what the request says; `project` is a
full path, the request's in any case (a component's may differ: its project may have moved);
`sha` is 40 lowercase hex digits, 64 in a SHA-256 repository; `path` is one of the two paths
of the component's name, or the template's in the bundle; `version` is a semantic version;
`gitlab_version` is the file's `gitlab.version`. `lock` does not record a server's answer that
breaks these rules (`SRC013`). A well-formed value only the server can confirm, such as a
`sha` or a `step`, is not detected when edited by hand: review the lockfile's changes.

A `project-tree` entry is written when a file of another project includes a wildcard path.
A component's `step` is the step of [ADR-0013](../explanation/decisions/0013-component-version-resolution.md)
that gave its SHA: `bundle` (a GitLab-maintained component bundled with the instance),
`catalog` (a published catalog version), `release` (a release whose tag is the reference) or
`ref` (a branch, tag or SHA). With `bundle`, `project` is the path as the address writes it,
`version` is the bundled version, and GitLab makes no `download_code` check although
`assumptions` lists it; the files the component includes are `project-file` entries at its
SHA. Templates are read from the bundle whether or
not they are locked; their entry only detects drift.

Example, a remote include:

```json
{
  "lockfile_version": 1,
  "tool": "616c764",
  "gitlab": {
    "version": "19.7.0",
    "edition": "ee",
    "commit": "e550935b1397d0dc9aac49ed0f18e585e5732e27"
  },
  "context_digest": null,
  "generated_at": "2026-12-18T19:07:03Z",
  "entries": [
    {
      "key": "remote https://gitlab.com/gitlab-org/gitlab-foss/-/raw/master/lib/gitlab/ci/templates/Workflows/MergeRequest-Pipelines.gitlab-ci.yml",
      "type": "remote",
      "request": {
        "url": "https://gitlab.com/gitlab-org/gitlab-foss/-/raw/master/lib/gitlab/ci/templates/Workflows/MergeRequest-Pipelines.gitlab-ci.yml"
      },
      "outcome": "found",
      "resolved": {
        "url": "https://gitlab.com/gitlab-org/gitlab-foss/-/raw/master/lib/gitlab/ci/templates/Workflows/MergeRequest-Pipelines.gitlab-ci.yml"
      },
      "digest": "sha256:463baf9c6ef5e98044e98dae283d9dfd65f92551dbf4fab6dc366d26f691ddb7",
      "size": 619,
      "assumptions": [],
      "resolved_at": "2026-12-18T19:07:03Z"
    }
  ]
}
```

## Store

The content of every `found` entry is stored once, as fetched, in
`.gitlab-ci-tool/store/sha256/<64 hex digits>`. Every read checks the object's SHA-256 and
length against `digest` and `size`.

## How the analysis reads it

| Situation | Diagnostic | Result |
|---|---|---|
| A request has no entry, or there is no lockfile | `SRC007` error | Include not followed; incomplete (exit 2) |
| A store object is missing or does not match | `SRC008` error | Include not followed; incomplete (exit 2) |
| An entry records a failure | GitLab's message (`INC011` to `INC020`) | Certain error (exit 1) |
| The lockfile is stale (below) | `SRC009` warning | Entries used |
| The lockfile is stale, with `--locked` | `SRC010` error | No stale entry used; incomplete (exit 2) |
| An entry no request used | `SRC011` info, a warning with `--locked` | Exit code unchanged |

The lockfile is stale when its `gitlab` differs from the pinned profile, its
`context_digest` from the current `--context`, or a `template` entry's digest from the
bundle's. The codes are in [Diagnostic codes](diagnostics.md#src); the `lock` command and its
flags in [Command line](cli.md#lock).
