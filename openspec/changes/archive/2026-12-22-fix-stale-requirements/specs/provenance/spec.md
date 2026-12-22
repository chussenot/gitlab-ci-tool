# Spec Delta

## MODIFIED Requirements

### Requirement: Every value has exactly one derivation
Every value node SHALL point to exactly one derivation with the stage that produced it, its position when it has one, the derivations of its inputs and of what it shadowed, detail, and one of these operations: `parse`, `coerce`, `alias`, `yaml-merge`, `duplicate-key`, `interpolate`, `input-default`, `include-merge`, `override`, `extends`, `reference`, `flatten`, `inject`, `default`, `inherit-variables`, `normalize`, `matrix-expand`. Derivations SHALL form a directed acyclic graph.

#### Scenario: Freshly parsed scalar
- **WHEN** a scalar is read from a file
- **THEN** its derivation is a `parse` with the scalar's position, lexeme, style and resolved tag, and no inputs

#### Scenario: Coerced boolean
- **WHEN** a value is written `on`
- **THEN** its derivation is `coerce`, with the original lexeme `on` and the rule applied, over a `parse` input

#### Scenario: Alias use
- **WHEN** a value is `*base`
- **THEN** its derivation is `alias` naming the anchor and the alias position, with the anchored value as input

#### Scenario: Duplicate key
- **WHEN** a mapping repeats key `a`
- **THEN** the value of `a` has a `duplicate-key` derivation whose shadowed list holds the earlier value

#### Scenario: Value inherited through extends
- **WHEN** `build` inherits `tags` from `.base-template` through `.go-template`
- **THEN** `build.tags` has an `extends` derivation naming the chain `.go-template` → `.base-template` with each base's position

#### Scenario: Resolved reference
- **WHEN** `job.script` is resolved from `!reference [.setup, script]`
- **THEN** its derivation is `reference`, positioned at the tag, with the referenced value's derivation as input, then the tag's own derivation

#### Scenario: Reference inherited through extends
- **WHEN** `.a.script` is `!reference [.x, script]` and `job` has `extends: .a`
- **THEN** the derivation of `job.script` reaches the `extends` derivation that carried the tag to `job`, and `explain`, `trace` and `where-used` show that `extends`, while the value's origins are still only where `.x.script` was written

#### Scenario: Reference to an inherited reference
- **WHEN** `.b.script` is `!reference [.a, script]`, `.c` has `extends: .b` and `job.script` is `!reference [.c, script]`
- **THEN** `explain job.script` shows both `!reference` tags and the `extends` that carried the inner one to `.c`, and `where-used` on either tag's line or on the `extends` line lists `job.script`, while its only origin is where `.a.script` was written

#### Scenario: One value reaching a key by two routes
- **WHEN** `job` has `<<: *t` and `extends: .t`, and `.t` (anchored `&t`) writes `image: alpine`
- **THEN** `job.image` records no `override`, its only origin is where `.t.image` was written, `explain` shows both the `<<` and the `extends` as routes, and `where-used` on the `<<` line and on the `extends` line each list `job.image`

### Requirement: Documents and include edges record why a file is in the configuration
Each loaded document SHALL record its kind (`root`, `local`, `project`, `remote`, `template` or `component`), its location as GitLab names it, its display path and the sha256 of its bytes. Each include SHALL record the including document, the position of the include item and its index in the include list.

#### Scenario: Include chain of a value
- **WHEN** a value is written in `templates/base.yml`, included by `templates/language.yml`, included by `.gitlab-ci.yml`
- **THEN** walking the include edges from its document yields `templates/base.yml` ← `templates/language.yml` (include[0]) ← `.gitlab-ci.yml` (include[0])

## REMOVED Requirements

### Requirement: The slice records ten operations
**Reason**: the later stages record seven more operations.
**Migration**: the full list and every scenario are in "Every value has exactly one derivation".
