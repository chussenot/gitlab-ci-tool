# entry-framework Specification

## Purpose

Defines how the entry stage builds, validates, composes and reports the typed
configuration, the way `lib/gitlab/config/entry/` does at the pinned GitLab: the node
lifecycle, gating, the format, location and order of messages, warnings, unknown keys,
value composition, and what happens where the tool does not implement a check.

## Requirements

### Requirement: A node is built, validated, composed and inherits in GitLab's order
Each entry node SHALL run, in order: its `:new` validations once its key and parent are set and before any child exists; the creation of its declared children, only when `:new` found no error and its value is a mapping; the composition of each child in creation order; its `:composed` validations; then inheritance where the node inherits.

#### Scenario: Composed checks do not see inherited entries
- **WHEN** a job's composed validation reads a key the job only inherits from `default:`
- **THEN** the validation sees the key as absent, because inheritance runs after it

### Requirement: The composed pass re-runs every validation, even on invalid nodes
The `:composed` validations SHALL discard the `:new` messages and re-run every validation without a context together with those declared for `:composed`, and SHALL run even on a node that was invalid at `:new`.

#### Scenario: Invalid bridge still runs its composed check
- **WHEN** `b: {trigger: other/project, foo: 1}` is a job
- **THEN** the errors are `jobs:b config contains unknown keys: foo` then `jobs:b config should contain either a trigger or a needs:pipeline`, because the trigger child was never created

### Requirement: A node invalid at construction hides its children's errors
A node whose `:new` validations report an error SHALL create no children, so no error of any descendant is reported until the node is fixed. `Jobs` SHALL follow the same rule: one unclassifiable job makes `jobs` invalid at `:new`, and no job is composed.

#### Scenario: One unclassifiable job hides another job's error
- **WHEN** the configuration is `{a: {stage: x}, b: {script: x, foo: 1}}`
- **THEN** the only error is `jobs a config should implement the script:, run:, or trigger: keyword`

#### Scenario: A job with a bad key hides its children
- **WHEN** a job has an unknown key and `timeout: 3600`
- **THEN** only the unknown-key error is reported for that job

### Requirement: Factories apply class and declared defaults
A child SHALL be created from its value when the value is not null. When the key is absent or its value is null, the child SHALL be unspecified: built from the declared or class default when one exists (composed and validated like any node, its value used by readers) and otherwise undefined (no value, no errors). An unspecified child SHALL NOT appear in its parent's value and SHALL NOT be inherited. A declared default of null SHALL NOT erase a class default.

#### Scenario: Null stage
- **WHEN** a job has `stage: null`
- **THEN** the job's stage value is `test` and `stage` counts as not defined by the job

### Requirement: Messages are located, humanised and lowercased as GitLab does
A validator message SHALL be `"<location> <Attribute> <message>"`, with no attribute for base errors, where the attribute is ActiveModel's `humanize` of the attribute name (underscores become spaces, then leading spaces, so also leading underscores, are stripped); the whole string SHALL then be lowercased with Ruby's Unicode `downcase`.

#### Scenario: Job name and attribute lowercased
- **WHEN** job `RSpec` has `allow_failure: 1`
- **THEN** the message is `jobs:rspec allow failure should be a hash or a boolean value`

### Requirement: Messages with a binary string have the encoding GitLab gives them
A message with an attribute SHALL be text even when it holds a non-ASCII `!!binary` string, because GitLab's I18n backend marks it as UTF-8; a base message and a location SHALL keep the encoding of what they hold, and a binary whole has only its ASCII letters lowercased. Where joining the location and the message, or lowercasing the text, makes Ruby raise, the outcome SHALL be the crash `diagnostics` specifies.

#### Scenario: Non-ASCII capital in a binary key
- **WHEN** job `job` has an unknown key `!!binary "w4lB"` (`Éa`)
- **THEN** the message is `jobs:job config contains unknown keys: éa` (fixture `keywords/binary-unknown-key-upper`)

#### Scenario: Binary key that is not UTF-8
- **WHEN** job `job` has an unknown key `!!binary "/w=="`
- **THEN** GitLab crashes on the message (fixture `keywords/binary-unknown-key-invalid-raises`)

