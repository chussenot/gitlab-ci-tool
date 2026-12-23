# Spec Delta

## MODIFIED Requirements

### Requirement: A header is the first of two documents and holds spec
A file SHALL have a header exactly when it loads as at least two documents and the first is a mapping with the key `spec`; its content is then the last document. Only a file with a header SHALL be interpolated; in a file without one, `$[[ ]]` SHALL stay literal text and the extended view SHALL hold a `LINT` warning at the block.

#### Scenario: Header and content
- **WHEN** `a.yml` is `spec: {inputs: {name: {}}}`, then `---`, then `job: {script: echo $[[ inputs.name ]]}`, and is included with `inputs: {name: x}`
- **THEN** the merged `job.script` is `echo x` and no `TOOL` diagnostic is reported (fixture `header/spec-in-included-file`)

#### Scenario: One document with a spec key
- **WHEN** a file is the single document `spec: {inputs: {}}` and `job: {script: echo}`
- **THEN** the file has no header and `spec` is processed as a top-level key of the content (fixture `header/spec-without-separator`)

#### Scenario: Block without a header
- **WHEN** a file without a header holds `script: echo $[[ inputs.x ]]`
- **THEN** the value stays `echo $[[ inputs.x ]]`, the GitLab view is empty and the extended view holds a `LINT` warning (fixture `interp/block-without-spec-header`)

#### Scenario: Three documents
- **WHEN** a file is a header, then a document with job `job`, then one with job `other`
- **THEN** the content is the last document: `merged` holds `other` only (fixture `header/three-documents`)

#### Scenario: Header without content
- **WHEN** a file is `spec:\n  inputs:\n---\n`
- **THEN** the empty second document is dropped, the file has no header, and its content is `{spec: {inputs: null}}`

### Requirement: A job's inputs are typed as spec inputs are
A job's `inputs:` SHALL be at most 50 entries with the keys `default description options regex type`, a known `type`, a required `default` and at most 50 `options`, composed with `type` defaulting to `string`. The builder of `spec:inputs` SHALL check each default, with no value given, against its type, `options` and `regex`, messages reported as `jobs:<job> inputs <message>`, its ` input:` becoming `:`. A default the builder cannot decide SHALL be a `TOOL` diagnostic of feature `inputs.types`.

#### Scenario: Typed default
- **WHEN** job `job` has `inputs: {n: {type: number, default: 1}}`
- **THEN** the configuration is valid and no `TOOL` diagnostic is reported (fixture `keywords/kw-inputs-job-type-valid`)

#### Scenario: Wrong default
- **WHEN** job `job` has `inputs: {number_input: {type: number, default: not_a_number}}`
- **THEN** the GitLab view holds `` jobs:job inputs `number_input`: default value is not a number `` (fixture `keywords/keyword-other-d7458c21`)

#### Scenario: Default not decided
- **WHEN** job `a` has `inputs: {n: {type: number, default: 0.12345678901234567}}`
- **THEN** a `TOOL` diagnostic names the JSON coercion of the value, and `check` exits 2 (golden `check-inputs`)

#### Scenario: Missing default
- **WHEN** job `job` has `inputs: {env: {description: d}}`
- **THEN** the GitLab view holds `jobs:job:inputs:env must have a default value`
