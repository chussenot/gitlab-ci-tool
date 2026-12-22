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
