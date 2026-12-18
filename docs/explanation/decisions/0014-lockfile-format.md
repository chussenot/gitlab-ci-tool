---
title: "ADR-0014: The lockfile pins resolutions by request, in versioned JSON, with a content-addressed store"
description: "Format, versioning and integrity of .gitlab-ci-tool.lock: one entry per external request, content kept by sha256 beside it, GitLab-visible failures recorded as outcomes."
audience: contributors
---

# ADR-0014: The lockfile pins resolutions by request, in versioned JSON, with a content-addressed store

- Status: accepted (2026-12-18, owner)
- Date: 2026-12-18
- Refines: [ADR-0005](0005-explicit-external-resolution.md), decision 2

## Context

[ADR-0005](0005-explicit-external-resolution.md) decides that external includes are never
fetched during analysis: a `lock` command resolves them explicitly and a lockfile pins the
result. It sketches the lockfile as one record per *include edge* (raw spec, expanded spec,
variables used, rule outcome, resolved identity, digest). Slice 4 has to fix the format
before `source.Lock`, `lock`, `check --locked` and `diff --rev` are built (beads `gct-b79`,
`gct-t5o`, `gct-khl`), and the fixtures of external includes carry a lockfile in their txtar
(`gct-x6m`), so the format is also the oracle's input for stubbed sources.

Forces:

- **Churn.** An edge is identified by its position in the including file. Adding one
  `include:` line renumbers every later edge, so a per-edge lockfile changes in places the
  change did not touch, and a reviewer cannot tell a new pin from a moved one.
- **What is recomputable.** Rule outcomes, expanded locations and the variables used are
  functions of the configuration and the `--context` file; the analysis recomputes them on
  every run. Only what lies outside the repository cannot be recomputed offline: the bytes of
  a remote URL, a ref-to-SHA resolution, a file or a tree of another project, a component
  resolution.
- **GitLab-visible failures.** `Project `p` reference `r` does not exist!` and an HTTP 404 on
  a remote include are errors GitLab reports. To reproduce them offline, the lock must record
  that a resolution failed and how, not only what succeeded.
- **Review and size.** A committed lockfile is read in merge requests. Embedding a 30 KiB
  template or a project tree listing in it makes the diff unreadable.
- **No new dependency** (CLAUDE.md): the format must be written and read with the standard
  library.
- **Determinism.** Two `lock` runs over the same inputs must write the same bytes, apart
  from a timestamp that comparisons exclude (`gct-b79` acceptance).

## Decision

1. **One entry per external request, keyed by the request, not by the edge.** A request is
   what a source is asked after variable expansion: a remote URL, a project file at a ref, a
   project tree at a SHA, a component address, a template name. Several edges making the same
   request share one entry. Edges, rule outcomes and expanded locations are recomputed on
   every run and shown by `includes`, which names the entry each edge used. This replaces the
   per-edge record of ADR-0005 decision 2; the rest of ADR-0005 stands.
2. **JSON, versioned, canonical.** The file is `.gitlab-ci-tool.lock` at the repository
   root, UTF-8 JSON written by `encoding/json` with two-space indentation, keys in a fixed
   order, entries sorted by `key` (bytewise) and a final newline. `lockfile_version` is an
   integer, `1` for this format. A reader refuses a version it does not know; a change that
   an older reader would misread increments it.
3. **Content lives beside the lockfile, addressed by its digest.** The exact bytes of every
   fetched file, and the path listing of every fetched tree, are stored once in
   `.gitlab-ci-tool/store/sha256/<64 hex digits>`; the entry holds only `digest` and `size`.
   Content is verified against its digest every time it is read; bytes that do not match are
   never used.
4. **Failures GitLab reports are recorded as outcomes.** An entry's `outcome` is `found` or
   one of a closed list of failures (`project-not-found`, `ref-not-found`, `file-not-found`,
   `http-status`, `component-error`, …) with the parameters GitLab's message needs. Transient
   failures (timeouts, connection errors, HTTP 5xx) are never locked: `lock` reports them and
   leaves the request unresolved.
   *2026-12-18 (owner decision, gct-f1m.12):* only failures GitLab would report with certainty
   are locked; HTTP 408, 425 and 429 count as transient, and a project an anonymous request
   cannot see or read is not resolved (`SRC013`), as ADR-0013 does for components.
5. **Comparisons exclude time.** `generated_at` and each entry's `resolved_at` are written for
   people and ignored by every comparison; `lock` does not rewrite a file whose other content
   is unchanged.
