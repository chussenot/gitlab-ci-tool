---
title: Architecture decision records
description: The index of architecture decision records, one decision per page, with the context and the alternatives considered.
audience: contributors
---

# Architecture decision records

Each record states one decision, the forces behind it, the alternatives that lost
and the consequences. The format and when an ADR is required are set by
[ADR-0001](0001-record-architecture-decisions.md).

| ADR | Decision |
|---|---|
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions |
| [0002](0002-traceable-go-reimplementation.md) | Reimplement GitLab's semantics in Go, stage by stage, with an explicit upstream map |
| [0003](0003-provenance-carrying-value-tree.md) | A single immutable, provenance-carrying value tree is the core data model |
| [0004](0004-yaml-parsing-layer.md) | YAML layer: vendored libyaml port plus our own Psych-compatible constructor |
| [0005](0005-explicit-external-resolution.md) | External includes are resolved through explicit sources and a lockfile |
| [0006](0006-dual-diagnostics-model.md) | Diagnostics distinguish what GitLab reports from what the tool can tell you |
| [0007](0007-pin-upstream-gitlab-version.md) | Target one pinned GitLab version at a time, with explicit feature flags |
| [0008](0008-oracle-strategy.md) | Differential testing uses GitLab's own Ruby code as the primary oracle |
| [0009](0009-scope-config-processing-vs-pipeline-simulation.md) | Separate deterministic configuration processing from pipeline simulation |
| [0010](0010-origins-and-routes.md) | A derivation separates where a value was written from the route it took |
| [0011](0011-ruby-version-is-a-profile-setting.md) | The Ruby version is a profile setting, 3.3.14 by default |
| [0012](0012-json-schema-validated-keys.md) | Check JSON-schema-validated keys with a small json_schemer port over the pinned schemas |
| [0013](0013-component-version-resolution.md) | Resolve component versions as GitLab's code does at the pin, and lock the result |
| [0014](0014-lockfile-format.md) | The lockfile pins resolutions by request, in versioned JSON, with a content-addressed store |
| [0015](0015-decision-records-can-be-undecided.md) | A decision record can be undecided, gives its reasons, and names shadowed variables |
| [0016](0016-no-public-go-api-for-1-0.md) | Keep every Go package internal for 1.0 |
