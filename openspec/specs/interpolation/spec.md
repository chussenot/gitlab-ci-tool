# interpolation Specification

## Purpose

Defines how one file's `spec:` header is detected and validated, how its inputs are typed and
checked, and how `$[[ ]]` blocks are interpolated, as `Gitlab::Ci::Config::Yaml::Loader` and
`Interpolation::Interpolator` do at the pin (`lib/gitlab/ci/config/yaml/`,
`lib/gitlab/ci/config/header/`, `lib/gitlab/ci/config/interpolation/`, `lib/ci/inputs/`;
[research/yaml-and-interpolation.md §C](../../../docs/explanation/research/yaml-and-interpolation.md)).
Fixture ids are `testdata/compat/<id>.txtar`; every message is GitLab's, byte-exact, and is
reported as `` `<location>`: <message> `` for an included file (`local-includes` spec).

## Requirements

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

### Requirement: The header schema is validated
The header root SHALL allow only `spec`; `spec` SHALL allow `inputs`, `include`, `component` and `description` (a string of at most 256 characters); `spec:component` SHALL be an array of `name`, `sha`, `version`, `reference`. Errors SHALL use the entry framework's messages with the location `header:spec…`, and header errors SHALL be reported before input errors.

#### Scenario: Unknown spec key
- **WHEN** a header holds `spec: {inputs: {}, foo: 1}`
- **THEN** the GitLab view holds an error ending in `header:spec config contains unknown keys: foo` (fixture `header/spec-unknown-key`)

#### Scenario: Description too long
- **WHEN** `spec:description` is 257 characters long
- **THEN** the GitLab view holds the recorded length error for `header:spec` (fixture `header/spec-description-too-long`)

### Requirement: Input declarations have GitLab's keys and limits
Each input SHALL allow only the keys `default`, `description`, `options`, `regex`, `type` and `rules`, SHALL have an alphanumeric name, and SHALL declare at most 50 `options`, none of them null; `rules` SHALL be exclusive with `options` and with `default`. Violations SHALL give the entry framework's messages.

#### Scenario: Too many options
- **WHEN** an input declares 51 options
- **THEN** the GitLab view holds an error ending in `cannot define more than 50 options` (fixture `inputs/options-too-many`)

#### Scenario: Null option
- **WHEN** an input declares `options: [a, null]`
- **THEN** the GitLab view holds an error ending in `options array cannot contain null values` (fixture `inputs/options-null`)

#### Scenario: Rules with default
- **WHEN** an input declares both `rules:` and `default:`
- **THEN** the GitLab view holds the recorded mutually-exclusive-keys error (fixture `inputs/rules-default`)

### Requirement: Input types and their options are checked
An input's `type` SHALL be `string` (the default), `number`, `boolean` or `array`; another type SHALL fail in the header entry with `header:spec:inputs:<name> input type unknown value: <type>`. `options` on a boolean input and `regex` on a non-string input SHALL fail with GitLab's messages.

#### Scenario: Unknown type
- **WHEN** an input `x` declares `type: object`
- **THEN** the GitLab view holds an error ending in `header:spec:inputs:x input type unknown value: object` (fixture `inputs/unknown-type`)

#### Scenario: Null type
- **WHEN** an input `x` declares `type: null`
- **THEN** the GitLab view holds an error ending in ``unknown input specification for `x` (valid types: array, boolean, number, string)`` (fixture `inputs/type-null`)

#### Scenario: Options on a boolean
- **WHEN** an input `x` declares `type: boolean, options: [true]`
- **THEN** the GitLab view holds `` `x` input: Options can only be used with string, number, and array inputs `` (fixture `inputs/options-boolean`)

#### Scenario: Regex on a number
- **WHEN** an input `x` declares `type: number, regex: ^1$`
- **THEN** the GitLab view holds `` `x` input: RegEx validation can only be used with string inputs `` (fixture `inputs/regex-on-number`)

### Requirement: Flagged header checks stay off at the pin
The 500-input limit and the input rules validator SHALL apply only when `ci_limit_spec_inputs_count` and `ci_validate_spec_input_rules` are on. Both are off at the pin; turning either on SHALL give a `TOOL` until its behaviour is ported.

