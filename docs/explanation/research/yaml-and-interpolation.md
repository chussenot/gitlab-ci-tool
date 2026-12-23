---
title: "YAML and interpolation"
description: "How GitLab loads YAML with Psych, resolves !reference and interpolates spec:inputs."
audience: contributors
---

# YAML loading, `!reference` and `spec:inputs` interpolation

> Research note, Phase 0. Reference: `gitlab-org/gitlab` @ `0f651619c804` (19.8.0-pre, 2026-12-17).
> `path:line` citations are relative to that repository unless marked **[psych]** (Psych gem source)
> or **[exp]** (the differential experiment in [`tools/yaml-divergence/`](../../../tools/yaml-divergence/)).
> Stage context: [processing-pipeline.md](processing-pipeline.md). Decision drawn from this note:
> [ADR-0004](../decisions/0004-yaml-parsing-layer.md).

**Already established elsewhere (not re-derived):** `Gitlab::Ci::Config#build_config` runs Yaml::Loader → External::Processor → Extendable → Yaml::Tags::Resolver → Stages → Entry::Root (`lib/gitlab/ci/config.rb:216-252`). This report covers the first box in full, the Resolver box, and the interpolation step that happens inside the first box.

**Legend:**
- ✅ = verified by running real GitLab code or Psych.
- 📖 = read from source only.
- ⚠️ = uncertain; the reason is stated.

