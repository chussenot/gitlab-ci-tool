# include-inputs Specification

## Purpose

Defines where an included file's inputs come from: the include entry's `inputs:`, the
pipeline inputs carried by the synthetic wrapper include, and the input definitions a header
pulls in with `spec:include` (`external/file/base.rb:147-166`,
`external/header/{processor,mapper/matcher}.rb`; [research/includes.md §4.2,
§7](../../../docs/explanation/research/includes.md)). Typing and interpolation are the
`interpolation` spec.

## Requirements

### Requirement: include:inputs are passed to the included file
The `inputs:` of an include entry SHALL be given to that file's interpolation as written, typed by the includer's YAML and not variable-expanded. The same file included twice with different inputs SHALL be interpolated and merged twice, in order. The include edge SHALL record the `inputs` node with its provenance, and `includes --format json` SHALL show it.

#### Scenario: Same file, two inputs
- **WHEN** the entry includes `job.yml` with `inputs: {name: a}` and again with `inputs: {name: b}`, and `job.yml` defines job `$[[ inputs.name ]]`
- **THEN** the merged configuration holds jobs `a` and `b` (fixture `inputs/include-two-includes-different-inputs`)

#### Scenario: Variables are not expanded in inputs
- **WHEN** an include passes `inputs: {name: $CI_COMMIT_REF_NAME}` and the context sets the variable
- **THEN** the input value is the literal text `$CI_COMMIT_REF_NAME` (fixture `inputs/include-expands-variable-in-input`)

#### Scenario: Inputs on the edge
- **WHEN** `includes --format json` runs on an entry including `job.yml` with `inputs: {name: a}`
- **THEN** that edge holds the input `name` with the position of its value (golden `includes-inputs-json`)

### Requirement: Pipeline inputs travel on the synthetic wrapper include
In `pipeline` mode the `inputs` of the `--context` file SHALL be the inputs of the synthetic `include: [{local: <entry>, inputs: …}]`, so the entry's header receives them; with no context inputs the wrapper SHALL carry none. In `lint` mode the entry SHALL receive no inputs.

#### Scenario: Root header with a context input
- **WHEN** `.gitlab-ci.yml` declares a required input `env` and the context gives `inputs: {env: prod}`
- **THEN** the configuration interpolates `prod` in `pipeline` mode (no recorded case: a case cannot give pipeline inputs; `TestContextInputs` in `internal/engine`)

#### Scenario: Lint mode gets no inputs
- **WHEN** the same configuration is checked with `--mode lint`
- **THEN** the GitLab view holds `` `env` input: required value has not been provided `` (fixture `inputs/string-no-default-required`)

### Requirement: spec:include matches only local, remote and project
`spec:include` SHALL accept only `local`, `file`, `remote`, `project`, `ref`, `integrity` and `cache`, and its locations SHALL go through the same normaliser, rules filter, location expander and variable expander as `include:`, then a matcher of `local`, `remote` and `project` only. Another key SHALL fail in the header entry, before the matcher. Errors SHALL be reported as interpolation errors of the declaring file.

#### Scenario: Template subkey refused
- **WHEN** `spec:include` holds `[{template: Bash.gitlab-ci.yml}]`
- **THEN** the GitLab view holds an error ending in `header:spec:include:include config contains unknown keys: template` (fixture `header/spec-include-template`)

#### Scenario: Accepted keys that no matcher takes
- **WHEN** `spec:include` holds `[{file: a.yml}]`
- **THEN** the GitLab view holds an error ending in ``does not have a valid subkey for header include. Valid subkeys are: `local`, `remote`, `project` `` (fixture `header/spec-include-file-key`)

### Requirement: A header include file holds only inputs
An included header file SHALL be loaded but not include-expanded, and SHALL hold only the key `inputs`; other keys SHALL fail with ``Header include file `x` contains unknown keys: `` followed by Ruby's `Array#inspect` of the keys. Header include files SHALL count toward `ci_max_includes` and appear in the include graph and in `includes` metadata.

