---
title: "ADR-0005: External includes are resolved through explicit sources and a lockfile"
description: "External includes are resolved through explicit sources and a lockfile, never implicitly over the network."
audience: contributors
---

# ADR-0005: External includes are resolved through explicit sources and a lockfile

- Status: accepted (2026-12-22, owner)
- Date: 2026-12-17

## Context

GitLab resolves includes against live server state
([research/includes.md](../research/includes.md)):

- `local` reads Gitaly blobs at the pipeline SHA, and wildcard `local` asks Gitaly to search
  files by regular expression;
- `project` resolves a ref to a SHA, checks `download_code` permission (plus EE policy
  exceptions), and reads blobs from another repository;
- `remote` performs HTTP GETs with retries, and GitLab may serve them from a URL-keyed,
  instance-wide cache with a TTL, so GitLab itself is not deterministic here;
- `template` reads from the GitLab *installation's* `lib/gitlab/ci/templates/`, so its
  content depends on the server version, not on the repository;
- `component` consults the CI/CD Catalog database (catalog resources, released versions,
  prerelease flags, path redirects, bundled components) before reading a repository;
- include paths are expanded with CI/CD variables that come from the server (instance, group
  and project variables, predefined variables);
- `include:rules` read variables, the repository tree (`exists`) and the pipeline diff
  (`changes`).

The brief requires "no hidden network requests", "offline operation where possible", and
"external dependencies must be explicit and reproducible".

## Decision

1. **All external content flows through a `source.Resolver` interface** with one
   implementation per origin. Nothing else in the engine performs I/O.

   | Source | Backing | Default |
   |---|---|---|
   | `worktree` | A local directory (the checkout) for `local` includes at the root project | on |
   | `gitrepo` | A local git repository, read at an explicit SHA (`git cat-file`, `git ls-tree`), for exact-SHA reads and wildcards | on when `--rev` is given |
   | `templates` | A template bundle vendored per supported GitLab version | on |
   | `lock` | Content-addressed store of previously resolved includes | on when a lockfile exists |
   | `http` | Remote includes over HTTP(S) | **off**; `--allow-network` |
   | `gitlab` | GitLab API for `project` and `component` (ref, catalog and permission resolution) | **off**; `--allow-network` plus a token |

2. **A lockfile (`.gitlab-ci-tool.lock`) records every resolved include edge**: raw spec,
   expanded spec, variables used, rule outcome and evidence, resolved identity (project, ref,
   SHA, path, catalog version, template GitLab version), and `sha256` of the content. In
   `--locked` mode any edge not in the lock, or any digest mismatch, is an error. This gives
   reproducible offline analysis in CI.

3. **Server-side facts are explicit inputs, never ambient**: CI/CD variables, predefined
   variables, application-setting limits (`ci_max_includes`, `max_yaml_size_bytes`, …),
   feature-flag states and `server_fqdn` come from a versioned *context file*
   (`--context`) with defaults taken from the pinned GitLab version. Unspecified facts are
   reported (an `info` diagnostic: "rule evaluated with CI_COMMIT_BRANCH unset") rather than
   silently guessed.

4. **Assumptions are recorded where GitLab would check something we cannot**: permission checks
   on `project:` and `component:` includes are assumed to pass offline, and the assumption is
   attached to the include edge so `includes` output shows it.

## Alternatives considered

1. *Fetch transparently from GitLab whenever an include is not local* — fastest path to
   "it works", but breaks determinism, makes CI runs depend on the network and on tokens, and
   hides which results came from where. Rejected; available only as the explicit `gitlab`
   source.
2. *Only support `local` includes* — simple and deterministic, but most real configurations
   use `template`, `project` or `component` includes, so the tool would be useless on them.
   Rejected.
3. *Vendor everything into the repository (copy includes into a `vendor/` directory)* —
   reproducible, but intrusive and lossy (it loses project/ref identity, which nested
   `local:` resolution depends on). The lockfile plus content store gives the same
   reproducibility while keeping identities.

## Consequences

- Every include edge has a stable identity and digest, which the provenance model reuses
  (`Document.Digest`, `IncludeEdge`).
- The tool can explain "this include came from the lock, resolved on <date> to <sha>".
- Templates must be vendored per supported GitLab version (about 134 files in
  `lib/gitlab/ci/templates/` at the pinned commit, plus EE `Security/` templates); this
  ties into the GitLab version pinning in [ADR-0007](0007-pin-upstream-gitlab-version.md).
- `include:rules` evaluation needs the same explicit context as job rules; the evaluation
  context schema is shared ([architecture.md](../architecture.md)).

## As built, 2026-12-22

The decision above stands as accepted; this section lists where what was built differs from the
text, without changing the decision.

Changed by a later decision:

- **What the lockfile records.** [Decision](#decision), point 2, records every include edge with its
  variables and rule outcome. [ADR-0014](0014-lockfile-format.md), decision 1, replaces this with one
  entry per external request; edges and rule outcomes are computed again on every run.
- **A fact the context does not give.** [Decision](#decision), point 3, reports it as `info`. That
  holds for a variable when the context has no `pipeline` (`LINT008`). Otherwise the
  [amendment of ADR-0009](0009-scope-config-processing-vs-pipeline-simulation.md#amendment-2026-12-22-what-the-context-file-holds-and-what-a-missing-fact-means-accepted-owner)
  leaves an include that reads an unknown fact undecided, with exit code 2.

Built differently:

- **More than one interface.** [Decision](#decision), point 1, sends all external content through
  `source.Resolver`. That interface serves the files of the analysed repository (the checkout, or
  a commit with `diff --rev`). Project, remote and component includes are read through
  `lock.Source` (`internal/source/lock`), and templates directly from the bundle
  (`internal/source/templates.go`). The `http` and `gitlab` sources are one package,
  `internal/source/online`, which only the `lock` command uses: no other command has
  `--allow-network`.
- **The token is optional.** The table of [Decision](#decision), point 1, requires one for the
  `gitlab` source. Without it, `lock` sends anonymous requests ([lock](../../reference/cli.md#lock)).
- **What `--locked` adds.** [Decision](#decision), point 2, makes a missing entry or a digest mismatch
  an error in `--locked` mode. Both are errors in every mode; `--locked` also refuses a stale
  lockfile or template entry ([Flags](../../reference/cli.md#flags)).
- **Settings and feature flags are command-line flags.** [Decision](#decision), point 3, puts them in
  the context file. They are given with `--setting` and `--feature-flag`
  ([Flags](../../reference/cli.md#flags)); the context file refuses a field for them.
- **No EE templates.** [Consequences](#consequences) counts the EE `Security/` templates in the
  bundle. It holds the 134 files of `lib/gitlab/ci/templates/` and nothing from `ee/`
  (`internal/source/templates`, `NOTICE`).
- **The date of a resolution is not shown.** [Consequences](#consequences) has the tool say when an
  include was resolved. `includes` shows the project, commit and file it came from
  ([includes](../../reference/output-formats.md#4-includes)); the date, `resolved_at`, is only in the
  lockfile.