#### Scenario: 501 inputs
- **WHEN** a header declares 501 inputs with the default profile
- **THEN** no error is reported for the count (fixture `inputs/count-over-500`)

### Requirement: An input's value is given, defaulted or required
An input's value SHALL be the value given for it, else its `default`; an input with neither SHALL fail with GitLab's required-value message. A value written in YAML SHALL keep its YAML 1.1 type (`1.10` is the number `1.1`, `on` is `true`).

#### Scenario: Required input missing
- **WHEN** an input `x` without default is not given
- **THEN** the GitLab view holds `` `x` input: required value has not been provided `` (fixture `inputs/string-no-default-required`)

#### Scenario: YAML 1.1 typing
- **WHEN** a `string` input is given `version: 1.10` in `include:inputs`
- **THEN** the interpolated value is `1.1` (fixture `inputs/include-yaml-typing`)

### Requirement: An input's value is coerced and checked against its type
A value SHALL be coerced as `Ci::Inputs` does (a string input by `to_s`; other types by parsing `to_s` as JSON, keeping the value when the parse fails) and checked against the type, failing with `` `<name>` input: provided value is not a number `` (and `a boolean`, `an array`), or `default value` when the default is wrong.

#### Scenario: Wrong type
- **WHEN** a `number` input `x` is given `abc`
- **THEN** the GitLab view holds `` `x` input: provided value is not a number `` (fixture `inputs/include-wrong-type-number`)

#### Scenario: Wrong default
- **WHEN** a `boolean` input `x` has `default: maybe` and is not given
- **THEN** the GitLab view holds `` `x` input: default value is not a boolean `` (fixture `inputs/boolean-string-default`)

### Requirement: options restrict input values
A value of a string, number or array input that is not in its `options` SHALL fail with GitLab's message for that type: the value in backticks for a string, `the allowed options` for a number, and the rejected items joined by `, ` for an array.

#### Scenario: String not in options
- **WHEN** a string input `x` with `options: [a, b]` is given `c`
- **THEN** the GitLab view holds ``` `x` input: `c` cannot be used because it is not in the list of allowed options ``` (fixture `inputs/include-option-not-allowed`)

#### Scenario: Number not in options
- **WHEN** a number input `x` with `options: [1, 2]` is given `3`
- **THEN** the GitLab view holds ``` `x` input: `3` cannot be used because it is not in the list of the allowed options ``` (fixture `inputs/options-number-default-out`)

### Requirement: regex restricts string values
A string value SHALL be matched against `regex` with RE2 semantics, unanchored; a mismatch SHALL fail with `` `<name>` input: provided value does not match required RegEx pattern `` (`default value` when the default fails), an invalid pattern with `` `<name>` input: invalid regular expression ``.

#### Scenario: Regex mismatch
- **WHEN** a string input `x` with `regex: ^v\d+$` is given `x1`
- **THEN** the GitLab view holds `` `x` input: provided value does not match required RegEx pattern `` (fixture `inputs/include-regex-mismatch`)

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

### Requirement: Input rules select options and defaults
An input with `rules` SHALL take the `options` and `default` of the first rule whose `if` is true, a rule without `if` matching always; `if` SHALL be evaluated by the expression language. An expression construct the tool does not implement SHALL give a `TOOL` naming it and make the result incomplete.

#### Scenario: First matching rule
- **WHEN** input `env` is `prod` and input `size` has rules `[{if: '$[[ inputs.env ]] == "prod"', default: large}, {default: small}]`
- **THEN** `size` is `large` (fixture `interp/input-rules-first-match`)

### Requirement: An input rule's if reads the inputs resolved before it
In an input rule's `if`, `$[[ inputs.x ]]` SHALL be the resolved value of an input declared before the rule's own, the value given for any other name, as written, and null when none is given; every variable but `$inputs` SHALL be null. An `if` that does not parse SHALL be a header error.

#### Scenario: Input declared later
- **WHEN** the first rule of input `size` has `if: '$[[ inputs.env ]] == null'` and input `env`, with default `prod` and no given value, is declared after `size`
- **THEN** that rule matches (fixture `inputs/rules-if-later-input`)