6. **Templates are pinned by the bundle, recorded for drift.** `template:` content always
   comes from the bundle vendored for the pinned GitLab version; the lock records the
   template's digest so that a pin change shows up as a stale entry instead of silently
   changing the analysed content.

The field-by-field format is specified in the `lockfile` capability of the OpenSpec change
`add-inputs-includes-lockfile`; the fields are:

| Level | Field | Type | Meaning |
|---|---|---|---|
| file | `lockfile_version` | integer | Format version, `1`. |
| file | `tool` | string | Version of the tool that wrote the file. Informational. |
| file | `gitlab` | object | `version`, `edition`, `commit` of the pinned GitLab profile the entries were resolved for. |
| file | `context_digest` | string or null | `sha256:<hex>` of the canonical `--context` file used, null without one. |
| file | `generated_at` | string | RFC 3339 UTC time of the last write. Excluded from comparisons. |
| file | `entries` | array | Entries sorted by `key`. |
| entry | `key` | string | Canonical request, unique in the file. |
| entry | `type` | string | `remote`, `project-file`, `project-tree`, `component`, `template`. |
| entry | `request` | object | The request's fields after variable expansion, per type. |
| entry | `outcome` | string | `found` or a recorded failure. |
| entry | `failure` | object | Parameters of a failure outcome; absent when `found`. |
| entry | `resolved` | object | Resolved identity per type (project path, SHA, path, version, …); absent on failure. |
| entry | `digest` | string | `sha256:<hex>` of the content; absent on failure. |
| entry | `size` | integer | Content length in bytes; absent on failure. |
| entry | `assumptions` | array of strings | Server checks assumed to pass offline (`download_code`). |
| entry | `resolved_at` | string | RFC 3339 UTC time of resolution. Excluded from comparisons. |

## Alternatives considered

1. **One record per include edge** (ADR-0005 as sketched). Rejected: lock churn on every
   unrelated edit, and it stores rule outcomes and expanded locations that the analysis
   recomputes anyway, so the two could disagree with no rule for which wins.
2. **Content inline in the lockfile** (base64 or block strings). One file to commit, but the
   file becomes a dump of other repositories that nobody can review, and a project tree
   listing alone can run to thousands of lines. Rejected.
3. **YAML instead of JSON.** Friendlier to read, but the tool has a Psych-compatible YAML
   *reader*, not a canonical writer, and writing YAML deterministically needs one. JSON is
   written by the standard library with a fixed key order. Rejected.
4. **Vendoring resolved files into the repository** (ADR-0005 alternative 3). Loses project,
   ref and SHA identity, which nested `local:` resolution needs. Still rejected.
5. **Locking transient failures** (a 503 as an outcome). Would make a passing analysis depend
   on a moment when the server was down. Rejected: only failures that GitLab would report the
   same way on a retry are locked.

## Consequences

- Adding an include adds an entry and nothing else; moving one changes nothing.
- `check` can reproduce GitLab's not-found and HTTP-status errors offline, with GitLab's
  messages, from recorded outcomes.
- A repository that commits the lockfile and the store analyses external includes in CI with
  the network off. The store must be committed with the lockfile; a missing object is a
  `SRC` diagnostic and an incomplete result, never a fetch.
- Fixtures of external includes carry the lockfile and the store objects in their txtar, and
  the oracle stubs GitLab's sources from the same files, so both sides read the same bytes
  ([ADR-0008](0008-oracle-strategy.md) is unchanged: the oracle still runs GitLab's code).
- Component version resolution (bead `gct-3i4`) only changes what `lock` writes in
  `resolved`; the format already holds the address as written and the version, reference and
  SHA it resolved to.
- `lockfile_version` must be incremented, and a reader for the previous version kept or a
  migration given, whenever a field changes meaning.

## Amendment 2026-12-18: masked variable values are never written (pending owner confirmation)

A request expanded from a variable the `--context` file marks `masked` would put the secret in
`key`, `request` and `resolved` of a committed file. Those fields hold GitLab's `MaskSecret`
form instead (`[MASKED]` followed by `x` up to the value's byte length), as every message
naming the location does; `check` looks entries up by the same masked form. Only `lock
--allow-network` uses the real value, for the request it sends. Consequence: two masked
values of the same byte length at the same place give the same key. Across runs, a lockfile
written with one value is read for the other, but the context digest changes with the value,
so the lockfile is stale (`SRC009`; `check --locked` refuses it, `lock` resolves it again).
Within one run (two masked variables in otherwise identical locations), the second request
is served the first one's entry and content; this is not detected.