**Toolchain I used:**
- Ruby 3.3.6 with Psych 5.1.2 and libyaml 0.2.5. Psych 5.2.2 was also installed side-by-side.
- activesupport 8.0.5.2 (the same version as GitLab's `Gemfile.lock`), re2 2.29.0, oj 3.17.8.
- Go 1.24.7 with these YAML libraries:
  - `gopkg.in/yaml.v3` v3.0.1
  - `go.yaml.in/yaml/v4` v4.0.0
  - `github.com/goccy/go-yaml` v1.19.2

**Ruby and Psych versions in production.** GitLab pins Ruby **3.4.13** (`.ruby-version`). `psych` is not in `Gemfile.lock`, so the version bundled with Ruby is used: Psych 5.2.2 with libyaml 0.2.5, verified in Slice 0 (§6). Across 90 corpus files the only difference between Psych 5.1.2 and 5.2.2 is the `0x_`/`0b_`/`0_` case (see §A4). Ruby 3.4 also changed `Hash#inspect` from `{"a"=>1}` / `{:a=>1}` to `{"a" => 1}` / `{a: 1}`. Measured on 3.3.6 and 3.4.13 (§6), it changes some error messages (§B2) and in-string interpolation of hashes (§C4).

---

## A. Low-level YAML loading

### A1. Call chain and where each guard lives

```
Ci::Config::Yaml::Loader#load / #load_uninterpolated_yaml   lib/gitlab/ci/config/yaml/loader.rb:19-41
  └─ Psych.add_tag('!reference', Tags::Reference)            loader.rb:60-66  (AVAILABLE_TAGS loader.rb:8)
  └─ Config::Loader::MultiDocYaml.new(content,               loader.rb:47-58
        max_documents: 2,                                    loader.rb:9
        additional_permitted_classes: [Reference],
        allowed_leading_directives: ['%YAML 1.1'],
        reject_empty: true, filename:).load!
       └─ documents: raw text split by /^---\s+/             lib/gitlab/config/loader/multi_doc_yaml.rb:9,43-53
            └─ Config::Loader::Yaml.new(chunk, ...)          lib/gitlab/config/loader/yaml.rb:18-47   (one per chunk)
                 raw bytesize check → BOM strip → YAML.safe_load(...) → rescue mapping
            └─ #load!  = load_raw!.deep_symbolize_keys       yaml.rb:53-62
  └─ Yaml::Result(config: [doc, doc, ...])                   lib/gitlab/ci/config/yaml/result.rb
  └─ Interpolation::Interpolator (only when a header exists) lib/gitlab/ci/config/interpolation/interpolator.rb:40-61
```

`build_config` loads the content twice:
1. `load_uninterpolated_yaml` reads the `spec` (`config.rb:222`).
2. `load` produces the interpolated content (`config.rb:227`).

Included files go through the same `Ci::Config::Yaml::Loader`, but without a `filename:` (`lib/gitlab/ci/config/external/file/base.rb:137,153`). Their Psych errors therefore read `(<unknown>): …`. Each error is then prefixed with the masked location: ``"`#{masked_location}`: #{content_result.error}"`` (`base.rb:110`). The only caller that passes a filename is `app/models/ci/catalog/components_project.rb:38` 📖.

### A2. The exact Psych call

```ruby
YAML.safe_load(config_to_parse,
  permitted_classes: [Symbol, *additional_permitted_classes],   # + Tags::Reference
  permitted_symbols: [],                                        # [] = any symbol allowed
  aliases: true,
  filename: filename)                                           # lib/gitlab/config/loader/yaml.rb:30-35
```

What this call implies:
- **`safe_load` uses `Psych::ClassLoader::Restricted`.** Untagged plain scalars go through `ScalarScanner#tokenize`. When the result would be a Date or Time, Psych asks the class loader for it, and the loader raises `Psych::DisallowedClass` (`"Tried to load unspecified class: Date"` / `"…: Time"`) ✅. Symbols are allowed, so `:foo` becomes a Ruby Symbol ✅.
- **`aliases: true`.** Anchors and aliases are allowed, with no limit on count or expansion. Psych builds shared object references, so an alias bomb does not blow up memory at parse time. GitLab catches it afterwards with `DeepSize` (§A7) ✅.
- **`!reference` resolution.** `Psych.add_tag` registers it globally in `Psych.load_tags`. `ToRuby#deserialize` / `visit_Psych_Nodes_Sequence` / `visit_Psych_Nodes_Mapping` then `allocate` a `Tags::Reference` and call `init_with(coder)` (**[psych]** `lib/psych/visitors/to_ruby.rb:51-62,132-143,164-166`). That call succeeds only because `Reference` is in `permitted_classes`.

### A3. Document splitting (MultiDocYaml) — the most surprising layer

GitLab does **not** use libyaml's multi-document support. It splits the **raw text** with a regex and parses each chunk as a separate YAML stream:

- **The regex is `MULTI_DOC_DIVIDER = /^---\s+/`** (`multi_doc_yaml.rb:9`).
  - In Ruby, `^` matches at the start of every line.
  - `\s+` consumes the newline **and the indentation of the next line**.
  - So the delimiter needs at least one trailing whitespace character. `---` at EOF with no newline is not a delimiter (`spec/lib/gitlab/config/loader/multi_doc_yaml_spec.rb:219`) ✅.
- **The split limit is `max_documents + 1` = 3 pieces** (`multi_doc_yaml.rb:44,82-84`).
  - A blank first piece (a file that starts with `---`) is dropped (`:50`).
  - Blank documents are removed because `reject_empty: true` (`:51`).
  - The 3rd piece can still contain further `---` lines. Psych parses only the first document of a stream, so everything after it is silently ignored ✅, **including syntax errors**: `a:1 --- b:2 --- c:3 --- d: [x` loads fine ([exp] `corpus-pos/fourdocs.yml`; `multi_doc_yaml_spec.rb:266-279`).
- **Leading directive.** If the first piece consists only of allowed directives, comments and blank lines (only `%YAML 1.1` is allowed), it is glued to the next piece with `---\n` (`:58-80`). That check also strips a BOM and enforces the size limit (`:66-68`).
- **`Yaml::Result` interpretation** (`lib/gitlab/ci/config/yaml/result.rb:25-41`):
  - `has_header?` is true when there are at least 2 docs, the first is a Hash, and it has the `:spec` key.
  - `content` is `@config.last` when there is a header, otherwise `@config.first || {}`.

Verified consequences ✅ (corpus 13*):

| Input | GitLab result | Plain libyaml/Psych |
|---|---|---|
| `--- a: 1\n--- b: 2` | 2 docs, content `{a: 1}` | `mapping values are not allowed in this context at line 1 column 6` |
| `a:1 / --- / b:2 / --- / c:3` (no header) | content = **first** doc `{a: 1}`; docs 2 and 3 ignored, no error | first doc |
| `spec:… / --- / b: 2 / --- / c: 3` | header + content = **last** doc `{c: 3}`; **`b: 2` silently dropped** | first doc |
| `spec:\n  inputs:\n---\n` (empty content) | empty doc rejected → 1 doc → `has_header?` false → the **header becomes the content** (`{spec: {inputs: nil}}`) | — |
| `---\n  a: 1\n  b: 2` (indented body) | `\s+` eats the first line's indentation → chunk `a: 1\n  b: 2` → `(<unknown>): mapping values are not allowed in this context at line 2 column 4` | parses fine |
| `%YAML 1.1\n---\na: 1` | OK | OK |
| `%YAML 1.2\n---\na: 1` | `(<unknown>): did not find expected <document start> at line 1 column 1` (the directive chunk is parsed on its own) | OK (libyaml 0.2.5 accepts 1.2) |
| `%TAG ! tag:x,2000:\n---\na: 1` | same `did not find expected <document start>` error → **`%TAG` is unusable in CI YAML** | OK |
| `spec: {}\n--- !test/content\njob: …` | the tag after `---` ends up as a node tag on the map and is ignored by Psych | first doc |
| `...` then a second doc | only the first doc; `...` is not a divider | |
| Syntax error in the 2nd doc on file line 4 | `… while parsing a flow sequence at line 2 column 11` — **line is relative to the chunk** | |
| Only a comment, only whitespace, empty, top-level `false`, top-level `{}` | 0 docs → content `{}`, **no error** (`false.blank?` is true) | |
| Top-level array or scalar | `Invalid configuration format` (NotHashError, `yaml.rb:55`) | |

**⚠️ Invalid UTF-8 crashes the loader** (the tool reports it as `YAML010`, without a GitLab message, and marks the result incomplete). If the content has the UTF-8 encoding but contains invalid bytes, `String#split` raises `ArgumentError: invalid byte sequence in UTF-8` **inside `MultiDocYaml#documents`**. That is outside the `rescue` in `yaml.rb:36-46`, so it is uncaught in the loader ✅ (checks_misc.rb). Binary-encoded (ASCII-8BIT) content gets through the split and fails in libyaml with `(<unknown>): incomplete UTF-8 octet sequence at line 1 column 1` ✅. Production callers convert a repository file first (§6, settled).

### A4. Scalar resolution: Psych's YAML 1.1 dialect

**[psych]** `lib/psych/scalar_scanner.rb:37-104` (5.2.2). Quoted scalars stay strings (`to_ruby.rb:64`). Untagged plain scalars go through `tokenize`. **Tagged** scalars, even quoted ones, are also tokenized unless the tag is `!str`, `!binary`, `!!str` or similar (`to_ruby.rb:65-76`). All rows below ✅.

| Category | Psych (GitLab) | YAML 1.2 Core (yaml.v3/v4) |
|---|---|---|
| Booleans | `yes no on off true false` in **any case** (`yES`, `tRUE`, `Off`) → bool. Matched by `/^(yes\|true\|on)$/i` and only when the string is ≤5 chars (`:43-56`). `y`, `n`, `Y` → string | only `true/True/TRUE/false/…` |
| Null | `~`, `null` in any case (`nUll`), empty, `!!null ''` | `nUll` → string |
| Int | Legacy regex (`:22-25`) allows **commas** and `_`: `1,000` → 1000, `1,2,3` → 123, `1_000` → 1000. `010` → 8, `-010` → -8, `0b101` → 5, `0x1F` → 31. `0o10` → **string**. `08`, `09` → **string**. Big integers become Bignum | `0o10` → 8; `08` → **float 8** (v3/v4); `1,000` → string |
| Sexagesimal | `1:20` → 4800, `1:20:30` → 4830, `12:30:00` → 45000, `-1:30` → -1800, `190:20:30.15` → 685230.15. `1:60` and `1:2:3:4` → string (`:81-92`) | all strings |
| Float | `FLOAT = /^[-+]?([0-9][0-9_,]*)?\.[0-9]*([eE][-+][0-9]+)?$/` (`:12`): **a dot is required, and the exponent needs a sign**. `1e3`, `1E3`, `1.5e3` → **string**. `1.0e+3` → 1000.0, `5.` → 5.0, `.5`, `1,000.5` → 1000.5, `1.10` → **1.1**, `.` → `"."`. `.inf`, `-.inf`, `.NaN` (any case) | `1e3` → 1000.0 |
| Timestamp/Date | `2024-01-01`, `2024-1-1`, `2024-02-30` (the date regex matches before validation), and `…T10:00:00Z` → **error** `Tried to load unspecified class: Date` / `Time`. `2024-13-01` → string | `time.Time` (v3/v4); goccy: string |
| Symbol | `:sym` → Symbol, `:"quoted sym"` → Symbol, `::double` → `:":double"`, `:1` → Symbol, `!ruby/sym bar` → Symbol. `':x'` (quoted) → string | strings |
| "Looks like a word" | Strings longer than 5 chars that match `^[^\d.:-]?[[:alpha:]_\s!@#…]+` short-circuit to string (`:43-44`). Note the multiline `^`/`$` in these Ruby regexes, e.g. `/\n/` → string | — |
| Psych 5.1.2 vs 5.2.2 | `p: 0x_` (also `0b_`, `0_`): **5.1.2 raises** `ArgumentError: invalid value for Integer(): "0x"` → GitLab `Invalid YAML syntax`. **5.2.2 returns strings** `"0x_"`, `"0b_"`, `"0_"`. This is the only corpus difference between the two versions | strings |

**Explicit tags** ✅:
- `!foo bar` → `"bar"`; `!foo 123` → 123; `!foo "123"` → **123**; `!foo "yes"` → **true**.
  - Unknown local tags are dropped and the value is re-tokenized, even when quoted.
- `!!int "5"` → 5; `!!int "010"` → 8; `!!int 0x1F` → 31; `!!float 1` → 1.0; `!!bool yes` → true.
- `!!str 123` → `"123"`; `!<tag:yaml.org,2002:str> 7` → `"7"`; `!!timestamp "x"` → `"x"`.
- `!!binary aGVsbG8=` → `"hello"` (ASCII-8BIT); `! 123` → 123.
- Rejected or odd tags:
  - `!!set` → `Tried to load unspecified class: Psych::Set`.
  - `!ruby/regexp`, `!ruby/object:X`, `!ruby/range` → `Tried to load unspecified class: Regexp` / `OpenStruct` / `Object` / `Range` (`ruby/check_ruby_tags.rb`). The Restricted class loader only permits Symbol and Reference.
  - `!!omap` → Hash locally. In production, `active_support/ordered_hash` is loaded, so the result is `ArgumentError` → `Invalid YAML syntax` (`spec/lib/gitlab/config/loader/yaml_spec.rb:84-111`; reproduced by requiring ordered_hash).

Block scalars (`|`, `|-`, `>`, `>-`) are always strings ✅. CRLF input behaves the same as LF ✅.

### A5. Merge keys (`<<`) — Psych semantics differ from the YAML merge spec

The logic is in **[psych]** `to_ruby.rb:343-380` (`revive_hash`). A key `'<<'` triggers a merge **if the key node's tag is not `tag:yaml.org,2002:str`**. The merge then runs **in document order**, in place:
- **Alias or Mapping value:** `hash.merge!(val)` (TypeError → keep `'<<'` as a normal key).
- **Sequence value:** merge the items in reverse order (so **the earliest item wins**), then `hash.merge!` the result.
- **Anything else:** keep it as a normal `'<<'` key.

Verified behaviour ✅ (07*, `checks_merge_edge.rb`):

| Case | Psych/GitLab | YAML spec / v3 / v4 | goccy |
|---|---|---|---|
| `{<<: *base, b: 2}` | b = 2 | b = 2 | b = 2 |
| `{b: 2, <<: *base}` (explicit key **before** the merge) | **b = 1** (the merge overwrites earlier keys) | b = 2 | b = 1 |
| `<<: [*a, *b]` | **a wins** | a wins | **b wins** ✗ |
| `<<: *a` then `<<: *b` (repeated key) | sequential, **b wins** | error `mapping key "<<" already defined at line 4` | error |
| `<<: *scalar` | literal key `'<<'` → `"scalar"` | error `map merge requires map or sequence of maps as the value` | error |
| `"<<": *a` / `'<<': *a` (quoted) | **merged** (the tag is still nil) | literal key | literal key |
| `!!str <<: *a` | literal key | literal key | parse error |
| `!foo <<: *a` | merged | — | — |
| `<<: [*a, scalar]` | TypeError → literal `'<<'` key holding the array | error | — |
| `<<: ~` | `'<<': nil` | — | — |
| flow `{<<: *x, a: 2}` | a = 2 | a = 2 | |
| `<<: !reference [x]` | **uncaught `NoMethodError` (`reverse_each` on Reference)**. NoMethodError is not rescued in `yaml.rb:36-46` → GitLab 500 ⚠️ (bug) | — | — |
| `<<: !reference {a: 1}` | TypeError → literal `'<<'` key holding a Reference | — | — |

The key order of the resulting Ruby Hash is document order. Merged keys keep their position from the first time they were inserted.

### A6. Duplicate keys, non-string keys, symbolization

- **Duplicate keys.** Psych does not complain; the **last value wins** and the key keeps the **first insertion position** (Ruby Hash semantics) ✅. yaml.v3, v4 and goccy all *error* on duplicates. yaml.v3 Node decoding keeps both pairs.
- **Non-string keys** keep their Ruby type ✅:
  - Integers: `1`, `010` → 8, big integers.
  - Floats: `1.5`.
  - Booleans: `true`/`on`/`yes` all collapse to `true` (last wins); `off`/`no` → false.
  - nil: `~`.
  - Complex keys: `? [a, b]` and `? {x: 1}`. Their inner keys are **not** symbolized.
  - A Date key → error.
- **Symbolization.** `load!` = `deep_symbolize_keys` (`yaml.rb:60-62`). ActiveSupport calls `key.to_sym rescue key`, so only Strings and Symbols become Symbols. Key `a:` and key `:a:` (already a Symbol) **collide**; the last value wins and the first position is kept ✅ (corpus 28).
- **Effect on `!reference` and job lookup.** Lookup uses Symbols (§B3), so an unquoted `1:` (Integer) or `on:` (`true`) is unreachable. `"1":` (quoted) is reachable.

### A7. Size and depth limits

| Limit | Where | Default | Message |
|---|---|---|---|
| Raw bytes per **chunk** | `yaml.rb:21,87-89` | `max_yaml_size_bytes` 2 MiB (`app/models/application_setting_implementation.rb:168`; DB default `db/structure.sql:14529`) | `The provided YAML is too big` |
| Leading-directive preamble bytes | `multi_doc_yaml.rb:66` | same | (falls through to a parse error) |
| Parsed "deep size" | `yaml.rb:53-54,91-97` → `gems/gitlab-utils/lib/gitlab/utils/deep_size.rb:44-76` | memsize ≤ `max_yaml_size_bytes` | `The parsed YAML is too big` |
| Depth | same; `with_nesting` counts the **root container as 1** | `max_yaml_depth` 100 (`application_setting_implementation.rb:169`) | `The parsed YAML is too big` |
| Total of all included content | `lib/gitlab/ci/config/external/mapper/verifier.rb:69-71` | `ci_max_total_yaml_size_bytes` 300 MiB (`application_setting_implementation.rb:60`) | `Total size of combined CI/CD configuration is too big` |

Verified ✅:
- A map with 99 nested arrays is OK; with 100 nested arrays it is "too big".
- `MAX_YAML_SIZE_BYTES=1000`:
  - raw text over the limit → "provided";
  - raw text under the limit but memsize over it → "parsed".
- The header and the content chunk are checked **separately**.
- The alias bomb (10a) gives `The parsed YAML is too big`. `DeepSize` keeps no visited set, so every alias occurrence is counted again (`deep_size.rb:44-67`).
- A cyclic alias (`&1 [hi, *1]`) gives the same message, via the depth limit.

⚠️ **`DeepSize` uses `ObjectSpace.memsize_of`.** That value depends on the Ruby version, VWA slot sizes and string embedding. Measured on Ruby 3.3.6:

| Object | memsize_of |
|---|---|
| String of ≤24 B | 80 |
| String of 100 B | 160 |
| String of 1000 B | 1041 |
| Hash with ≤8 entries | 160 |
| Hash with 9–10 entries | 544 |
| Array with ≤3 items | 40 |
| Array with 4–6 items | 200 |

Production runs Ruby 3.4, where these numbers may differ. An exact port is impossible; see the Implications section.

### A8. Error catalogue of the loading layer (all verbatim)

The rescue mapping is in `lib/gitlab/config/loader/yaml.rb:36-46`:
- **`Psych::SyntaxError` with HTML-looking input:** the first 512 chars, downcased, contain `<!doctype html` or `<html` (`:78-81`). The message becomes `(<file>): Invalid configuration format`, or `Invalid configuration format` when there is no filename.
- **Other `Psych::SyntaxError`:** `e.message`. Psych builds it as `"(#{file || '<unknown>'}): #{problem} #{context} at line #{line} column #{column}"`, with `[problem, context].compact.join(' ')`. The **line/column come from libyaml's *context_mark* when there is one** (**[psych]** `ext/psych/psych_parser.c:80-101`). They are **1-based** and **columns count characters**: `ééé = abc` → column 7 ✅. When libyaml has no context mark, the mark is zero, so the message says `line 1 column 1` even for a later error.
- **Other `Psych::Exception`:** `e.message`. Examples: `Tried to load unspecified class: Date`, `An alias referenced an unknown anchor: later`.
- **`ArgumentError`:** `Invalid YAML syntax`. Examples: `!!omap` with ordered_hash, and `0x_` on Psych 5.1.2.
- **Not rescued:** `NoMethodError` (`<<: !reference [x]`), and `ArgumentError` from `String#split` (invalid UTF-8, §A3).

Observed messages ✅:
- `(<unknown>): found character that cannot start any token while scanning for the next token at line 2 column 1` — tab indentation.
- `… at line 2 column 4` — `-\tb`. A tab after `key:` is fine.
- `(templates/bad.yml): mapping values are not allowed in this context at line 1 column 5` — with a filename.
- `(<unknown>): did not find expected ',' or ']' while parsing a flow sequence at line 2 column 11` — the line is relative to the chunk; the column points at the context mark `[`.
- `An alias referenced an unknown anchor: later` — alias before its anchor. **Anchors can be redefined; the later definition wins.**
- `Invalid configuration format` — top-level array or scalar, and HTML.
- `The provided YAML is too big` / `The parsed YAML is too big`.

These messages surface through `Gitlab::Ci::Config::RESCUE_ERRORS` (`lib/gitlab/ci/config.rb:22-26`), which includes `Gitlab::Config::Loader::FormatError` and `Yaml::Tags::TagError`.

### A9. Encoding

- **BOM.** Stripped by `EncodingHelper.strip_bom`, but **only if the chunk is valid UTF-8** (`yaml.rb:23-28`). Stripping happens per chunk, so a BOM at the start of the 2nd document is also stripped. libyaml itself also skips a leading BOM.
- **Windows-1252 / other encodings in the directive preamble.** Handled as described in `multi_doc_yaml_spec.rb:128`.
- **UTF-16.** Decoded by libyaml itself. (Older GitLab counted `%TAG` directives with a patch; it is absent at v19.7.0, §6.)

---

### A10. A tagged key in `merged_yaml`

In one run against a GitLab 19.7.0-ee container (2026-12-23), the CI Lint's `merged_yaml` had
the key `!ruby/string:ActiveSupport::EnvironmentInquirer production:` where other runs had
`production:`. Each link below was run on Ruby 3.3.14 and 3.4.13 with the gem versions GitLab
pins; `tools/oracle/test/runner_test.rb` keeps the first three, through GitLab's own code.

1. **A symbol keeps the string it was first made from.** `Rails.env.to_sym`, when no symbol
   `:production` exists yet, makes one whose `Symbol#name` is an
   `ActiveSupport::EnvironmentInquirer`, the class of `Rails.env`. A later
   `"production".to_sym` or literal `:production` gives that same symbol.
2. **The key of the dump is that string.** `merged_yaml` is
   `@config.deep_stringify_keys.to_yaml` (`lib/gitlab/ci/config.rb:193`). The keys of `@config`
   are symbols, and ActiveSupport 8.0.5.2 turns a symbol into a string with `Symbol#name`.
   Psych writes the class of a string that is not a plain `String` as a tag.
3. **Nothing else changes.** `Symbol#to_s`, which gives the name of a job
   (`lib/gitlab/ci/yaml_processor.rb:211`), returns a plain `String`; the tagged string is
   equal to the plain one and has the same hash. Only keys are tagged, at any depth; a value
   (`needs: [production]`) is not.
4. **GitLab makes the symbol that way when it starts.** `config/application.rb:26` calls
   `Bundler.require(*Rails.groups)`: `Rails.groups` holds `Rails.env`, and Bundler calls `to_sym`
   on each group. With the recorder's gems, no `:production` existed before that call, and the
   symbol was the tagged one after it.
5. **Garbage collection decides whether it stays.** Such a symbol is collected once nothing
   refers to it, and the next `:production` is then made from a plain string. If code with a
   literal `:production` is loaded first (`config/initializers/900_gem_gitlab-utils.rb:7`, for
   example), the symbol is kept as it is until the process ends. Both outcomes were produced,
   with a collection and without one before the literal.

So a process either tags every key `production` or none. The run agrees. Five compared cases
have such a key: three were reported as different, and the other two (`OpenShift`,
`Auto-DevOps`) fall under the rule `predefined-variables`, which hides a difference. That rule
applied to 3 cases in this run and to 1 in the runs around it.

Not proven: that the boot of a real GitLab takes this path. It was not traced, so what kept the
symbol alive in that one run is inferred.

It is not Ruby's table of frozen strings: a frozen `EnvironmentInquirer`, `-Rails.env` and
`Rails.env` as a hash key each left the next plain `"production"` key plain.

## B. `!reference` tags and the Resolver

### B1. Construction at load time

`Tags::Base#init_with` stores `{tag:, style:, seq:, scalar:, map:}` from the Psych coder (`lib/gitlab/ci/config/yaml/tags/base.rb:21-29`). Depending on the node kind, one of `seq`, `scalar` or `map` is populated. The object is opaque until the Resolver runs:
- It survives `deep_symbolize_keys`.
- It survives External::Processor (the include merging).
- It survives Extendable (`extends:` deep-merge).
- `deep_dup` copies it (`resolver.rb:16`).

**Anchors on a `!reference` *sequence* are never registered.** `visit_Psych_Nodes_Sequence` returns early for load tags, without calling `register` (**[psych]** `to_ruby.rb:132-143`). So `a: &r !reference [.x]` followed by `b: *r` fails with `An alias referenced an unknown anchor: r` ✅. Anchors on scalar and map references do work ✅ (14g, 14h).

### B2. Validation and messages

From `lib/gitlab/ci/config/yaml/tags/reference.rb` and `base.rb`:
- **Validity** (`reference.rb:16-19`): `seq` must be a non-empty Array whose items are all Strings.
- **Invalid** (`base.rb:65`): `"#{tag} #{(scalar.presence || map.presence || seq).inspect} is not valid"`. Observed ✅:
  - `!reference "str" is not valid`
  - `!reference [] is not valid` (both for `!reference []` and for a bare `!reference`)
  - `!reference [1] is not valid`
  - `!reference [["x"]] is not valid`
  - `!reference [".a", "s", 0] is not valid`
  - `!reference {"b"=>"c"} is not valid` — ⚠️ on Ruby 3.4 this becomes `{"b" => "c"}`.
- **Circular** (`base.rb:61`): `"#{tag} #{seq.inspect} is part of a circular chain"`, e.g. `!reference ["j"] is part of a circular chain` ✅.
- **Missing** (`reference.rb:45`): `"#{tag} #{seq.inspect} could not be found"`, e.g. `!reference [".a", "missing"] could not be found` ✅.

All of these are `Tags::TagError` subclasses (`lib/gitlab/ci/config/yaml/tags.rb:8`) and become config errors.

### B3. Resolution semantics

From `lib/gitlab/ci/config/yaml/tags/resolver.rb` and `reference.rb` ✅:
1. **What it walks.** `Resolver.new(config)` deep-dups the **whole merged config**, i.e. after includes and `extends`. `to_hash` walks Arrays with `map` and Hashes with **`transform_values`** (`resolver.rb:23-32`). **Keys are never resolved.** `? !reference [a] : v` stays an unresolved Reference used as a Hash key ✅.
2. **Path lookup.** The path is `seq.map(&:to_sym)` (`reference.rb:24-26`), looked up with `resolver.config.dig(*location)` (`:38-42`). `resolver.config` is the deep-dup'd, **unresolved** tree:
   - An index segment `'0'` on an Array → `Array#dig(:"0")` → TypeError → **could not be found**. Indexing into arrays is impossible.
   - A path *through* a scalar → TypeError → could not be found.
   - A path *through* another Reference (Reference has no `#dig`) → could not be found.
   - A reference to a node that **is** a Reference works: it is resolved recursively (`reference.rb:31`, `resolver.deep_resolve(object)`).
3. **Null vs false.** A nil value at the path → could not be found (`reference.rb:33`); `false` is OK (`spec/lib/gitlab/ci/config/yaml/tags/reference_spec.rb:138-163`).
4. **Memoization.** A per-object state machine (`base.rb:35-44`): `in_progress` → circular-chain error, `done` → cached value. Because of `deep_dup`, a reference object is shared only if the same Ruby object appears twice in the dup'd tree. That happens through YAML aliases of a container that contains a reference.
5. **No flattening in the Resolver.** `[!reference [.a, script], "echo b"]` resolves to `[["echo a"], "echo b"]` ✅ (`spec/lib/gitlab/ci/config/yaml/tags/resolver_spec.rb:13-46`). Flattening happens later, in individual entries:
   - `script`/`before_script`/`after_script`: `lib/gitlab/ci/config/entry/commands.rb:13-20` (MAX_NESTING_LEVEL = 10, `Array(@config).flatten`). The validator message is `should be a string or a nested array of strings up to 10 levels deep` (`lib/gitlab/config/entry/validators.rb:390-401`).
   - `stages`: `entry/stages.rb:13-24`.
   - `rules`: `entry/rules.rb:16` (`[super].flatten`).
   - `ComposableArray`: `entry/composable_array.rb:25`.
   - `processable.rb:41`.
   - Docs: `doc/ci/yaml/yaml_optimization.md:400-520` list which keywords accept `!reference` as array items.
   - **This list is exactly where a reimplementation must flatten.**
6. **Ordering.** The Resolver runs after includes and extends (`config.rb:237-246`). A `!reference` can therefore point:
   - into another file;
   - at keys produced by `extends:` merging;
   - at hidden `.keys` defined anywhere, before or after the reference (`reference_spec.rb:125-136`, `resolver_spec.rb:100-120`).
7. **References that arrive through inputs.** A Reference object passed as an input value is **not** resolved by interpolation. For `array` inputs it passes through untouched and is resolved later against the merged config. For `string` inputs it is stringified, giving `#<Gitlab::Ci::Config::Yaml::Tags::Reference …>`. For `number` and `boolean` inputs it causes a type error. See `spec/lib/gitlab/ci/config/interpolation/interpolator_spec.rb:16-78` and `doc/ci/inputs/_index.md:172-232`. Inputs cannot be used *inside* a `!reference` path (`doc/ci/yaml/yaml_optimization.md`).

---

## C. Interpolation, inputs and the header

### C1. When interpolation happens at all

- **No header → no interpolation.** `Interpolator#interpolate!` returns `config.content` unchanged when `!config.has_header?` (`interpolator.rb:49`). `$[[ inputs.x ]]` then stays **literal text** ✅.
- **Inputs without a header** fail with ``Given inputs not defined in the `spec` section of the included configuration file`` (`:44-47`).
- **Inputs that are not a Hash** fail with `Given inputs must be a hash` (`:42`).
- **Order of checks** (`:51-56`): header entry errors → input errors → context errors → template errors.
- **Reported errors:** only the **first 3**, joined with `, ` (`:37`).
- **On success,** the result is `template.interpolated.to_h.deep_symbolize_keys` (`:60`).

### C2. Header schema

Under `lib/gitlab/ci/config/header/`:
- **Root:** only `spec` is allowed (`root.rb:18`).
- **`spec`** (`spec.rb:11-19`): `inputs`, `include`, `component`, `description` (a String of ≤256 chars).
  - `spec:include` is processed by `External::Header::Processor`, which pulls in input definitions from other files (`interpolator.rb:85-99`).
- **`spec:component`** (`component.rb:16`): an array drawn from `name sha version reference`. It controls which `$[[ component.* ]]` values are visible (`interpolator.rb:127-129`).
- **`spec:inputs`:**
  - At most 500 inputs, under FF `ci_limit_spec_inputs_count` (`header/inputs.rb:10`): `cannot declare more than 500 inputs`.
  - Each input (`header/input.rb:14-25`, `lib/gitlab/ci/config/entry/base_input.rb:13-38`) allows the keys `default description options regex type rules`.
  - The key must be alphanumeric (`validators.rb:465-473`): `must be an alphanumeric string`.
  - At most 50 options: `cannot define more than 50 options`; also `options array cannot contain null values`.
  - `rules` is mutually exclusive with `options` and with `default`.
  - Rule errors: `rule must define 'options' with at least one value and a 'default'`, `default '<v>' must be one of the options`, `rule[<i>] references undefined inputs: …`, `circular dependency detected` (FF `ci_validate_spec_input_rules`).

### C3. Input values (`lib/ci/inputs/`)

- **Types** (`builder.rb:15-20`): `array`, `boolean`, `number`, `string`. No `type` means string. Unknown types fail with ``unknown input specification for `<name>` (valid types: array, boolean, number, string)`` (`builder.rb:115`).
- **Where values come from:**
  - `include: … inputs:` — YAML already typed by Psych. **YAML 1.1 typing leaks into inputs**: `version: 1.10` → Float 1.1, `on` → true, `010` → 8.
  - Pipeline-level inputs: API, trigger, schedule, or the root `.gitlab-ci.yml` header.
  - The spec `default:`.
- **Coercion** (`base_input.rb:228-236`): `Gitlab::Json.parse(value.to_s)`, falling back to the original value on error. For strings it is `value.to_s` (`string_input.rb:55-57`).
- **Type errors:**
  - `` `<name>` input: provided value is not a number `` (`number_input.rb:16`), and likewise `…is not a boolean` / `…is not an array`.
  - When the default is the culprit, `provided` becomes `default`.
- **Other errors:**
  - Missing required input: `` `<name>` input: required value has not been provided `` (`base_input.rb:37,224-226`).
  - Options: `` `<v>` cannot be used because it is not in the list of allowed options `` (string). The number variant says `the allowed options` (`number_input.rb:25`). The array variant is `"x, y cannot be used because it is not in the list of allowed options"`.
  - Regex (RE2): `provided value does not match required RegEx pattern` or `invalid regular expression` (`string_input.rb:49-51`).
  - Unknown inputs: `unknown input arguments: a, b` (`interpolation/inputs.rb:41`).
  - Mis-applied keys: `Options can only be used with string, number, and array inputs` and `RegEx validation can only be used with string inputs` (`base_input.rb:210,217`).
- **Defaults that reference other inputs** (`$[[ inputs.other ]]` inside a `default:`) are interpolated only under FF `ci_inputs_default_interpolation`. That flag is beta, default **false**, and checked against the pipeline project (`interpolator.rb:106-111`). Related limits and errors:
  - There is no `default_interpolator.rb` at v19.7.0, hence no 10240-byte cap on interpolated defaults and none of the messages that file carried (checked against the v19.7.0-ee tree).
  - Dependency cycles: `circular dependency detected between inputs` (`builder.rb:8`).
- **Rules-driven defaults:** the first matching `if:` wins (`rules_evaluator.rb`).

### C4. The template walk (`interpolation/config.rb`, `template.rb`)

- **Block syntax.** `BLOCK_REGEXP = '(?<block>\$\[\[\s*(?<data>\S{1}.*?\S{1})\s*\]\])'`, evaluated by **RE2** (`template.rb:12`):
  - Lazy match: a block ends at the first `]]`.
  - The data must be at least 2 non-space chars, so `$[[ a ]]` is **not** a block ✅.
  - No spaces are needed: `$[[inputs.s]]` works ✅.
  - In RE2, `.` does not match a newline ✅:
    - `"$[[\ninputs.a\n]]"` **is** a block, because the newlines are consumed by `\s*`.
    - `"$[[ inputs.\na ]]"` is **not** a block and stays literal.
- **Walk** (`config.rb:95-143`):
  - Every Hash **key and value** is visited (keys too: `config.rb:114-127`).
  - **Symbols are converted to Strings** before matching (`config.rb:103-104`). Because the template runs on the symbolized content, all keys become Strings and are re-symbolized at the end. Side effect ✅: **Symbol *values* (`x: :foo`) become the String `"foo"`, but only in files that have a header.**
  - Non-strings (Integer, true, nil, Reference) pass through unchanged.
- **Whole node vs inside a string.** A node is "inside a string" when it has more than one block or its length differs from the block's length (`template.rb:156-158`):
  - **Whole node:** `block.value` with its type preserved. Integer, Float, true/false, nil, Array, Hash and Reference objects can all replace a string node ✅.
  - **Inside a string:** `block.value.to_s` (`template.rb:106-121`), so Ruby formatting leaks into the config ✅:
    - `6`, `true`, `1.5`, `''` for nil;
    - `["x", "y"]` for arrays;
    - `[{"k"=>1}]` for hashes (Ruby 3.3; ⚠️ Ruby 3.4 gives `[{"k" => 1}]`, and `{k: 1}` for symbol keys).
  - Values are inserted literally: no backreferences (`template_spec.rb:148`), and **no re-interpolation** of `$[[` inside the values (`template_spec.rb:165-182`) ✅.
- **Array splice.** If a String *item of an array* becomes an Array, its elements are **spliced into the parent array** (`config.rb:129-143`) ✅.
- **Keys** can be interpolated and can change type: an Integer whole-node value becomes an Integer key ✅.
- **Matrix blocks.** `$[[ matrix.X ]]` is skipped and left verbatim (`block.rb:17` SKIP contexts `matrix`). Matrix blocks are later substituted only in `needs:` of `parallel:matrix` jobs, by `MatrixInterpolator` (`interpolation/matrix_interpolator.rb:13,52-58`, called from `lib/gitlab/ci/config/normalizer.rb:95-110`). Its error is `"'<var>' does not exist in matrix configuration"`, prefixed with `"<job> job: "`.
- **Limits and errors:**
  - `MAX_NODES` 500 000 → `config too large`; `MAX_NODE_SIZE` 1 MB → `config node too large` (`config.rb:36-37,74,77`).
  - `MAX_BLOCKS` 10 000 → `too many interpolation blocks` (`template.rb:10,91`).
  - Interpolated result > 10 × `max_yaml_size_bytes`, tracked across files by `SizeTracker` → `interpolated config is too large` (`template.rb:11,141-148`). Enforcement is gated by FF `ci_limit_interpolated_config_size` (default false); otherwise it is only logged.

### C5. Access expressions (`interpolation/access.rb`)

- **Grammar:** `<ctx>.<key>[.<key>…]`, with up to 5 dot-segments (`split('.', 5)`). A 6-part path is truncated, and the error names the truncated tail ✅.
  - `ctx` is `inputs` or `component`.
  - Index access `key[0][1]` is allowed up to depth 5. Negative indexes are rejected (`access_spec.rb:133`).
- **Messages (verbatim):**
  - `invalid pattern used for interpolation. valid pattern is $[[ inputs.input ]]` (`:23`)
  - `maximum interpolation expression size exceeded` (`:27`, >1024 bytes)
  - ``unknown interpolation provided: `<key>` in `<expr>` `` (`:67`)
  - ``cannot index into non-array value at [<i>] in `<expr>` `` (`:87`)
  - ``array index <i> out of bounds (size: <n>) in `<expr>` `` (`:92`)
  - ``invalid indexed access without a key in `<expr>` `` (`:106`)
  - ``too many array indices in `<expr>` (maximum depth: 5)`` (`:112-113`)
  - ``invalid array index in `<expr>`: missing closing bracket`` (`:123`) — also what nested `$[[ $[[ … ]] ]]` produces ✅
  - ``invalid array index in `<expr>`: `<x>` is not a valid index`` (`:130`)
  - ``invalid array index syntax in `<expr>` `` (`:133`)
- **Context depth.** `Context` limits nesting to 3 (`context.rb:15`).

### C6. Functions (`interpolation/functions/`, `functions_stack.rb`)

- **Chaining.** `data.split('|').map(&:strip)`: the first piece is the access expression and the rest are functions, at most 3 (`block.rb:16,60,70`, `too many functions in interpolation block`). Because the split is on every `|`, a literal cannot contain `|` or `]]` (`template_spec.rb:256-272`).
- **Error formats:**
  - Unknown function: ``no function matching `<expr>`: check that the function name, arguments, and types are correct`` (`functions_stack.rb:73-74`).
  - Errors inside a function: ``error in `<name>` function: <msg>`` (`functions/base.rb:41-44`).

| Function | Match / behaviour | Notes ✅ |
|---|---|---|
| `truncate(o,l)` | `/^truncate\(\s*(?<offset>\d+)\s*,\s*(?<length>\d+)\s*\)?$/`, **the closing paren is optional** (`truncate.rb:10`); character-based, clamped | `truncate(2,3)` on `abcdef` → `cde`; offset > length → `""` |
| `expand_vars` | `ExpandVariables.expand_existing(…, fail_on_masked: true)` over the yaml-context variables (`expand_vars.rb:23`) | handles `$A`, `${A}`, `%A%`; unknown variables are left as-is (`lib/expand_variables.rb:71-75`); masked → `masked variables cannot be expanded` (`:63`) |
| `posix_escape` | `Shellwords.shellescape` | multibyte chars are backslash-escaped; `""` → `''` |
| `slugify` | `Gitlab::Utils.slugify`: downcase, non-`[a-z0-9]` → `-`, first 63 chars, strip `-`/`.` (`gems/gitlab-utils/lib/gitlab/utils.rb:65-70`) | `Ünïcödé Straße` → `n-c-d--stra-e` |
| `split('<sep>')` | must be **last** (`split() must be the last function in a chain (it returns an array, not a string)`, `functions_stack.rb:67`); strips and drops empty parts; empty separator → error | the resulting array splices into arrays or shows its inspect form inside strings |
| `default('lit')` / `default(inputs.x)` | falls back on nil or `""` (`default.rb:10,22`); a typed fallback is kept; `default(true)` → `invalid pattern…` | |

FF summary (`config/feature_flags/`):

| Flag | Default |
|---|---|
| `ci_inputs_default_interpolation` | false |
| `ci_limit_interpolated_config_size` | false |
| `ci_limit_spec_inputs_count` | false |
| `ci_validate_spec_input_rules` | false |
| `ci_spec_include_own_context` | true |

The tool should model these flags as explicit switches.

---

## D. Informative upstream spec edge cases (worth porting as golden tests)

Each entry is a starting line.

- `spec/lib/gitlab/config/loader/yaml_spec.rb`
  - `:71` unknown alias
  - `:84` tag that triggers ArgumentError (`!!omap` + ordered_hash) → `Invalid YAML syntax`
  - `:142`, `:173`, `:186` parsed/raw size and the just-under-limit case
  - `:201` cyclic data
  - `:223` load_raw! keeps String keys
  - `:283` filename in the message
  - `:297` HTML normalization
- `spec/lib/gitlab/config/loader/multi_doc_yaml_spec.rb`
  - `:30` `--- a: 1`-style trailing content
  - `:71-204` directives: BOM `:120`, Windows-1252 `:128`, preamble size `:136`, disallowed directive `:145`, disallowed version `:161`, the directive does not count as a document `:176`, no `---` after the directive `:191`
  - `:206` content on the delimiter line
  - `:219` `---` without trailing whitespace is not a delimiter
  - `:232` leading whitespace
  - `:266` split stops at the max
  - `:281-300` empty documents / reject_empty
- `spec/lib/gitlab/patch/psych_parser_spec.rb` — does not exist at v19.7.0 (the `%TAG` patch is gone, §6).
- `spec/lib/gitlab/ci/config/yaml/result_spec.rb:55-80` — header detection, including a first doc that is undefined.
- `spec/lib/gitlab/ci/config/yaml/loader_spec.rb`
  - `:108` up to 3 input errors
  - `:127` too many blocks
  - `:153` invalid block
  - `:177` node too large
  - `:186` empty file → empty result
  - `:219` `%YAML 1.1`
- `spec/lib/gitlab/ci/config/yaml/tags/reference_spec.rb`
  - `:19`, `:32` circular and nested-circular
  - `:46` missing
  - `:54` invalid
  - `:72` valid but no match
  - `:125` referencing before the definition
  - `:138` false
  - `:149` null → missing
  - `:165` hashes in arrays
- `spec/lib/gitlab/ci/config/yaml/tags/resolver_spec.rb:13` — deeply nested arrays expand without flattening; `:100`/`:111` templates before/after the job.
- `spec/lib/gitlab/ci/config/interpolation/template_spec.rb`
  - `:77` nested arrays with hashes
  - `:96` symbols
  - `:131` indexing
  - `:148` backslashes
  - `:165` no re-interpolation
  - `:184-300` `default` (pipe in a literal `:256`, `]]` in a literal `:266`, boolean literal `:274`, >3 functions `:283`)
  - `:303-420` size tracking across files
- `spec/lib/gitlab/ci/config/interpolation/interpolator_spec.rb`
  - `:16` YAML tag as an input value
  - `:181-266` inputs reading inputs, rules vs. forward refs, loops
  - `:268-394` default interpolation with and without the FF
  - `:396` syntax error
  - `:412` inputs without a header
  - `:449` non-hash args
  - `:514` multiple invalid blocks
  - `:536-630` component interpolation
- `spec/lib/gitlab/ci/config/interpolation/access_spec.rb`
  - `:20` >5 objects
  - `:28` size
  - `:133` negative index
  - `:143` nil element
  - `:190` empty brackets
  - `:200` trailing text
  - `:210`/`:220` depth
  - `:233` index without a base key
- `spec/lib/gitlab/ci/config/interpolation/block_spec.rb:63` (spacing), `:71` (an error mid-stack leaves the value unmodified), `:104` (matrix skip).
- `spec/lib/gitlab/ci/config/interpolation/config_spec.rb:57-96` — array result replacing a node vs. splicing; `:98-125` size errors.
- `spec/lib/gitlab/ci/config/interpolation/functions_stack_spec.rb:39` (expand_vars → slugify), `:57`/`:67` split position, `:79-160` default chains.
- `spec/lib/gitlab/ci/config/interpolation/functions/*_spec.rb` — truncate past the end `truncate_spec.rb:23`; slugify 63-char edge `slugify_spec.rb:36,44`; split empty segments `split_spec.rb:46`; expand_vars "does not expand inner variable" `expand_vars_spec.rb:30`; posix_escape injection cases `posix_escape_spec.rb:24-106`.
- `spec/lib/gitlab/ci/config/header/input_spec.rb:23-150` — rules validation; `spec/lib/ci/inputs/builder_spec.rb:39-81` — malformed specs.

---

## E. Experiment: Psych (as GitLab calls it) vs Go YAML libraries

### E1. Setup

Everything lives in [`tools/yaml-divergence/`](../../../tools/yaml-divergence/). The generated corpus and raw outputs are not committed; `results/` holds the tables and probe outputs from the recorded run.

- **`gen/gen_corpus.rb`** writes the 90-file tricky corpus to `corpus/`. It covers:
  - bool/int/float/null/date resolution;
  - merges (07a–j); anchors; duplicates; alias bomb and cycle; non-string keys;
  - tabs; doc markers and directives (13a–n); `!reference` variants (14a–h); tags (15a–e);
  - block scalars; BOM/unicode; empty and top-level non-hash; symbols; flow edge cases;
  - syntax errors; depth; HTML; big-int key; key collision; merge+reference; CRLF.
- **`ruby/gitlab_shim.rb`** loads the **real GitLab files** from the checkout:
  - `deep_size`, the `psych_parser` patch, `loader/yaml`, `multi_doc_yaml`, `yaml/tags/*`, `yaml/result`, `untrusted_regexp`, `expand_variables`, `interpolation/*`.
  - It stubs only `EncodingHelper`, `CurrentSettings` (env `MAX_YAML_SIZE_BYTES`/`MAX_YAML_DEPTH`), `Variables::Collection`, feature flags (all on) and `Override`.
- **`ruby/run_psych.rb`** records three outputs per file:
  - the raw `YAML.safe_load` result with GitLab's options;
  - the same result with sorted keys;
  - the **GitLab loader result**: `MultiDocYaml` → `Result` → number of docs, header flag, content.
- **`go/cmd/yamlexp/main.go`** has two kinds of modes:
  - `-lib v3|v4|goccy|goccy-ordered` decodes to `any` and prints a canonical value.
  - `-lib v3node|v4node|goccyast` dumps node trees with positions, tags, styles and alias targets.
- **Outputs** (all under `out/`):
  - `table.md` — the full divergence table, 90 rows;
  - `psych.jsonl`, `psych522.jsonl`, `psych512_vs_522.diff`;
  - `go.tsv`;
  - `nodes/*.txt` — per-library position dumps;
  - `checks_*.txt` and `interp_checks.txt` — ad-hoc probes of merges, the Resolver and interpolation against the real code.

### E2. Rerun

```bash
cd tools/yaml-divergence
export GITLAB_SRC=/path/to/gitlab-org/gitlab        # checkout at the pinned commit
bash run_all.sh                                     # Psych (system Ruby) + Go libs -> out/table.md
PSYCH522_GEM_DIR=/path/to/gems522 bash run_all.sh   # also Psych 5.2.2 + diff
# one-off:
./out/yamlexp -lib v3node -file corpus/07a-merge-basic.yml
ruby -rtimeout ruby/run_psych.rb corpus | grep 13d
```

Setting up Psych 5.2.2:
- It was installed with `gem install psych -v 5.2.2 --ignore-dependencies --install-dir <dir>`, compiled against the system libyaml 0.2.5.
- `gitlab_shim.rb` activates it when `PSYCH_VERSION` is set.
- The harness prints `Psych <ver> libyaml <ver> Ruby <ver>` to stderr (`out/psych.err`).

### E3. Condensed divergence table

The comparison uses key-sorted Psych output. ≠ marks a semantic divergence from Psych. The full rows are in `out/table.md`; 47 of the 90 rows diverge for at least one Go library.

| # | Input (abridged) | Psych / GitLab | yaml.v3 | yaml/v4 | goccy v1.19.2 |
|---|---|---|---|---|---|
| 01 | `yes`, `on`, `Off`, `tRUE`, `y` | true, true, false, true, `"y"` | ≠ `"yes"`, `"on"`, `"Off"`, `"tRUE"` | ≠ same as v3 | ≠ same as v3 |
| 02 | `0o10`, `08`, `1,000`, `-0` | `"0o10"`, `"08"`, 1000, 0 | ≠ 8, **float 8**, `"1,000"`, 0 | ≠ …, **float -0** | ≠ 8, `"08"`, `"1,000"`, 0 |
| 02b | `0x_` | 5.1.2: `Invalid YAML syntax`; 5.2.2: `"0x_"` | string | string | string |
| 03 | `1:20`, `12:30:00` | 4800, 45000 | ≠ strings | ≠ | ≠ |
| 04 | `1e3`, `1.5e3`, `1,000.5` | `"1e3"`, `"1.5e3"`, 1000.5 | ≠ 1000.0, 1500.0, `"1,000.5"` | ≠ | ≠ `"1e3"`, 1500.0, `"1,000.5"` |
| 05 | `nUll` | nil | ≠ `"nUll"` | ≠ | ≠ |
| 06 | `2024-01-01`, `…T10:00:00Z` | **error** `Tried to load unspecified class: Date` / `Time` | ≠ time.Time | ≠ time.Time | ≠ string |
| 06e | `2024-13-01` | string | string | string | string |
| 07b | `b: 2` **before** `<<: *base` | **b = 1** | ≠ b = 2 | ≠ b = 2 | b = 1 |
| 07c | `<<: [*a, *b]` | a wins | a wins | a wins | ≠ **b wins** |
| 07d | `<<` twice | b wins | ≠ error `mapping key "<<" already defined at line 4` | ≠ error | ≠ error |
| 07e | `<<: *scalar` | `'<<'` literal key | ≠ error `map merge requires map or sequence of maps as the value` | ≠ error | ≠ error |
| 07f | `"<<": *a` (quoted) | **merged** | ≠ literal key | ≠ | ≠ |
| 07g | `!!str <<: *a` | literal key | literal | literal | ≠ parse error |
| 09a | duplicate `a:` | last wins | ≠ error `mapping key "a" already defined at line 1` | ≠ error | ≠ error |
| 10a | alias bomb (9 levels × 9) | 490 M logical nodes → GitLab `The parsed YAML is too big` | `document contains excessive aliasing` | same | ≠ **expands without limit** (stopped by my 3000-node budget) |
| 10c | `&1 [hi, *1]` | cyclic Array → GitLab `The parsed YAML is too big` | `anchor '1' value contains itself` | same | ≠ `["hi", null]` |
| 11 | keys `1`, `on`, `~`, `? [a,b]` | Integer, true, nil, Array keys | ≠ `invalid map key: []interface {}{"a", "b"}` | ≠ | ≠ |
| 12b | `d: x<TAB>y` | `"x\ty"` | ok | ok | ≠ **`"xy"`** (tab dropped) |
| 12c | `-<TAB>b` | error `… at line 2 column 4` | error `line 2: found character that cannot start any token` | ≠ **accepted** `["b"]` | ≠ accepted |
| 13b | `--- a: 1\n--- b: 2` | GitLab OK (split) / raw Psych error | error | error | error |
| 13f | `%YAML 1.2` | GitLab error `did not find expected <document start>` (raw Psych OK) | `found incompatible YAML document` | same | OK |
| 13g | `---\n  a: 1\n  b: 2` | GitLab **error** (split eats the indent) / raw OK | OK | OK | OK |
| 14a | `!reference [.base, script]` | Reference object | ≠ plain `[".base","script"]` (the tag is visible only on Node) | ≠ | ≠ |
| 14d | bare `!reference` | Reference with scalar `""` | `""` | `""` | ≠ null |
| 14f | `&r !reference [.x]` + `*r` | **error** `An alias referenced an unknown anchor: r` | ≠ OK | ≠ OK | ≠ OK |
| 15a | `!foo 123`, `!foo "123"`, `!!bool yes`, `!!timestamp "x"` | 123, **123**, true, `"x"` | ≠ error `cannot decode !!str \`yes\` as a !!bool` | ≠ `cannot construct …` | ≠ `"123"`, `"123"`, true, **zero time** |
| 15d | `!!omap` | Hash (production: `Invalid YAML syntax`) | ≠ seq of maps | ≠ | ≠ |
| 18a | BOM + `a: 1` | `a` | ok | ok | ≠ key `"\ufeffa"` |
| 21 | `:sym`, `!ruby/sym bar` | Symbols | ≠ strings `":sym"`, `"bar"` | ≠ | ≠ |
| 24b | error in the 2nd doc | GitLab error with a chunk-relative line 2 | ≠ OK (Unmarshal reads doc 1 only) | ≠ OK | ≠ error at file line 4 (parses all docs) |
| 27 | key `12345678901234567890` | Integer key | Integer key | Integer key | ≠ string key |
| 28 | `a:` and `:a:` | Psych: 2 keys; GitLab: **collision**, `sym_key` wins | ≠ 2 string keys | ≠ | ≠ |
| 34 | `? !reference [a] : v` | Reference as a key (never resolved) | ≠ error | ≠ error | ≠ error |
| 16,17,22,23,30 | block scalars, long strings, `1.10`, flow trailing commas, CRLF | — | equal | equal | equal |

**Error messages.** None of the Go libraries reproduces the libyaml/Psych message format `(<file>): <problem> <context> at line L column C`:
- yaml.v3 gives `yaml: line N: <problem>`, with no column and no context. Its line numbers can disagree with Psych: chunk 24b gives v3 line 1 where Psych says line 2, because v3 reports the problem mark and Psych the context mark.
- v4 adds a `line N:` prefix and has an `errorformat` plugin. I did not evaluate that plugin.
- goccy gives `[L:C] message` followed by a source excerpt.

### E4. Position exposure (node dumps in `out/nodes/`)

- **yaml.v3 / v4 `Node`:**
  - Every node has `Line`/`Column`, 1-based. **Columns count characters**: `é: "café…"` puts the value at column 4. A tab counts as 1.
  - The anchored map's position is the `&anchor` token, e.g. `.base: &base` → `@1:8`.
  - An alias is an `AliasNode` at the `*x` position, with `.Alias` pointing to the anchored node, which carries the definition positions. For example, 07a shows `alias @5:7 -> *base@1:8`.
  - The merge key node has `Tag == "!!merge"`.
  - `Style` bit flags: Tagged = 1, Double = 2, Single = 4, Literal = 8, Folded = 16, Flow = 32. Explicit tags are preserved in `Tag` (`!reference`).
  - Duplicate keys are preserved in `Content`.
  - **Positions are lost once you `Decode` into `any`**, and merged or aliased values have no position of their own.
- **goccy AST:**
  - Tokens have Line/Column/**Offset**. There are `MergeKeyNode`, `AliasNode` and `AnchorNode` types.
  - `MappingValueNode` positions sit at the `:` rather than at the key.
  - Tab columns are off by one. No decoded-value positions either.
- **Neither library gives positions for "virtual" nodes** created by merges or alias expansion. That is the reimplementation's job (see below).

---

## Implications for a Go reimplementation

### 1. Which YAML library

**Recommendation:** use a **pure-Go libyaml port at the event/Node level**: a vendored fork of `go.yaml.in/yaml/v3` (the maintained fork of `gopkg.in/yaml.v3`, frozen API, security fixes only). Do **not** use any library's resolver, decoder or merge logic. Build our own "Psych ToRuby" constructor on top.

Reasons:
- **The scanner and parser are close to libyaml 0.2.5.** The v3 port is a line-by-line translation of libyaml (`scannerc.go`, `parserc.go`). In the corpus it matched libyaml on every *accept/reject* decision I tested except `%YAML 1.2`.
  - v4 already drifts toward YAML 1.2: it accepts `-<TAB>b` (12c), which libyaml rejects. v4 has a `tabindent` plugin that might restore the libyaml behaviour, but I did not test it.
  - goccy has data-corrupting bugs: tab dropped from a plain scalar, BOM kept in a key, wrong precedence for `<<: [*a,*b]`, a cyclic alias turned into `null`, unlimited alias expansion, `!foo 123` → `"123"`, `!!timestamp "x"` → zero time. **Reject goccy.**
- **Positions.** The Node API gives 1-based line and *character* column, which is exactly what Psych prints.
- **Why fork:**
  - (a) To expose libyaml's `problem`, `problem_mark`, `context`, `context_mark` (they exist internally in `yaml_parser_t`), so we can format `(<file>): <problem> <context> at line L column C` using the **context mark**, as `psych_parser.c` does.
  - (b) To add absolute **byte offsets** to marks, for provenance spans.
  - (c) To keep `%YAML 1.2` handling identical. In practice it never matters, because GitLab rejects it in the splitter first (§A3).
- **Fallback for exact fidelity:** cgo bindings to system libyaml 0.2.5. They produce byte-identical errors, but cost cgo and cross-compilation. Keep this as an oracle-mode option, not the default.
- ⚠️ **Not verified:** that v3's scanner error *texts* match libyaml 0.2.5 for every error path. They appear to be copied strings. A differential fuzz run against Psych (the harness in E1 can be reused) should be a Phase-1 task.

### 2. Custom resolution to emulate Psych YAML 1.1

Implement a `construct` pass over our own node tree (our own types, not `yaml.Node`), producing a Ruby-like value model.

**Value model:**
- `Str`, `Sym`, `Int` (`big.Int` when needed), `Float` (with inf/nan), `Bool`, `Nil`, `Seq`, `Map` (ordered, with arbitrary key types), `Ref` (`!reference` payload `{seq|scalar|map}`), `Bytes` (`!!binary`).
- Errors are typed so they can carry the verbatim messages.

**Rules to implement:**
1. **Scalar tokenizer.** Port `Psych::ScalarScanner#tokenize` exactly (**[psych]** `scalar_scanner.rb:8-104`), including:
   - the ≤5-char bool/null shortcut;
   - the legacy INTEGER regex with commas (choose 5.1 vs 5.2 behaviour via a switch; default 5.2.2 ⚠️);
   - sexagesimal int and float;
   - FLOAT requiring a dot and a signed exponent;
   - `.inf`/`.nan` variants;
   - `:symbol` forms.
   
   Ruby regex semantics matter: `^`/`$` are line anchors and `[[:alpha:]]` is Unicode. Translate them carefully to Go `regexp` with `(?m)` and `\p{L}`, and test against the corpus.
2. **Date/Time detection:** apply the same TIME and date regexes and return the **error** `Tried to load unspecified class: Date|Time`. Never produce a value.
3. **Tag dispatch** (`to_ruby.rb:51-80` and the `!!` cases):
   - Quoted and untagged → string.
   - Tagged (even quoted) → tokenize, unless the tag is `!str`, `!!str`, `!binary` or similar.
   - `!reference` → Ref, using `init_with` semantics.
   - `!!set` → `Tried to load unspecified class: Psych::Set`.
   - `!!omap` → `Invalid YAML syntax` (production behaviour).
   - `!ruby/regexp`, `!ruby/object:X`, `!ruby/range` and similar → `Tried to load unspecified class: <Class>` ✅ (§A4).
4. **Anchors:** last definition wins. An alias before its anchor fails with `An alias referenced an unknown anchor: X`. **Anchors on a `!reference` sequence are not registered.**
5. **Merge keys, with Psych semantics** (§A5):
   - Process keys in document order and apply merges in place (`merge!`).
   - Recognize `<<` unless the key's explicit tag is `!!str`; this includes quoted `"<<"`.
   - A sequence merges with the earliest item winning.
   - A scalar or invalid value keeps the literal `'<<'` key.
   - Emulate `<<: !reference [..]` as an internal error (it is a GitLab 500).
6. **Duplicate keys:** the last value wins and the key keeps its first position. Emit a *warning* diagnostic; GitLab is silent.
7. **Keys keep their scalar type** (Int, Bool, Nil, Float, Seq, Map, Ref). Then apply `deep_symbolize_keys`: Str → Sym, other types unchanged, collisions resolved as "first position, last value". Lookups by `!reference` and by job name are Symbol-only.
8. **MultiDocYaml splitting** (§A3):
   - Port the regex split on raw text, `(?m)^---\s+` with a limit of 3, plus the leading-directive join, the blank-first-chunk shift and reject-empty.
   - Port the `has_header`/`content` rule (header + 2 docs → last doc).
   - Keep each chunk's starting byte offset and line, so positions can be mapped back to the file. **Report errors with chunk-relative line numbers**, to match GitLab, in the compatibility message. Our own diagnostics can carry the absolute position.
   - Parse only the first document of each chunk.
9. **Encoding:**
   - Strip the BOM per chunk, and only for valid UTF-8.
   - Invalid UTF-8 → `YAML010`, incomplete, no GitLab message (not a `TOOL` internal error).
10. **Limits:**
    - Raw size per chunk: exact.
    - Depth: exact, counting the root container as 1 and expanding aliases.
    - "Parsed size": **approximate**. Model `memsize_of` with the Ruby 3.3 or 3.4 slot table, count every alias occurrence, and stop early. Report `The parsed YAML is too big` as "likely" when within ±10% of the limit ⚠️. This only matters for near-2 MiB configs and alias bombs. For alias bombs, count logical nodes with a budget, as the harness does.
11. **Error mapping:** reproduce the rescue table in §A8, including the HTML sniffing (512 chars) and the `(<file>)` prefix. Included files carry `(<unknown>)` plus the masked-location prefix.

### 3. Keeping positions through aliases and merge keys

**Node model.** Our constructed value nodes carry a `Prov`:
- `{file, chunk, startByte, endByte, line, col}` — line and col are absolute in the file and character-based;
- `tag`, `style` (plain/quoted/literal/folded/flow);
- `via []Hop`.

A `Hop` is one of:
- `Alias{pos of *x}`
- `Merge{pos of << key, pos of *x or the inline map}`
- `Reference{pos of !reference tag}`
- `Extends{…}` / `Include{…}` — added by later phases
- `Interpolation{block span, input origin}` — see §4

How each case is handled:
- **Alias:** the value node is the *anchored* node, with its **definition** position as the origin, plus a `via Alias(*x)` hop. Do not deep-copy on the parse side: share the node and attach the hop at use sites. This mirrors Ruby's shared objects and keeps alias bombs cheap.
- **Merge:** each key/value that comes from a merge source records:
  - origin = the key/value node inside the anchored map;
  - via = `Merge(<< position, alias position)`.
  
  Keys that a later merge or explicit key overrides should keep a "shadowed" trail. That is useful for "why is this value X?" explanations, especially the Psych-specific "merge overrode the key written above it".
- **Duplicate keys:** the value provenance is the last occurrence. The order/key position is the first occurrence. Keep a shadowed record for the earlier value.
- **`deep_symbolize_keys` collisions:** same as duplicate keys.
- **`!reference`:** the resolved value's provenance is the referenced node (possibly in another file, possibly itself produced by `extends`), plus `via Reference(tag position)`. Nested arrays stay nested until the entry-specific flattening (§B3.5). Flattening preserves each element's provenance.
- Because the Resolver walks values only, a Ref used as a **key** stays unresolved. Surface it as a diagnostic.

### 4. How interpolation affects provenance

Interpolated values **come from the inputs, not from the file**. The template file contributes only the *slot*. Model each case as follows:

| Case | Resulting node's value origin | Extra |
|---|---|---|
| Whole-node block `key: $[[ inputs.x ]]` | origin of the **input value** (see the next table) | `via Interpolation{slot: template node span, expr: "inputs.x", functions: [...]}`; the slot keeps the file position for "where is this used" |
| String with blocks `"a-$[[ inputs.x ]]-b"` | **composite**: a list of segments `[literal span(file), inserted(input origin, rendered text), literal span(file)]` | the rendered text uses Ruby `to_s`/`inspect` formatting (`["x", "y"]`, `{"k"=>1}` vs Ruby 3.4 `{"k" => 1}`, `""` for nil) — pick Ruby 3.4 to match production ⚠️ |
| Array item that becomes an Array (`- $[[ inputs.list ]]`, or `split()`) | **N items**, each with the origin of the corresponding input array element (or "derived by `split` from input X") | indexes after the splice shift; keep the original slot position on each spliced item |
| Interpolated **key** | composite key provenance | the key may change type (Int); collisions after re-symbolization follow "first position, last value" |
| Function results (`truncate`, `slugify`, `posix_escape`, `expand_vars`, `default`) | `Derived{fn chain, from: input origin}`. `default(inputs.y)` / `default('lit')` → origin of `y` or of the literal inside the block | `expand_vars` mixes in variable origins (project/pipeline variables: out of file scope) |
| `$[[ matrix.X ]]` | untouched literal; later `MatrixInterpolator` in `needs` only | |
| No header | **no interpolation**; `$[[ … ]]` stays literal text from the file | flag it as a lint warning |

Origins of input values:
- **`include: [{…, inputs: {x: <node>}}]`:** the YAML node in the **including** file, with its own Psych typing. `x: 1.10` arrives as Float 1.1, `x: on` as true. Our YAML-1.1 constructor must be applied there too.
- **`spec:inputs:x:default: <node>`:** the header document of the **included** file. With `ci_inputs_default_interpolation`, defaults can themselves be composites of other inputs.
- **Rules-selected default:** the matched `rules[i].default` node, plus the `if:` expression.
- **Pipeline-level inputs** (API, trigger, schedule, UI, `trigger:inputs`): an external origin with no file position. After `Gitlab::Json.parse` coercion, record "coerced from string".
- **`spec:include` input definitions:** the external header file node.
- **`component.*` context:** an external origin (catalog resource metadata: name, sha, version, reference).
- **A `!reference` passed as an input value:** a Ref whose own origin is the includer's `inputs` node. It resolves later against the merged config, so two hops apply.

Also:
- Interpolation turns Symbol **values** into Strings in header files only. Record a "type changed by interpolation walk" note when this happens.
- Interpolation runs **per file, before** includes are merged and before `extends` and `!reference`. Provenance hops therefore stack in this order: `Interpolation` → `Include` → `Extends` → `Reference` → entry `flatten`.

### 5. Testing strategy

- **Differential oracle.** Reuse `tools/yaml-divergence/ruby/gitlab_shim.rb`, which loads GitLab's real loader, Resolver and interpolation code with minimal stubs, as a JSON-producing oracle. Run it against the Go implementation over the corpus, the upstream spec cases (§D), and fuzzed YAML.
- **Version matrix.** The target is production: Ruby 3.4.13, Psych 5.2.2, libyaml 0.2.5 (§6). Psych 5.1.2 and Ruby 3.3 results are evidence of what changed, not targets.

### 6. Open uncertainties to resolve in Phase 1

Settled in Slice 0 by running the oracle ([`tools/oracle`](../../../tools/oracle/)) on
Ruby 3.4.13 against the GitLab v19.7.0-ee checkout (`gitlab-pin.yaml`), and the Phase 0
spike on both Ruby 3.3.6 and 3.4.13 over the same inputs.

- ✅ **Psych and libyaml in production.** Ruby 3.4.13 ships **Psych 5.2.2** with
  **libyaml 0.2.5** (`Psych::VERSION`, `Psych::LIBYAML_VERSION`). GitLab's `Gemfile.lock`
  does not lock `psych`, so this is what GitLab runs. The Phase 0 spike ran Psych 5.1.2;
  the one corpus difference between the two (§A4, `0x_`) now resolves to Psych 5.2.2's
  behaviour: strings.
- ✅ **`Hash#inspect`.** Ruby 3.4 changes GitLab's messages wherever a hash is
  interpolated. Measured with the same inputs on both Rubies, the only message that
  changed is the `!reference` "not valid" error for a mapping operand:
  `!reference {"a"=>1} is not valid` (3.3.6) became `!reference {"a" => 1} is not valid`
  (3.4.13). Array operands (`!reference [".a", "s"] could not be found`, `... is part of a
  circular chain`), scalar operands (`!reference "foo" is not valid`), Psych syntax errors,
  alias errors, `Tried to load unspecified class`, and the entry validation messages tried
  were identical. Interpolation of hashes into strings (§C4) follows the same 3.4 format.
- ✅ **`ObjectSpace.memsize_of`.** Identical on 3.3.6 and 3.4.13 for the shapes the
  parsed-size limit sums (strings of 0–100 bytes, arrays of 0–20 elements, hashes of 0, 1,
  8, 9 and 100 entries: 40, 80, 160, 40, 200, 160, 544, 3488 bytes). The 8 → 9 entry step
  (160 → 544) is the hash's switch from the inline to the table representation.
- ✅ **The `%TAG` patch (§A7) is gone.** v19.7.0 has neither
  `config/initializers/psych_parser.rb` nor `lib/gitlab/patch/psych_parser.rb`: more than
  100 `%TAG` directives is no longer a GitLab error at the pinned version. The §A7 row
  describes an older GitLab.
- 📖 **Invalid UTF-8 content (settled at v19.7.0-ee).** Every repository file (`local.rb:78`,
  `cached_content_fetcher.rb:63` for projects and components, `lib/api/lint.rb:74`) is read
  with `::Blob#data`, so `Gitlab::EncodingHelper#encode!` (`encoding_helper.rb:20-41`)
  converts it first: valid UTF-8 is kept, content with a null byte is binary and kept,
  anything else is decoded from ICU's guess when its confidence is above 50, else its invalid
  bytes are removed. A remote body is not converted: HTTParty labels it with the response's
  `charset`, binary without one, so invalid UTF-8 is a syntax error, or the uncaught
  `ArgumentError` with `charset=utf-8` (recorded: `include-forms/remote-charset-*`). An artifact and a template are read with `File.read`;
  the bundled templates are valid UTF-8. The tool does not reproduce ICU: `YAML010`.
- Open: whether the v3 port's error texts and marks match libyaml 0.2.5 on all error paths.
  Fuzz this. Until then syntax errors are compared by category and line
  ([fixture format](../../reference/fixture-format.md)).
- Open: the full mapping from Psych tag to class for every `!ruby/*` / `!!` tag. Only the
  ones listed in §A4 were tested.
