---
title: "ADR-0012: Check JSON-schema-validated keys with a small json_schemer port over the pinned schemas"
description: "Proposed: the four keys GitLab validates with json_schemer surface the library's own messages, so byte-exact parity needs json_schemer's evaluation order and wording, not a Go JSON Schema library."
audience: contributors
---

# ADR-0012: Check JSON-schema-validated keys with a small json_schemer port over the pinned schemas

- Status: proposed
- Date: 2026-12-18

## Context

GitLab validates four CI keys with `JsonSchemaValidator` (`app/validators/json_schema_validator.rb`),
which runs the `json_schemer` gem (2.4.0, MIT, locked in GitLab's `Gemfile.lock`) against a
schema file shipped with GitLab. Every call sets `detail_errors: true` and `hash_conversion: true`.

| Key | Entry (validator call) | Schema file | Size | Draft | Keywords the schema uses |
|---|---|---|---|---|---|
| `image:`/`services:` `docker`, `kubernetes` (the `executor_opts` attribute) | `lib/gitlab/ci/config/entry/imageable.rb:28` | `lib/gitlab/ci/config/entry/schemas/imageable/executor_opts.json` | 892 B | draft-07 | `type` (one type and a type list), `properties`, `additionalProperties: false`, `minLength`, `maxLength` |
| job `run:` | `lib/gitlab/ci/config/entry/job.rb:37` | `app/validators/json_schemas/ci_job_definition_run_steps.json` | 5,397 B | 2020-12 | `type`, `items`, `$ref` (local `#/definitions/...` only), `oneOf` (nested twice), `not`, `required`, `properties`, `patternProperties`, `additionalProperties: false`, `pattern`, `minLength` |
| `environment:kubernetes:dashboard` | `lib/gitlab/ci/config/entry/kubernetes.rb:38` | `lib/gitlab/ci/config/entry/schemas/kubernetes/dashboard.json` | 553 B | draft-07 | `type`, `properties`, `required`, `additionalProperties: false`, `minLength`, `maxLength` |
| `environment:kubernetes:managed_resources` | `lib/gitlab/ci/config/entry/kubernetes.rb:30` | `lib/gitlab/ci/config/entry/schemas/kubernetes/managed_resources.json` | 308 B | draft-07 | `type`, `properties`, `additionalProperties: false` |

No schema uses `format`, `enum`, `const`, numeric bounds, `anyOf`, `allOf`, `if`, remote
`$ref` or `unevaluated*`. EE does not replace any of the four files: `EE::JsonSchemaValidator`
looks for `ee/<same path>` first, and none exists at the pin. All four files sit outside `ee/`
and `doc/`, so they are under GitLab's MIT Expat licence. `kubernetes:` adds
`size_limit: 64.kilobytes`, checked before the schema, with GitLab's own message.

### Messages are json_schemer's own

With `detail_errors`, `JsonSchemaValidator` adds `error['error']` for every error in
json_schemer's `classic` output, verbatim, on the attribute. The only rewrite is for an error
whose type is `oneOf` (`should use only one of: ...`). `Validator#messages` then prefixes the
entry location and the humanised attribute name and downcases the whole line, as for every
other entry message. GitLab has no `json_schemer` I18n translations, so the gem's English
templates are used.

Recorded with the tier-1 oracle (Ruby 3.3.14) on 60 hand-written inputs (24 for
`executor_opts`, 20 for `run`, 9 for `dashboard`, 7 for `managed_resources`), 44 of them
rejected by the schema. A selection:

| Input | GitLab's errors, in order |
|---|---|
| `image: {docker: {platform: 5}}` | ``jobs:j:image executor opts value at `/docker/platform` is not a string`` |
| `image: {docker: {platform: ''}}` | ``jobs:j:image executor opts string length at `/docker/platform` is less than: 1`` |
| `image: {docker: {foo: bar}}` | ``jobs:j:image executor opts object property at `/docker/foo` is a disallowed additional property`` |
| `image: {kubernetes: {user: [1]}}` | ``jobs:j:image executor opts value at `/kubernetes/user` is not one of the types: ["string", "integer"]`` |
| `image: {docker: {user: 6, platform: 5}}` | `` ... value at `/docker/platform` is not a string``, then `` ... `/docker/user` ...`` (schema order, not input order) |
| `image: {docker: {platform: <65 × é>}}` | ``... string length at `/docker/platform` is greater than: 64`` (code points, not bytes) |
| `dashboard: {flux_resource_path: p}` | `jobs:j:environment:kubernetes dashboard object at root is missing required properties: namespace` |
| `dashboard: x` | `jobs:j:environment:kubernetes dashboard value at root is not an object` |
| `dashboard: {namespace: <70,000 chars>}` | `jobs:j:environment:kubernetes dashboard is too large. maximum size allowed is 64 kb` (GitLab's size check) |
| `managed_resources: {enabled: 1, x: 2}` | ``... managed resources value at `/enabled` is not a boolean``, ``... object property at `/x` is a disallowed additional property`` |
| `run: [{name: 1a, script: echo}]` | ``jobs:j run object at `/0` is missing required properties: step``, ``... : func``, ``jobs:j run string at `/0/name` does not match pattern: ^[a-za-z_][a-za-z0-9_]*$``, ``... object property at `/0/script` is a disallowed additional property``, the pattern error again |
| `run: [{name: a, step: s, func: f}]` | ``jobs:j run value at `/0` matches `not` schema`` (twice), ``... `/0/step` is a disallowed additional property``, ``... `/0/func` ...``, ``jobs:j run object at `/0` is missing required properties: script`` |
| `run: [5]` | ``jobs:j run value at `/0` matches `not` schema`` (twice), ``jobs:j run value at `/0` is not an object`` (twice) |

Accepted: `kubernetes: {user: 1.0}` (json_schemer counts an integral float as an integer),
`user: -1`, a 23-digit integer, 255 two-byte characters for a 255 limit, `docker: {}`,
`run: []`. `dashboard: {}` and `managed_resources: ~` are accepted because the validator is
skipped (`dashboard.present?`, `allow_nil`), not by the schema.

What the evidence shows:

1. **The wording is the library's.** 11 message templates of json_schemer appear (four
   single types, type list, `minLength`, `maxLength`, `pattern`, `required`, `additionalProperties`, `not`), with
   the JSON pointer of the instance, `~0`/`~1` escaping, and Ruby's `Array#inspect` for a
   type list.
2. **The order and the count are the library's too.** For `oneOf` with no matching branch,
   `classic` output walks every failing branch depth-first and yields leaves, so one input
   error can produce several lines, duplicates included. Keywords run in json_schemer's
   meta-schema keyword order (`oneOf` before `properties` before `additionalProperties`),
   `properties` in schema order, `additionalProperties` in input order.
3. **GitLab's `oneOf` rewrite is unreachable at the pin**: it fires only when a `oneOf`
   fails with no failing branch, that is when two branches match. Every `oneOf` in the run
   schema has mutually exclusive branches (`additionalProperties: false`, or `not required`).
   This is by reading the schema; no input reached it.
4. Downcasing applies to the message, so it also lowercases the pattern and pointer
   (`/0/env/a`, `^[a-za-z_]...`): already handled by the entry layer.

The corpus already holds 21 mined cases with these messages
(`testdata/compat/keywords/image-*`, `services-*`, `keyword-other-*`). The first tier-2
calibration ([ADR-0011](0011-ruby-version-is-a-profile-setting.md)) found only Ruby-version
differences across the corpus, so the released image prints the same messages as tier 1.

### What Go libraries answer

Two maintained-or-common Go libraries, run in a scratch module (not this repository's) on
the same schemas and inputs:

| Input | json_schemer (GitLab) | `santhosh-tekuri/jsonschema/v6` v6.0.2 | `xeipuuv/gojsonschema` v1.2.0 |
|---|---|---|---|
| `docker: {platform: 5}` | ``value at `/docker/platform` is not a string`` | `got number, want string` | `docker.platform: Invalid type. Expected: string, given: integer` |
| `docker: {foo: bar}` | ``object property at `/docker/foo` is a disallowed additional property`` | `additional properties 'foo' not allowed` (at `/docker`) | `docker: Additional property foo is not allowed` |
| `dashboard: {flux_resource_path: p}` | `object at root is missing required properties: namespace` | `missing property 'namespace'` | `(root): namespace is required` |
| `dashboard: {foo: 1, namespace: 2, flux_resource_path: ''}` | 3 errors: namespace, flux_resource_path, foo | same 3, same order | same 3, reverse order |
| `run: [{name: a}]` | 3 errors (`step`, `func`, `script` missing) | 1 error: `validation failed` at `/0` | `Must validate one and only one schema (oneOf)` ×2, `step is required` |
| `run: [5]` | 4 errors (`not` ×2, not an object ×2) | 1 error: `validation failed` | `oneOf` failure, `Invalid type. Expected: object, given: integer` |

Both libraries agree with json_schemer on validity for every probe (integral floats,
code-point lengths included). Neither reproduces a single message, and neither reproduces
the error list for `oneOf`: santhosh-tekuri folds a failed `oneOf` into one error (its
detailed tree has the causes but in its own shape), xeipuuv reports the `oneOf` node itself
and stops at the first failing branch. `xeipuuv/gojsonschema` supports up to draft-07 and its
last release is 2019-10; `santhosh-tekuri/jsonschema/v6` (Apache-2.0, last release 2025-05,
depends on `golang.org/x/text`) supports 2020-12. Other modules that exist in the proxy and
were not run: `github.com/kaptinlin/jsonschema` (v0.9.x, pre-1.0),
`github.com/google/jsonschema-go` (v0.4.x, pre-1.0), `github.com/qri-io/jsonschema` (v0.2.1).

## Options

Ranked by parity, then by the cost of keeping it when GitLab bumps a schema.

1. **A port of the part of json_schemer these schemas use, over the vendored schema files.**
   Copy the four schema files verbatim (MIT, from `lib/` and `app/`) into the repository and
   embed them. Port from json_schemer 2.4.0 the evaluator for exactly the keywords they use
   (about 12), its keyword order, the `classic` flattening, `Location` escaping and their
   message templates. Loading a schema that uses any other keyword is an error that a test
   catches, so a schema bump that needs more of the library fails loudly instead of
   approximating. Parity: byte-exact, including order and duplicates. Size: roughly 400-600
   lines of Go plus tests; the Ruby it ports is about 1,800 lines, most of it for keywords and
   output formats not used here. Maintenance: a pin bump re-copies four files; a check can
   compare them byte for byte with the pinned checkout, as `upstream-check` does for ported
   code. No dependency. The port carries json_schemer's MIT notice (David Harsha), as
   `internal/yamlx` carries libyaml's.
2. **A hand port of each schema as Go code.** Same parity in principle, same message
   templates, but the `run` schema's `oneOf`-within-`oneOf` order and duplicates have to be
   hand-written to match the library's walk; every schema change is a code change that
   reviewers must re-derive from json_schemer's behaviour. Size similar to option 1 for four
   schemas, growing per schema. No dependency.
3. **A Go JSON Schema library (`santhosh-tekuri/jsonschema/v6`) as a new runtime
   dependency.** Parity: validity only out of the box. For messages, a translation layer must
   map each library error to json_schemer's template and pointer, and for `oneOf` re-walk the
   library's tree to reproduce json_schemer's branch order and duplicates: that layer is
   option 1's hardest part, on top of a 5,000-line dependency the project does not otherwise
   need. Breaks the standard-library-only rule (needs this ADR plus pinning), adds a
   transitive `golang.org/x/text`, and couples parity to two libraries' release cycles.
   `xeipuuv/gojsonschema` is worse on every axis (no 2020-12, unmaintained, partial errors).
4. **Category-only comparison of schema errors.** Report one GitLab-view error per key
   (`<key> is invalid`-style, or the first error only) and mark every such case as a known
   difference. Parity: validity only, against the project's byte-exact rule for the GitLab
   view; the 21 mined cases and any new ones go into `known-differences.yaml`. Least code,
   but permanent noise in the comparison and a visible gap for the only users these keys
   have (`run:` step authors, Kubernetes dashboards).

A build-time generator (schema files → Go validators) was considered as a variant of
option 1: it moves the same json_schemer semantics into generated code and adds a generator
to maintain, for four small files that an interpreter reads at start-up in microseconds. Not
worth it at this size.

## Decision

Proposed: **option 1**. Vendor the four pinned schema files and port json_schemer 2.4.0's
evaluation for the keywords they use, so the GitLab view of these keys is byte-exact, order
and duplicates included; reject at load time any schema that needs more. Validation stays
offline and standard-library only. The person deciding may prefer option 4 if slice 3's
budget is short; it can be replaced by option 1 later without changing any interface.

## Consequences

- `gct-2hn` builds a small package under `internal/entry` (or a leaf package it imports)
  with the evaluator, the embedded schemas and `// Upstream:` headers naming both
  `app/validators/json_schema_validator.rb` and the json_schemer files ported; the
  upstream map needs a way to name a gem file (path inside `json_schemer-2.4.0`).
- The probe inputs recorded here become fixtures before the code, with the 21 mined cases.
- A GitLab re-pin re-copies the schema files; a check fails if they differ from the pinned
  checkout. A json_schemer bump in GitLab's lock is a re-port of the touched templates.
- The `size_limit` check and its message (`is too large. maximum size allowed is 64 kb`) are
  GitLab's, not json_schemer's; they need `number_to_human_size` for 64 KiB only.
- If accepted, no new runtime dependency is added and ADR-0002's traceability rule covers
  the port.

## Not verified

- Tier 2 was not rerun for the 40 new probes; the claim that the released image answers the
  same rests on the earlier calibration of the 21 mined cases.
- The 3.4.13 Ruby profile was not recorded for the probes; no message here uses
  `Hash#inspect`, the one inspect form that changed.
- GitLab's `oneOf` rewrite is judged unreachable by reading the schema, not by a recording.
- The line counts for options 1 to 3 are estimates, not measured implementations.