#### Scenario: Unknown input in a rule
- **WHEN** a rule's `if` reads an input that is not declared
- **THEN** it reads null and no error is reported (fixture `inputs/rules-if-unknown-input`)

#### Scenario: Rule that does not parse
- **WHEN** a rule of input `size` has `if: '$[[ inputs.env ]] =='`
- **THEN** the GitLab view holds `` `size` input: if invalid expression syntax `` (fixture `inputs/rules-if-syntax-error`)

#### Scenario: Array input in a rule
- **WHEN** a rule's `if` reads an input whose value is an array
- **THEN** a `TOOL` diagnostic names the input and `check` exits 2

### Requirement: Inputs must be a hash, declared and known
Given inputs that are not a hash SHALL fail with `Given inputs must be a hash`; inputs given to a file without a header with ``Given inputs not defined in the `spec` section of the included configuration file``; inputs not declared with `unknown input arguments: <a>, <b>` in the order given.

#### Scenario: Unknown input
- **WHEN** a file declaring input `a` is included with `inputs: {a: 1, b: 2, c: 3}`
- **THEN** the GitLab view holds `unknown input arguments: b, c` (fixture `header/spec-in-included-file-unknown-input`)

#### Scenario: Inputs without header
- **WHEN** a file without a header is included with `inputs: {a: 1}`
- **THEN** the GitLab view holds ``Given inputs not defined in the `spec` section of the included configuration file`` (fixture `inputs/include-inputs-to-file-without-spec`)

### Requirement: Blocks are found as GitLab's RE2 pattern finds them
A block SHALL be a match of `\$\[\[\s*(\S.*?\S)\s*\]\]` under RE2 semantics: it ends at the first `]]`, its data has at least two non-space characters, and `.` does not match a newline. Every mapping key and value SHALL be visited; Symbol values SHALL become strings in a file with a header; non-string scalars SHALL pass unchanged. `$[[ matrix.X ]]` SHALL be left for normalisation.

#### Scenario: One-character data
- **WHEN** a value is `$[[ a ]]`
- **THEN** it is not a block and stays literal (fixture `interp/block-bare-word`)

#### Scenario: Newline inside the data
- **WHEN** a value is `"$[[ inputs.\na ]]"`
- **THEN** it is not a block and stays literal (fixture `interp/block-newline`)

#### Scenario: Matrix block
- **WHEN** a header file holds `needs: [{job: build, parallel: {matrix: [{OS: $[[ matrix.OS ]]}]}}]`
- **THEN** the block is left for the normaliser (fixture `interp/matrix-context-in-lint`)

### Requirement: A whole-node block keeps the value's type
A string that is exactly one block SHALL be replaced by the value with its type (number, boolean, null, array, hash, `!reference`). A string item of an array that becomes an array SHALL be spliced into the parent array. A key MAY be interpolated and change type.

#### Scenario: Whole node keeps the integer
- **WHEN** `parallel: $[[ inputs.n ]]` and `n` is the number `3`
- **THEN** `parallel` is the integer `3` (fixture `interp/number-keeps-type`)

#### Scenario: Array spliced
- **WHEN** `script: [a, $[[ inputs.list ]], b]` and `list` is `[x, y]`
- **THEN** `script` is `[a, x, y, b]` (fixture `interp/array-spliced`)

### Requirement: A block inside a string renders the value with Ruby's to_s
A string holding more than one block or other text SHALL get each value rendered with Ruby's `to_s` at the profile's Ruby version: `""` for null, `["x", "y"]` for an array, `{"k"=>1}` for a hash under Ruby 3.3 and `{"k" => 1}` under 3.4. Inserted values SHALL be inserted literally and SHALL NOT be interpolated again.

#### Scenario: Array rendered inside a string
- **WHEN** `script: echo $[[ inputs.list ]]` and `list` is `[x, y]`
- **THEN** the value is `echo ["x", "y"]` (fixture `interp/array-in-string`)

#### Scenario: No re-interpolation
- **WHEN** input `x` is the string `$[[ inputs.y ]]`
- **THEN** the result holds the text `$[[ inputs.y ]]` (fixture `inputs/default-references-other-input`)