### Requirement: An unclassifiable job's name is written with underscores
In the lowercased message `jobs <name> config should implement …`, the spaces of a name made only of `[a-z\s]` SHALL be replaced by underscores.

#### Scenario: Unclassifiable job with spaces in its name
- **WHEN** job `My Job` has only `stage: build` and another job is valid
- **THEN** the message is `jobs my_job config should implement the script:, run:, or trigger: keyword`

### Requirement: Messages built outside the validator keep their case
Messages GitLab builds outside the validator SHALL keep their case and their own location rule.

#### Scenario: Message outside the validator
- **WHEN** job `RSpec` has `only: 1`
- **THEN** the message is `jobs:RSpec:only has to be either an array of conditions or a hash`, in its original case

### Requirement: Locations are key paths without indexes
A node's location SHALL be the keys of its ancestors and its own key joined by `:`, the root's absent key dropped. A node without a key SHALL use its class name, humanised and lowercased; an array item SHALL use the item class name as its key. Entries that override their location (`retry`) SHALL use the override.

#### Scenario: Rule location
- **WHEN** the second rule of job `a` has `when: bogus`
- **THEN** the message is `jobs:a:rules:rule when unknown value: bogus`

#### Scenario: Caches location
- **WHEN** job `a` has five caches and the profile limit is 4
- **THEN** the message is `jobs:a:caches config no more than 4 caches can be created`

### Requirement: Errors are listed in GitLab's order and never de-duplicated
A node's errors SHALL be its own messages, followed by each child's errors in child creation order: declaration order for declared children, configuration order for user-named children and array items, and `jobs` last at the root. No message SHALL be removed for being a duplicate.

#### Scenario: Duplicated type check
- **WHEN** the configuration has `workflow: []`
- **THEN** `workflow config should be a hash` is reported twice

#### Scenario: Declaration order, not YAML order
- **WHEN** a job writes `timeout: 1` before `stage: 1`
- **THEN** the stage error is listed before the timeout errors

### Requirement: A node's own errors follow its validator declarations
A node's own messages SHALL be in the order of its validator declarations: the mapping check every configurable node has first, then the validations of included modules, then the class's own, then EE's. Validations are declared per class, so a class SHALL NOT run the declarations of its superclass.

#### Scenario: Several errors of one node
- **WHEN** job `a` has `image: {entrypoint: x}`
- **THEN** the messages are, in this order, `jobs:a:image name should be a string`, `jobs:a:image name can't be blank`, `jobs:a:image entrypoint should be an array of strings`

### Requirement: Unknown keys are reported by the enclosing entry
A key that an entry does not allow SHALL be reported once by that entry as `<location> config contains unknown keys: k1, k2`, keys in configuration order, and SHALL make the entry invalid at `:new`. Root-level keys SHALL be classified as jobs instead (entry-root spec). The allowed keys SHALL be those of the pinned EE edition.

#### Scenario: Misspelt job keyword
- **WHEN** job `build` has `imagee: alpine`
- **THEN** the message is `jobs:build config contains unknown keys: imagee`

### Requirement: Warnings are located, not lowercased, and repeat per holder
A warning SHALL be `"<location> <message>"` in its original case. A node's warnings SHALL be its own followed by its children's, and a node reached through inheritance SHALL report its warnings once per holder, like its errors. The entry stage SHALL NOT cap the number of warnings; the cap of 25 belongs to Lint.

#### Scenario: Rules without workflow rules
- **WHEN** job `a` ends its rules with `{when: always}` and the configuration has no `workflow:rules`
- **THEN** the warning is ``jobs:a may allow multiple pipelines to run for a single action due to `rules:when` clause with no `workflow:rules` - read more: https://docs.gitlab.com/ee/ci/jobs/job_troubleshooting.html#warning-job-may-allow-multiple-pipelines-to-run-for-a-single-action``

### Requirement: Shape-dispatched entries pick the first matching strategy
An entry with several shapes SHALL pick the first strategy whose condition holds, CE strategies before EE ones, and otherwise its unknown strategy, whose error is fixed text. The chosen strategy SHALL receive the same key, parent and metadata.

