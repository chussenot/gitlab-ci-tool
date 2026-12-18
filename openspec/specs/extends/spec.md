# extends Specification

## Purpose

Resolves `extends:` over the merged configuration as GitLab's `Config::Extendable` does,
with GitLab's order, limits and messages, and records for every inherited value which
bases it came through.

## Requirements

### Requirement: Bases are deep-merged in order under the job
For each top-level entry, in key order, that is a mapping with `extends:`, the tool SHALL resolve each base recursively, deep-merge the bases in the listed order, then deep-merge the entry's own mapping on top. `extends:` SHALL accept a string or an array of strings.

#### Scenario: Two bases
- **WHEN** `job` has `extends: [.a, .b]`, `.a` sets `image: a` and `tags: [x]`, `.b` sets `image: b`
- **THEN** `job` has `image: b` and `tags: [x]`

#### Scenario: Own value wins
- **WHEN** `job` extends `.a` and sets `image: own`
- **THEN** `job.image` is `own`

#### Scenario: Multi-level chain across files
- **WHEN** `build` in `.gitlab-ci.yml` extends `.go-template` from an included file, which extends `.base-template` from a nested include
- **THEN** `build` holds the keys of all three, the nearest definition winning

### Requirement: The extends key stays in the result
`extends:` SHALL remain in each extended entry after resolution, and hidden bases SHALL remain in the result.

#### Scenario: Merged output
- **WHEN** `job` extends `.base`
- **THEN** the `merged` snapshot still has `job.extends` and the `.base` entry

### Requirement: Extends errors use GitLab's messages
The tool SHALL fail with ``<key>: unknown keys in `extends` (<list>)`` for a missing base, ``<key>: invalid base hashes in `extends` (<list>)`` for a base that is not a mapping, ``<key>: nesting too deep in `extends` `` when a chain holds 12 `extends` (11 are accepted), and ``<key>: circular dependency detected in `extends` `` for a cycle.

#### Scenario: Unknown base
- **WHEN** `job` has `extends: .missing`
- **THEN** the GitLab view holds exactly ``job: unknown keys in `extends` (.missing)``

#### Scenario: Circular chain
- **WHEN** `.a` extends `.b` and `.b` extends `.a`
- **THEN** the GitLab view holds one circular-dependency message for the first entry GitLab reaches in key order

#### Scenario: Twelve extends
- **WHEN** a chain holds 12 `extends` (a job, then 11 bases that each extend another)
- **THEN** the GitLab view holds the nesting-too-deep message; with 11 `extends` the chain resolves

### Requirement: Reference tags are copied as opaque values
`!reference` tags in a base SHALL be copied unresolved by `extends`, and resolved afterwards against the extended configuration.

#### Scenario: Reference inside a base
- **WHEN** `.base` has `script: [!reference [.setup, script]]` and `job` extends `.base`
- **THEN** after `extends`, `job.script` still holds the reference tag

### Requirement: Recovery drops the broken edge
After a fatal `extends` error, the tool SHALL record it, drop the broken edge, continue resolving the other entries, and report every further `extends` diagnostic in the extended view only.

#### Scenario: Two unknown bases
- **WHEN** `a` extends `.x` and `b` extends `.y`, neither existing
- **THEN** the GitLab view holds only the error for `a`; the extended view holds both
