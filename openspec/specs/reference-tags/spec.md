# reference-tags Specification

## Purpose

Resolves `!reference` tags against the configuration after includes and `extends`, as
GitLab's `Yaml::Tags::Resolver` does: values only, no array indexing, no flattening, with
GitLab's messages, and records both the tag site and the referenced value.

## Requirements

### Requirement: References resolve to the value at their path
A `!reference [k1, k2, ...]` value SHALL be replaced by the value found by looking up each segment as a mapping key in the configuration after `extends`. The referenced value SHALL itself be resolved first when it contains references. References may point into any file and at hidden entries defined before or after them.

#### Scenario: Reference to another job's script
- **WHEN** `.setup` has `script: [echo a]` and `job` has `script: !reference [.setup, script]`
- **THEN** `job.script` is `[echo a]`

#### Scenario: Reference to a value produced by extends
- **WHEN** `.b` gets `image` only through `extends: .a`, and `job` has `image: !reference [.b, image]`
- **THEN** `job.image` is `.a`'s image

### Requirement: Only values are resolved and nothing is flattened
References in mapping keys SHALL NOT be resolved. A reference inside a sequence SHALL be replaced by its value, leaving nested sequences nested.

#### Scenario: No flattening
- **WHEN** `job.script` is `[!reference [.setup, script], make]` and `.setup.script` is `[echo setup, echo more]`
- **THEN** `job.script` is `[[echo setup, echo more], make]` in the merged snapshot

### Requirement: Invalid references use GitLab's messages
A reference whose sequence is empty or holds a non-string, or that is a scalar or a mapping, SHALL fail with `!reference <inspect> is not valid`, `<inspect>` formatted as Ruby 3.4's `inspect`. A path that is missing, ends at null, passes through a sequence or a scalar SHALL fail with `!reference <inspect> could not be found`.

#### Scenario: Missing path
- **WHEN** a value is `!reference [.a, missing]`
- **THEN** the GitLab view holds exactly `!reference [".a", "missing"] could not be found`

#### Scenario: Array index
- **WHEN** a value is `!reference [.a, script, "0"]`
- **THEN** it fails with the could-not-be-found message, because sequences cannot be indexed

#### Scenario: False is a value
- **WHEN** the referenced value is `false`
- **THEN** the reference resolves to `false`

#### Scenario: Empty reference
- **WHEN** a value is `!reference []`
- **THEN** it fails with `!reference [] is not valid`

### Requirement: Circular references are detected
A reference that, directly or through other references, needs its own value SHALL fail with `!reference <inspect> is part of a circular chain`.

#### Scenario: Self-reference
- **WHEN** `j` has `script: !reference [j, script]`
- **THEN** the GitLab view holds `!reference ["j", "script"] is part of a circular chain`

### Requirement: Recovery replaces a failed reference with null
After a fatal reference error, the tool SHALL replace the failed reference with null, continue, and report further reference diagnostics in the extended view only. No reference tag SHALL remain in the tree after this stage.

#### Scenario: Two missing references
- **WHEN** two values reference missing paths
- **THEN** the GitLab view holds the first error only, the extended view both, and the referenced snapshot has null at both sites