#### Scenario: Retry as a string
- **WHEN** a job has `retry: "2"`
- **THEN** the message is `retry config has to be either an integer or a hash`

### Requirement: A parent reads a child's value only when the child is valid
A node's value SHALL be its raw value when it has no children, otherwise the mapping of its specified and relevant children's values. A parent reading a child's value SHALL get nothing when the child is invalid and the default's value when the child is unspecified. Entry-specific values SHALL be those of the Ruby class.

#### Scenario: Invalid jobs entry
- **WHEN** any job is invalid
- **THEN** the composed jobs are null, as GitLab's `Config#jobs` is

### Requirement: Composed values point back at the tree
Every composed value SHALL be either the merged tree node it came from or a new node whose derivation is `normalize` (a value GitLab reshapes), `default` (a value inherited from `default:`), `inherit-variables` (a global variable a job receives) or `inject` (a value GitLab adds with no source), and every derivation SHALL pass `Derivation().Check()`. No composed value SHALL be copied out of the tree without a derivation.

#### Scenario: Image shorthand
- **WHEN** a job has `image: alpine`
- **THEN** its composed image is `{name: alpine}` with a `normalize` derivation whose input is the `alpine` node

### Requirement: Unimplemented keywords and checks produce TOOL diagnostics
A keyword or a check the tool does not implement (such as an Onigmo `regexp`, a CI expression construct it cannot decide, a value on which GitLab raises an exception, save the crash codes `YAML011`, `INC022`, `INC027`, `INC029`, `INC030`, `INC031`, `INP017`, `KEY018`, `KEY019` and `LOG017`) SHALL produce one `TOOL` diagnostic naming it at its position and make the result incomplete; the tool SHALL NOT guess its errors or its value.

#### Scenario: Keyword not implemented in a job
- **WHEN** job `a` has `secrets: {T: {gitlab_secrets_manager: {name: n}}}` and `stage: 1`
- **THEN** a `TOOL` diagnostic names `gitlab_secrets_manager`, `jobs:a:stage config should be a string` is reported as certain, and the result is incomplete

#### Scenario: Rule condition
- **WHEN** a rule has `if: '$X =~ /\C/'`
- **THEN** a `TOOL` diagnostic says the expression construct is not checked, and the result is incomplete

### Requirement: A skipped check makes only the diagnostics it gates uncertain
A `KEY` diagnostic SHALL be marked not certain when a skipped check belongs to the `:new` validation of one of its node's ancestors, or when the `:composed` validation producing it reads the skipped value; other `KEY` diagnostics SHALL stay certain.

#### Scenario: Skipped check in the job's own validation
- **WHEN** job `a` has `release: {tag_name: v, description: d, released_at: 2019W101, assets: {foo: 1}}`
- **THEN** a `TOOL` diagnostic names `released_at`, whose ISO 8601 form the tool does not parse, and the errors of `assets` are reported as not certain

### Requirement: Feature flags and settings come from the profile
Every server setting and feature flag an entry reads (`ci_max_caches_per_job`, the flags of research/entries.md §8) SHALL come from the GitLab profile, with upstream defaults, and be overridable with `--setting` and `--feature-flag`.

#### Scenario: Cache limit setting
- **WHEN** `--setting ci_max_caches_per_job=2` is given and a job has three caches
- **THEN** the message is `jobs:<job>:caches config no more than 2 caches can be created`

### Requirement: A string is blank when it holds only ASCII white space and null bytes
Where GitLab tests an entry's value with `blank?`, `present?` or `presence`, a string SHALL be blank when it is empty or holds only spaces, `\t`, `\n`, `\v`, `\f`, `\r` and null bytes, as the gem `fast_blank` says. A Unicode space, such as U+00A0, SHALL NOT be blank.

#### Scenario: No-break space
- **WHEN** a job has `image: {name: "\u00a0"}`
- **THEN** no error is reported (fixture `keywords/blank-nbsp-image-name`)

#### Scenario: Null byte
- **WHEN** a job has `image: {name: "\0"}`
- **THEN** the message is `jobs:job:image name can't be blank` (fixture `keywords/blank-null-byte-image-name`)
