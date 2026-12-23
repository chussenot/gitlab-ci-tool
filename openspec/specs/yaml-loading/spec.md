# yaml-loading Specification

## Purpose

Turns the bytes of one configuration document into the value tree GitLab's loader
(`MultiDocYaml`, `Psych.safe_load`, `deep_symbolize_keys`) would produce, with the same
values, key order, errors and limits, while recording the source position of every value.

## Requirements

### Requirement: Documents are split on GitLab's divider before parsing
Before parsing, the raw text SHALL be split on the divider `^---\s+` (a line starting with `---` followed by at least one whitespace character, which also consumes the next line's indentation) into at most three pieces. A blank first piece and blank pieces SHALL be dropped. Everything after the first document of the third piece SHALL be ignored.

#### Scenario: Divider at end of file without newline
- **WHEN** a file ends with `---` and no trailing whitespace
- **THEN** that `---` is not a divider

#### Scenario: Three documents without a header
- **WHEN** a file holds `a: 1`, `---`, `b: 2`, `---`, `c: 3`
- **THEN** the content is the first document `{a: 1}` and no error is reported

#### Scenario: Indented body after a leading divider
- **WHEN** a file is `---\n  a: 1\n  b: 2`
- **THEN** loading fails with `(<unknown>): mapping values are not allowed in this context at line 2 column 4`

#### Scenario: Errors after the first document of the last piece
- **WHEN** a file holds four documents and the fourth has a syntax error
- **THEN** the file loads without error

### Requirement: A leading directive piece is glued to the next piece
When the first piece holds only directives, comments and blank lines, it SHALL be joined to the next piece with `---` and a newline. Only `%YAML 1.1` SHALL be accepted; any other directive SHALL fail as GitLab does.

#### Scenario: YAML 1.1 directive
- **WHEN** a file is `%YAML 1.1\n---\na: 1`
- **THEN** the content is `{a: 1}`

#### Scenario: YAML 1.2 directive
- **WHEN** a file is `%YAML 1.2\n---\na: 1`
- **THEN** loading fails with `(<unknown>): did not find expected <document start> at line 1 column 1`

### Requirement: Plain scalars resolve by Psych's YAML 1.1 rules
Unquoted, untagged scalars SHALL resolve as Psych's `ScalarScanner` does: booleans `yes no on off true false` in any case, nulls `~` and `null` in any case and the empty scalar, integers with `,` and `_` separators, leading-zero octal, `0b` and `0x`, sexagesimal integers and floats, floats that need a dot, `.inf` and `.nan`, `:symbol`. Quoted scalars SHALL stay strings.

#### Scenario: YAML 1.1 booleans and numbers
- **WHEN** a mapping holds `a: On`, `b: 010`, `c: 1:20`, `d: 1,000`, `e: 1.10`, `f: 1e3`, `g: 08`
- **THEN** the values are `true`, `8`, `4800`, `1000`, `1.1`, the string `1e3` and the string `08`

#### Scenario: Quoted scalar
- **WHEN** a value is written `"on"`
- **THEN** it is the string `on`

#### Scenario: Unquoted date
- **WHEN** a value is written `2024-01-01`
- **THEN** loading fails with `Tried to load unspecified class: Date`

### Requirement: Explicit tags follow Psych's restricted loader
Standard tags SHALL convert as Psych does (`!!str`, `!!int`, `!!float`, `!!bool`, `!!binary`, `!!null`); `!!omap` fails with `Invalid YAML syntax`, as in production, where `active_support/ordered_hash` is loaded. An unknown local tag SHALL be dropped and its scalar re-resolved, even when quoted. A tag naming a class other than Symbol or Reference SHALL fail with `Tried to load unspecified class: <Class>`.

#### Scenario: Unknown local tag on a quoted scalar
- **WHEN** a value is written `!foo "yes"`
- **THEN** it is `true`

#### Scenario: Set tag
- **WHEN** a value is tagged `!!set`
- **THEN** loading fails with `Tried to load unspecified class: Psych::Set`

### Requirement: Anchors and aliases resolve within one document
An alias SHALL take the value of the most recent definition of its anchor in the same document; an alias before its anchor SHALL fail with `An alias referenced an unknown anchor: <name>`. An anchor on a `!reference` sequence SHALL NOT be registered. Anchors SHALL NOT cross files.

#### Scenario: Redefined anchor
- **WHEN** anchor `&a` is defined twice and `*a` follows both
- **THEN** the alias takes the second definition's value

#### Scenario: Anchor on a reference sequence
- **WHEN** a file holds `a: &r !reference [.x]` then `b: *r`
- **THEN** loading fails with `An alias referenced an unknown anchor: r`

### Requirement: Merge keys follow Psych's in-place semantics
A `<<` key whose key node is not tagged `!!str` SHALL merge in document order and in place: a mapping or alias value overwrites keys written above it; a sequence value merges its items so the earliest wins; any other value, or a sequence holding a non-mapping, SHALL stay a literal `<<` key.

#### Scenario: Explicit key before the merge
- **WHEN** a mapping is `{b: 2, <<: *base}` and `base` holds `b: 1`
- **THEN** `b` is `1`

#### Scenario: Sequence of aliases
- **WHEN** a mapping holds `<<: [*a, *b]` and both define `k`
- **THEN** `k` takes the value from `a`

#### Scenario: Scalar merge value
- **WHEN** a mapping holds `<<: *s` and `s` is a scalar
- **THEN** the mapping has a literal key `<<` holding that scalar

### Requirement: A reference tag as a merge value is an internal error
`<<: !reference [...]`, on which GitLab fails with an uncaught exception, SHALL produce an internal-error `TOOL` diagnostic.

#### Scenario: Merge of a reference
- **WHEN** a mapping holds `<<: !reference [.base]`
- **THEN** loading stops with `TOOL002`, which names the Ruby error, without a GitLab message, and `check` exits 3

### Requirement: Duplicate keys keep the first position and the last value
A key repeated in one mapping SHALL keep the position of its first occurrence and the value of its last, without an error in the GitLab view.

#### Scenario: Duplicated job key
- **WHEN** a mapping holds `a: 1`, `b: 2`, `a: 3`
- **THEN** the mapping is `{a: 3, b: 2}` in that key order

### Requirement: Keys keep their Ruby type and strings become symbols
String keys SHALL be symbolised; integer, float, boolean, null and complex keys SHALL keep their type. Keys `a` and `:a` SHALL collide, last value and first position winning. Inner keys of complex keys SHALL NOT be symbolised.

#### Scenario: Boolean key
- **WHEN** a mapping holds `on: x`
- **THEN** the key is the boolean `true`, distinct from the string key `"on"`

#### Scenario: Symbol collision
- **WHEN** a mapping holds `a: 1` then `:a: 2`
- **THEN** the mapping has one key `a` with value `2` at the first position

### Requirement: Raw size and depth are limited with GitLab's messages
A piece larger than the `max_yaml_size_bytes` setting (default 2 MiB) SHALL fail with `The provided YAML is too big` before it is parsed. Nesting deeper than `max_yaml_depth` (default 100, root container counted as 1) SHALL fail with `The parsed YAML is too big`.

#### Scenario: 100 nested arrays
- **WHEN** a mapping contains 99 nested arrays
- **THEN** it loads; with 100 nested arrays it fails with `The parsed YAML is too big`

#### Scenario: Setting override
- **WHEN** `--setting max_yaml_size_bytes=1000` is given and a piece is 1001 bytes
- **THEN** loading fails with `The provided YAML is too big`

### Requirement: The parsed-size limit is approximated and flagged uncertain
GitLab's parsed-size limit depends on Ruby's `memsize_of`. The tool SHALL approximate it, and any diagnostic of a result within the approximation's margin SHALL have `Certain` false. An alias bomb SHALL fail without expanding the aliases in memory.

#### Scenario: Alias bomb
- **WHEN** a document nests aliases so that its expansion has billions of nodes
- **THEN** loading fails with `The parsed YAML is too big`, in bounded time and memory

### Requirement: Loading errors use Psych's text and GitLab's rescue table
A syntax error SHALL read `(<unknown>): <problem> <context> at line <L> column <C>`, with the line relative to the piece, the context mark's position when there is one, and columns in characters. Text that looks like HTML, a top-level sequence or scalar SHALL give `Invalid configuration format`. Empty content SHALL load as `{}`.

#### Scenario: Error in the second document
- **WHEN** a file's second piece starts on file line 3 and has an unclosed flow sequence opened on the piece's line 2
- **THEN** the message ends with `at line 2 column <C>`, relative to the piece

#### Scenario: Top-level sequence
- **WHEN** a file is `- a\n- b`
- **THEN** loading fails with `Invalid configuration format`

#### Scenario: Only a comment
- **WHEN** a file holds only `# nothing`
- **THEN** its content is `{}` and no error is reported

### Requirement: Encoding is handled as GitLab does
A leading byte-order mark SHALL be stripped per piece. CRLF line ends SHALL behave as LF. A file that is not valid UTF-8, which GitLab converts from an encoding it guesses, SHALL NOT be converted: it SHALL give `YAML010`, which has no GitLab message and makes the result incomplete. Its message and position SHALL name the file, and the message SHALL give the byte offset of the first invalid sequence. A remote file is read by its charset instead (`external-includes`).

#### Scenario: Byte-order mark
- **WHEN** a file starts with a UTF-8 byte-order mark
- **THEN** it loads as if the mark were absent, and positions count from the first character after it

#### Scenario: Invalid UTF-8
- **WHEN** the entry file, or a local, project or component include, contains the byte 0xFF
- **THEN** loading stops with `YAML010` (not valid UTF-8), naming that file and the byte offset of the 0xFF byte, without a GitLab message, and the result is incomplete

### Requirement: A blank document or file holds only ASCII white space and null bytes
A document whose value is a string SHALL be dropped as blank only when the string holds nothing but ASCII white space and null bytes. The content of a file SHALL be empty for GitLab by the same rule. A Unicode space SHALL NOT be blank in either.

#### Scenario: First document of one null byte
- **WHEN** a file is `"\0"`, `---`, then a job
- **THEN** the job is the content (fixture `yaml/blank-document-null-byte`)

#### Scenario: First document of one no-break space
- **WHEN** a file is `"\u00a0"`, `---`, then a job
- **THEN** the error is `Invalid configuration format` (fixture `yaml/blank-document-nbsp`)

#### Scenario: File of null bytes
- **WHEN** an included local file holds only null bytes and white space
- **THEN** the error is ``Local file `ci/a.yml` is empty!`` (fixture `include/local-file-of-null-byte`)