### Requirement: Access expressions read inputs and component data
An access SHALL be `inputs.<name>` or `component.<key>`, followed by at most four more `.key` segments and at most five `[i]` indexes, and at most 1024 bytes long. A malformed or failing access SHALL give GitLab's message for it, naming the expression.

#### Scenario: Unknown input in a block
- **WHEN** a header declares `a` and the content holds `$[[ inputs.b ]]`
- **THEN** the GitLab view holds ``unknown interpolation provided: `b` in `inputs.b` `` (fixture `interp/unknown-input`)

#### Scenario: Index out of bounds
- **WHEN** `list` is `[x]` and the content holds `$[[ inputs.list[3] ]]`
- **THEN** the GitLab view holds ``array index 3 out of bounds (size: 1) in `inputs.list[3]` `` (fixture `interp/array-index-out-of-range`)

#### Scenario: Too many indexes
- **WHEN** the content holds `$[[ inputs.l[0][0][0][0][0][0] ]]`
- **THEN** the GitLab view holds ``too many array indices in `inputs.l[0][0][0][0][0][0]` (maximum depth: 5)`` (fixture `interp/array-index-depth-limit`)

#### Scenario: Single segment
- **WHEN** the content holds `$[[ inputs ]]`
- **THEN** the GitLab view holds `invalid pattern used for interpolation. valid pattern is $[[ inputs.input ]]` (fixture `interp/block-single-segment`)

### Requirement: Blocks chain at most three of the pin's five functions
After the access, a block MAY chain at most three functions separated by `|` (`too many functions in interpolation block`), taken only from `truncate`, `expand_vars`, `posix_escape`, `split` and `default`. Any other function, `slugify` included, SHALL fail with ``no function matching `<expr>`: check that the function name, arguments, and types are correct``; an error inside one with ``error in `<name>` function: <message>``.

#### Scenario: Function absent at the pin
- **WHEN** the content holds `$[[ inputs.x | slugify ]]`
- **THEN** the GitLab view holds ``no function matching `slugify`: check that the function name, arguments, and types are correct`` (fixture `interp/fn-unknown`)

#### Scenario: Function on a non-string
- **WHEN** a number input is passed to `posix_escape`
- **THEN** the GitLab view holds ``error in `posix_escape` function: invalid input type: posix_escape can only be used with string inputs`` (fixture `interp/fn-posix-escape-number`)

### Requirement: Each function behaves as at the pin
`truncate(<offset>,<length>)` SHALL cut by characters (closing parenthesis optional); `expand_vars` SHALL expand `$A`, `${A}`, `%A%` from the context's variables, leave unknown ones and fail on a masked one; `posix_escape` SHALL be `Shellwords.shellescape`; `split('<sep>')` SHALL be last in the chain and drop empty parts; `default(<literal or inputs.x>)` SHALL replace null or `""`.

#### Scenario: Truncate
- **WHEN** `x` is `abcdef` and the content holds `$[[ inputs.x | truncate(2,3) ]]`
- **THEN** the value is `cde` (fixture `interp/fn-truncate`)

#### Scenario: Split not last
- **WHEN** the content holds `$[[ inputs.x | split(',') | truncate(0,1) ]]`
- **THEN** the GitLab view holds `split() must be the last function in a chain (it returns an array, not a string)` (fixture `interp/fn-chain-type-mismatch`)

#### Scenario: Masked variable
- **WHEN** the context marks `TOKEN` masked and the content holds `$[[ inputs.x | expand_vars ]]` with `x` = `$TOKEN`
- **THEN** the GitLab view holds an error ending in `masked variables cannot be expanded` (no recorded case: a case cannot mark a variable masked; `TestExpandVars` in `internal/interp`)

### Requirement: Component data is limited by spec:component
`$[[ component.<key> ]]` SHALL read only the keys listed in `spec:component`, from the component the file was resolved as (its lock entry: `name`, `sha`, `version`, `reference`); any other key SHALL be an unknown interpolation.

#### Scenario: Key not listed
- **WHEN** a component's header lists `[name]` and its content holds `$[[ component.sha ]]`
- **THEN** the GitLab view holds ``unknown interpolation provided: `sha` in `component.sha` `` (fixture `interp/component-key-not-listed`)

