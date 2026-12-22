---
title: "ADR-0007: Target one pinned GitLab version at a time, with explicit feature flags"
description: "Target one pinned GitLab version at a time, with feature flags made explicit."
audience: contributors
---

# ADR-0007: Target one pinned GitLab version at a time, with explicit feature flags

- Status: accepted (2026-12-22, owner)
- Date: 2026-12-17

## Context

GitLab's CI configuration semantics change every monthly release. Examples visible in this
study include new keywords, header `spec:include`, `inputs` rules, component bundles, and the
removal of old error messages such as "already included". Many behaviours are also gated by
feature flags and application settings whose defaults differ between self-managed instances
and GitLab.com.

Two facts from Phase 0:

- `github.com/gitlabhq/gitlabhq` is a **CE-only mirror** (no `ee/` directory) and was
  about two months behind (`19.6.0-pre`, 2026-10-23) when the canonical
  `gitlab.com/gitlab-org/gitlab` was at `19.8.0-pre` (2026-12-17). EE code changes
  configuration processing (`ee/lib/ee/gitlab/ci/config_ee.rb`,
  `ee/lib/ee/gitlab/ci/yaml_processor.rb`, EE entries such as `secrets`, `identity`,
  `dast_configuration`).
- GitLab has started extracting CI configuration code into a gem
  (`gems/gitlab-ci-config`, currently the expression lexer), so file locations will move.

## Decision

1. The canonical reference is **`gitlab.com/gitlab-org/gitlab`** (CE+EE), not the GitHub
   mirror.
2. The tool targets **one pinned upstream commit per minor release line** of the tool,
   recorded in `internal/gitlabversion` (commit, GitLab version string, date). Output and
   `--version` show the emulated GitLab version.
3. **Feature flags and application settings are explicit**: a generated table lists every
   flag and setting the engine consults, with its default at the pinned commit. Users
   override them in the context file (`feature_flags:`, `settings:`), for example to
   emulate GitLab.com.
4. **Re-pinning is a deliberate change**: the upstream map ([ADR-0002](0002-traceable-go-reimplementation.md))
   lists the affected Ruby files; the differential fixtures are re-recorded against the new
   version; [gitlab-compatibility.md](../../reference/gitlab-compatibility.md) is updated.
5. Supporting several GitLab versions at once is **out of scope** until there is demand.
   The design should not block it: version-dependent behaviour goes through the settings
   table, not through scattered `if` statements.

## Alternatives considered

1. *Track GitLab `master` continuously*: always current, but compatibility claims would
   never be stable and fixtures would churn. Rejected.
2. *Support every GitLab release*: maximum reach, multiplies the test matrix before the
   core works. Deferred.

## Consequences

- Compatibility statements are always "compatible with GitLab X.Y at commit Z for the
  features listed", which is honest and testable.
- A scheduled upstream-drift job is needed (see [testing.md](../testing.md)).
