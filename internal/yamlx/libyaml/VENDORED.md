# Vendored libyaml port

This package vendors the pure-Go libyaml port from `go.yaml.in/yaml/v3`. It is a
copy and does not appear in `go.mod`. The target behaviour is **libyaml 0.2.5 as
Psych uses it**, because that is what GitLab's `.gitlab-ci.yml` parser runs on:
Psych 5.1.2 on Ruby 3.3.14, the default, and Psych 5.2.2 on Ruby 3.4.13
([ADR-0011](../../../docs/explanation/decisions/0011-ruby-version-is-a-profile-setting.md)).
The recordings in `testdata/psych` were made with Psych 5.2.2. Where the upstream Go
port drifted from libyaml, this copy follows libyaml.

## Upstream

| | |
|---|---|
| Module | `go.yaml.in/yaml/v3` (repository <https://github.com/yaml/go-yaml>) |
| Version | `v3.0.6` (the latest v3 release when vendored) |
| Commit | `5a62aba63b773192cd10ab954e21e143d7b00c7a` |
| Licence | MIT for the libyaml-ported files, Apache-2.0 for the rest: `LICENSE` here, notices in the repository's `NOTICE` |

## Files

Vendored from upstream (headers untouched). golangci-lint excludes these files by
path in `.golangci.yml`; only gofmt applies to them:

- `apic.go`
- `parserc.go`
- `readerc.go`
- `scannerc.go`
- `yamlh.go`
- `yamlprivateh.go`
- `LICENSE` (upstream `LICENSE`, followed by upstream `NOTICE`)

Our own files, which golangci-lint checks:

- `parser.go`: the exported API (`Parser`, `Event`, `Mark`, `Error`).
- `offset.go`: byte-offset helpers used by the scanner.
- `*_test.go`, `testdata/`: tests, oracle recordings and the oracle tools.

Upstream's emitter (`emitterc.go`, `writerc.go`), decoder, encoder, resolver and
node API are not vendored.

## Local changes

Every change to a vendored file carries a `[gct]` comment. The only change with no
marker is the package clause, `package yaml` → `package libyaml`, in all six files.
The changes below come from three sources: the byte offset the task added,
upstream port bugs found by differential testing against Psych and C libyaml
0.2.5, and the removal of upstream's comment scanning, which changes when errors
are reported.

### Byte offsets

- `yamlh.go`: `yaml_mark_t` gains `offset int`, the byte offset of the mark in
  the input as given (UTF-8 bytes, or UTF-16 code units × 2).
- `scannerc.go`: `skip`, `skip_line`, `read` and `read_line` advance
  `mark.offset` (through `inputWidth`/`inputWidthRange` in `offset.go`).
  Positional `yaml_mark_t` literals gain a fourth field.
- `readerc.go`: `yaml_parser_determine_encoding` moves `mark.offset` past a
  skipped BOM.

### Fixes to the port, to follow libyaml 0.2.5

- **`yamlprivateh.go`, `is_bom`**: test `b[i:i+3]`, not `b[0:3]`. Upstream
  skipped the first character of every token after a leading BOM.
- **`yamlprivateh.go`, `input_raw_buffer_size`**: 512 → 16384, libyaml's
  `INPUT_RAW_BUFFER_SIZE`. This governs how far ahead the reader decodes, and so
  which error is reported first when input has an invalid byte.
- **`yamlh.go`**: version directive and token `major`/`minor` are `int`, not
  `int8`.
- **`scannerc.go`, `max_number_length`**: 2 → 9, as in libyaml (`%YAML 1.123`
  is valid).
- **`scannerc.go`, token lookahead**: `fetch_more_tokens` uses libyaml's rule.
  It fetches more tokens while the queue is empty or a possible simple key may
  occupy the head position, after removing stale keys. It scans the simple-key
  stack for a key whose `token_number` equals `tokens_parsed`.

  Upstream kept two extra tokens of lookahead for comments, which reported
  scanner errors before parser errors. Its `simple_keys_by_tok` map also lost
  the entry of a key whose token number a popped flow level shared.
  `yaml_parser_stale_simple_keys` is restored and is also called from
  `fetch_next_token`.
- **`scannerc.go`, comments**: `scan_to_next_token` skips comments as libyaml
  does, and nothing calls `scan_line_comment` any more. This affects the
  line-comment-to-head-comment conversion, the deferred line-comment scan, block
  scalars and the foot-comment repositioning in `unroll_indent`. The comment
  functions and the `simple_keys_by_tok` bookkeeping remain as unused code, to
  keep the diff small.
- **`scannerc.go`, `unroll_indent`**: a BLOCK-END token is marked at the current
  position, as in libyaml. Upstream moved it back to before foot comments.
- **`scannerc.go`, tag URIs**: `scan_tag_uri` takes libyaml's `uri_char`
  argument. `,`, `[` and `]` are allowed only in a `%TAG` prefix and in a
  verbatim tag. `scan_tag` accepts `,` after a tag in the flow context.
- **`scannerc.go`, error contexts**: tag-handle errors say "while scanning a tag"
  and "while scanning a tag directive", or "while parsing a tag directive" for
  the second error, as in libyaml.
- **`scannerc.go`, double-quoted escapes**: `\/` is accepted. Upstream accepted
  `\'`, which libyaml rejects.
- **`scannerc.go`, plain scalars in the flow context**: `:` followed by one of
  `,?[]{}` is the error "found unexpected ':'" with the context "while scanning
  a plain scalar". `?` does not end a flow plain scalar.
- **`parserc.go`**: the implicit DOCUMENT-START event has `implicit: true` and
  `end_mark` = the token's start mark. `%YAML 1.2` is accepted.
  `flow_sequence_entry_mapping_value` assigns `token` instead of shadowing it, so
  an empty value's mark is right.

### Deliberately kept from upstream

- The nesting limit: more than 10000 flow levels or block indents fail with
  "exceeded max depth of 10000". libyaml 0.2.5 has no limit. See `TestDepthLimit`.

## Re-vendoring

1. `go mod download -json go.yaml.in/yaml/v3@<version>`, and note `Dir` and
   `Origin.Hash`.
2. In a scratch checkout, copy the six files from `Dir` over a copy of this
   package's vendored files as they were *before* local changes. Recreate that
   copy with `git show <vendoring commit>:<path>`; the vendoring commit is the
   first commit touching this directory, `build(yamlx): vendor the libyaml port`.
   Diff the result to see what upstream changed.
3. Copy the new upstream files here, rename the package to `libyaml`, then
   reapply every `[gct]` change listed above (`git log -p -- internal/yamlx/libyaml`
   shows them). Copy upstream `LICENSE` and `NOTICE` into `LICENSE`.
4. Update the version and commit in this file and in the repository `NOTICE`.
5. Run `go test ./internal/yamlx/libyaml`. The recorded Psych comparisons in
   `testdata/psych/*.json` must still match. For a broader check, run the
   differential tests against a live Psych and C libyaml, as described in
   `psych_test.go` and `libyaml_c_test.go`.