### Requirement: Interpolation limits are GitLab's
More than 10 000 blocks in a file SHALL fail with `too many interpolation blocks`; more than 500 000 visited nodes with `config too large`; a string node over 1 MiB with `config node too large`. The interpolated-size limit (10 × `max_yaml_size_bytes`, shared across files) SHALL NOT fail while `ci_limit_interpolated_config_size` is off.

#### Scenario: Too many blocks
- **WHEN** a header file holds 10 001 different blocks
- **THEN** the GitLab view holds `too many interpolation blocks` (fixture `interp/limit-too-many-blocks`)

### Requirement: Interpolation errors are selected and joined as GitLab does
Checks SHALL run in the order header, inputs, context, template, stopping at the first group that fails; the GitLab view SHALL hold the first three errors of that group joined by `, `, as one error of the file; the extended view SHALL hold each error with its position. Each error SHALL be an `INP` diagnostic.

#### Scenario: Four invalid blocks
- **WHEN** a header file holds four blocks reading undeclared inputs
- **THEN** the GitLab view holds only the first block's message, as GitLab's template stops at the first block that fails, and the extended view holds that one error (fixture `interp/errors-first-three`)

### Requirement: Interpolated values carry their two origins
An interpolated value SHALL have an `interpolate` derivation whose inputs are the template site, then the derivation of each input value used in order (`parse` at the include site, `input-default` at the header, or the context file for pipeline inputs); functions applied SHALL be in its detail; a spliced item SHALL keep its element's origin. Every derivation SHALL pass `Derivation().Check()`.

#### Scenario: Explaining an interpolated image
- **WHEN** `explain job.image` runs on `image: $[[ inputs.img ]]` included with `inputs: {img: alpine}`
- **THEN** it names the template line in the included file and the `inputs:` line in the includer (golden `explain-interpolated`)

#### Scenario: Default used
- **WHEN** an input takes its `default`
- **THEN** the value's derivation has an `input-default` input naming the header line

### Requirement: The size of options is Ruby's
The limit of 50 `options` of an input, in a header or in a job, SHALL apply to `options` of any type as Ruby's `size` counts them: the items of an array or a hash, the characters of a string or a symbol, the bytes of an integer. `options` without a `size` (a float, a boolean, a `!reference` in a header) SHALL be reported as a crash of GitLab (`INP017` in a header, `KEY019` in a job) in `pipeline` mode, and as not checked (`TOOL001`) in `lint` mode.

#### Scenario: A long string
- **WHEN** an input has `options` that are a string of 51 characters
- **THEN** GitLab's error ends in `cannot define more than 50 options` (fixture `inputs/options-long-string`)

#### Scenario: A float
- **WHEN** an input has `options: 1.5`
- **THEN** in `pipeline` mode the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `inputs/options-float-raises`)

### Requirement: The JSON coercion reads what GitLab's parser reads
A text SHALL be coerced as Oj reads it. A form feed is white space there, a null byte after the value ends the text, and any other character after it, or a control character before it, makes the text no JSON. A `!!binary` string of JSON gives text values. A text the tool cannot decide (a number with leading zeros, a comment before the value, JSON that is not valid UTF-8) SHALL be a `TOOL` diagnostic of feature `inputs.types`.

#### Scenario: Binary string of non-ASCII JSON
- **WHEN** an array input has `default: !!binary "WyLDqSJd"` (`["é"]`)
- **THEN** its value is the list of the text `é` (fixture `inputs/binary-value-json-non-ascii`; in a job, `keywords/binary-job-input-json`)

#### Scenario: Null byte after the value
- **WHEN** an array input has the default `[1]` followed by a null byte
- **THEN** its value is `[1]` (fixture `inputs/binary-value-json-lenient`)

#### Scenario: Another value after the value
- **WHEN** an array input has the default `[1][2]` as a `!!binary` string
- **THEN** the GitLab view holds `default value is not an array` (fixture `inputs/binary-value-json-refused-after`)

#### Scenario: Leading zeros
- **WHEN** a number input has the default `01` as a `!!binary` string
- **THEN** a `TOOL` diagnostic names the JSON coercion, and `check` exits 2 (recorded in `inputs/binary-value-json-lenient-numbers`)