#### Scenario: Inputs from another file
- **WHEN** `a.yml` has `spec: {include: [{local: inputs.yml}]}` and `inputs.yml` holds `inputs: {name: {default: x}}`
- **THEN** `a.yml` interpolates `$[[ inputs.name ]]` as `x` and `inputs.yml` is listed in `includes` (fixture `header/spec-include-local`)

#### Scenario: Unknown key in a header include file
- **WHEN** `inputs.yml` also holds `include: []`
- **THEN** the GitLab view holds an error ending in ``Header include file `inputs.yml` contains unknown keys: [:include]`` (fixture `header/spec-include-nested`)

### Requirement: Included input definitions merge under the inline ones and never repeat
The header files' `inputs` SHALL be deep-merged in order, then the inline `spec:inputs`, the inline definitions winning. An input name defined more than once across all of them SHALL fail with `Duplicate input keys found: <a>, <b>. Input keys must be unique across all included files and inline specifications.`

#### Scenario: Duplicate input
- **WHEN** `inputs.yml` defines `name` and the inline `spec:inputs` also defines `name`
- **THEN** the GitLab view holds an error ending in `Duplicate input keys found: name. Input keys must be unique across all included files and inline specifications.` (fixture `header/spec-include-same-input-twice`)

### Requirement: spec:include resolves in the declaring file's context
With `ci_spec_include_own_context` on (the pin's default), the locations of `spec:include` SHALL resolve against the project and SHA of the file that declares `spec:`, so a `local:` header include inside a remote or template file SHALL fail with ``Local file `x` does not have project!``. Turning the flag off SHALL give a `TOOL` until the caller's-context behaviour is ported.

#### Scenario: Local header include in a remote file
- **WHEN** a locked remote file declares `spec: {include: [{local: inputs.yml}]}`
- **THEN** the GitLab view holds an error ending in ``Local file `inputs.yml` does not have project!`` (fixture `header/spec-include-local-in-remote`)

### Requirement: Components cannot use spec:include
A component whose header has `spec:include` SHALL fail with ``Component `<address>` cannot use `spec:include`. This keyword is not supported in components``.

#### Scenario: Component with spec:include
- **WHEN** a locked component's header holds `spec:include`
- **THEN** the GitLab view holds that error (fixture `include-forms/component-spec-include`)

### Requirement: A list in a spec:include list is flattened
The items of a list nested in the `spec:include` list SHALL be read as items of that list, as GitLab's header entry flattens it. A list nested in the top-level `include` SHALL stay an error.

#### Scenario: Nested list
- **WHEN** `spec:include` holds `[[{local: other.yml}, [inputs.yml]]]`
- **THEN** the inputs of both files are declared (fixture `header/spec-include-nested-list`)

### Requirement: A blank string in spec:include is a location
`spec:include` SHALL be present when its flattened list holds an item, and a string SHALL be one item, blank or not. A blank string SHALL be the location `{"local": <string>}`, which no file class takes. That error SHALL come before those of the inputs and of the `$[[ ]]` blocks.

#### Scenario: Empty string and an undeclared input
- **WHEN** a file has `spec: {include: ''}` and its content reads `$[[ inputs.x ]]`
- **THEN** the one error ends in ``{"local":""}` does not have a valid subkey for header include. Valid subkeys are: `local`, `remote`, `project` `` (fixture `header/spec-include-blank-string`)

#### Scenario: Blank string beside inline inputs
- **WHEN** `spec` holds `include: ' '` and declares the input that the content reads
- **THEN** the error is the same, for `{"local":" "}` (fixture `header/spec-include-blank-string-and-inputs`)

#### Scenario: Empty list
- **WHEN** `spec` holds `include: []` and declares the input that the content reads
- **THEN** the input is interpolated (fixture `header/spec-include-empty-list-and-inputs`)
