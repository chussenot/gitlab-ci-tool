---
title: "ADR-0004: YAML layer = vendored libyaml port + our own Psych-compatible constructor"
description: "The YAML layer is a vendored libyaml port with our own Psych-compatible constructor."
audience: contributors
---

# ADR-0004: YAML layer = vendored libyaml port + our own Psych-compatible constructor

- Status: accepted (2026-12-22, owner; amended 2026-12-23)
- Date: 2026-12-17

## Context

GitLab does not load CI YAML with a standard YAML library call. Its loading layer
([research/yaml-and-interpolation.md](../research/yaml-and-interpolation.md) §A) is:

1. **`MultiDocYaml`**: the *raw text* is split with the regex `/^---\s+/` into at most 3
   pieces before any YAML parsing. Each piece is parsed as its own stream and only its first
   document is read. A header plus two documents silently drops the middle one; an indented
   body after `---` fails; `%YAML 1.2` and `%TAG` fail; error line numbers are relative to the
   piece.
2. **`Psych.safe_load`** on libyaml 0.2.5, with `permitted_classes: [Symbol, Reference]`,
   `permitted_symbols: []`, `aliases: true`. Psych resolves scalars with its own **YAML 1.1**
   scanner (`on`/`yes`/`off` are booleans in any case, `1:20` is 4800, `010` is 8, `1,000` is
   1000, `1e3` is a string, dates raise `Tried to load unspecified class: Date`).
3. **Psych merge-key semantics**, which differ from the YAML merge-key spec: `<<` overwrites
   keys written above it, a repeated `<<` applies in order, a quoted `"<<"` still merges,
   `<<: *scalar` becomes a literal key.
4. **Ruby Hash semantics**: duplicate keys are accepted (last value, first position); keys keep
   their Ruby type (Integer, `true`, `nil`, Array); `deep_symbolize_keys` makes `a:` and `:a:`
   collide.
5. Size and depth limits, one of which (`The parsed YAML is too big`) is computed with
   `ObjectSpace.memsize_of`.

The differential experiment in [`tools/yaml-divergence/`](../../../tools/yaml-divergence/) ran
90 tricky inputs through Psych (as GitLab calls it) and three Go libraries. 47 of them
diverge for at least one library:

- **`goccy/go-yaml` corrupts data**: it drops a tab inside a plain scalar, keeps a BOM in a
  key, gives `<<: [*a, *b]` the wrong precedence, turns a cyclic alias into `null`, and
  expands alias bombs without limit.
- **`yaml.v3` and `yaml/v4`** resolve YAML 1.2 Core, reject duplicate keys and repeated `<<`,
  and follow the spec's merge precedence. `v4` also drifts from libyaml at the scanner level
  (it accepts `-<TAB>b`).
- The **libyaml port inside `yaml.v3`** (`scannerc.go`, `parserc.go`, `readerc.go`, …) matched
  libyaml's accept/reject decision on every corpus input except `%YAML 1.2`, which GitLab
  rejects in the splitter before libyaml sees it.

Provenance ([provenance.md](../provenance.md)) needs more than any library's public API
exposes:

- start **and end** positions for every node (the `yaml.v3` `Node` type has only a start);
- **byte offsets** (the port's `yaml_mark_t.index` counts characters, not bytes);
- separate positions for keys and values, and for anchors, aliases, tags and `<<` keys.

GitLab-compatible error messages need libyaml's `problem`, `context` and **context mark**,
formatted as Psych does: `(<file>): <problem> <context> at line L column C`. The port keeps
these in `yaml_parser_t` but its public errors flatten them to `yaml: line N: <problem>`.

## Decision

The YAML layer is the `internal/yamlx` package, built in four parts.

1. **Vendored scanner and parser.** Copy the libyaml-derived files from `go.yaml.in/yaml/v3`
   (the YAML organisation's maintained fork of `gopkg.in/yaml.v3`) into
   `internal/yamlx/libyaml`: `apic.go`, `parserc.go`, `readerc.go`, `scannerc.go`,
   `yamlh.go`, `yamlprivateh.go`. These files are MIT-licensed (libyaml, Kirill Simonov); keep
   their headers and add a `NOTICE` entry. Record the upstream module version in a
   `VENDORED.md` and keep local changes minimal and diffable:
   - add a byte offset to `yaml_mark_t`;
   - export the event stream, `problem`, `problem_mark`, `context`, `context_mark`;
   - nothing else. The emitter, resolver, decoder and `Node` composer are not vendored.

2. **Our own composer and constructor**, emulating `Psych::Visitors::ToRuby` and
   `Psych::ScalarScanner` exactly:
   - events → `tree.Node` with start/end positions, tags, styles, anchors and aliases.
     Aliases share the anchored node and record an `alias` derivation, as Ruby shares objects;
   - YAML 1.1 scalar resolution ported line by line from Psych's `ScalarScanner#tokenize`,
     with a switch for the Psych 5.1/5.2 difference (`0x_`);
   - `safe_load` restrictions: Symbol and `!reference` only; dates, times, `!!set`,
     `!ruby/*` raise the same "Tried to load unspecified class" errors;
   - Psych merge keys (document order, in place, earliest sequence item wins, literal `'<<'`
     fallback), duplicate keys (last value, first position, `duplicate-key` derivation),
     typed keys and a separate symbolization pass with collision handling;
   - `!reference` produces a transient `Reference` node; an anchor on it is not registered;
   - limits: raw size and depth exactly; parsed size approximately (see Consequences).

3. **Our own document splitter**, a port of `MultiDocYaml` and `Yaml::Result`: the regex
   split with limit 3, the leading-directive join, empty-piece rejection, the header rule
   (`has_header?`, content = last document). Each piece keeps its starting byte offset and
   line, so positions are absolute in the file; the GitLab-facing error text keeps the
   piece-relative line, as GitLab prints it.

4. **Psych-format errors** built from `problem`, `context` and the context mark, plus the
   loader's rescue table (`Invalid configuration format`, `Invalid YAML syntax`, the HTML
   sniffing, the masked include-location prefix).

The target Psych version is the one bundled with the pinned Ruby
([ADR-0007](0007-pin-upstream-gitlab-version.md)); Ruby 3.4.13 is expected to ship Psych
5.2.x, which must be confirmed when the tier-1 oracle moves to Ruby 3.4.
[Decided since: see [as built](#as-built-2026-12-22).]

## Alternatives considered

Ranked from closest to the decision to furthest.

1. **Use the `yaml.v3` `Node` API as the event source, with our own constructor on top.**
   No vendoring, and the constructor work is the same. It loses end positions, byte offsets
   and the problem/context data needed for exact error text. Acceptable as a temporary
   stepping stone if vendoring blocks slice 1, because the constructor would not change.
2. **cgo bindings to libyaml 0.2.5.** Byte-identical scanner errors, but cgo complicates
   cross-compilation, static binaries and fuzzing. Kept as a possible build-tagged oracle
   mode, not the default.
3. **`go.yaml.in/yaml/v4`.** Active development, but it is moving toward YAML 1.2 behaviour
   at the scanner level, and its API is not frozen.
4. **A scanner written from scratch.** All the risk of the libyaml port with none of its
   proven behaviour.
5. **`goccy/go-yaml`.** Rejected: it silently corrupts data (see Context).

## Consequences

- We own about 6.5k lines of vendored MIT code. Upstream security fixes must be ported by
  hand; `VENDORED.md` names the upstream version so drift is visible.
- The constructor is small (an estimated 1–2k lines) but must be tested against a large
  golden corpus. The experiment's corpus becomes `testdata/compat/yaml/` fixtures recorded
  with the tier-1 oracle ([ADR-0008](0008-oracle-strategy.md)).
- Positions are first-class from the first byte, which the provenance model depends on.
- **Known differences that cannot be closed exactly:**
  - `The parsed YAML is too big` depends on Ruby's `memsize_of`. We approximate it with a
    per-version slot model and report results near the limit as uncertain. Recorded in
    `known-differences.yaml`.
  - libyaml error texts are copied strings in the port, but not every error path has been
    fuzzed against libyaml. Until a differential fuzz run passes, YAML syntax errors are
    compared by **category and position**, not by exact text (the `category` policy in
    [testing.md](../testing.md)).
  - GitLab crashes on content that is UTF-8-tagged but invalid; we report an internal-error
    diagnostic instead of crashing.

## As built, 2026-12-22

The decision above stands as accepted; this section lists where what was built differs from the
text, without changing the decision.

Changed by a later decision:

- **The target Psych.** [Decision](#decision) expects the 5.2.x of Ruby 3.4.13, to be confirmed.
  [ADR-0011](0011-ruby-version-is-a-profile-setting.md) makes the Ruby a setting: Psych 5.1.2 on
  Ruby 3.3.14, the default, and Psych 5.2.2 on Ruby 3.4.13.

Built differently:

- **Local changes to the vendored files.** [Decision](#decision), point 1, allows a byte offset, the
  exported events and errors, and "nothing else". Differential testing found places where the Go
  port had drifted from libyaml 0.2.5. The copy also corrects those and no longer scans comments,
  which changed the order of errors. `internal/yamlx/libyaml/VENDORED.md` lists every change.
- **The parsed size.** [Consequences](#consequences) describes a size model per version and an
  entry in `known-differences.yaml`. The model is that of Ruby 3.4.13 for both Rubies
  (`internal/yamlx/deepsize.go`). A size too close to the limit is reported as not checked, with
  exit code 2. `testdata/compat/known-differences.yaml` is empty; the difference is listed in
  [GitLab compatibility](../../reference/gitlab-compatibility.md#known-differences-by-design).

Not built:

- The differential fuzz run of [Consequences](#consequences). YAML syntax errors are still compared
  by category and position.
  [Built since: see [as built, 2026-12-23](#as-built-2026-12-23-accepted-owner).]

## As built, 2026-12-23 (accepted, owner)

**Accepted by the owner on 2026-12-23** (bead `gct-vsc.9`). The differential fuzzer that the section
above lists as not built exists, and the comparison it was the condition for has changed. The
decision stands.

Built:

- **The differential fuzzer**, [`tools/difffuzz`](../../../tools/difffuzz). It mutates the committed
  compatibility cases, records what GitLab's own code answers with the tier-1 oracle, and compares
  that with the tool's answer as the replay does
  ([testing.md §2.5](../testing.md#25-differential-fuzzing)). `difffuzz.yml` schedules it every night.
- **Its known list**, `tools/difffuzz/known.txt`: one signature per line, each with its reason. A
  divergence or a crash of GitLab that is not listed fails the run. Today every entry is a
  `gitlab-crash` that the tool does not check.
- **Two classes for an input the oracle refuses**, for which there is no recording to compare
  ([how to read them](../../how-to/record-compatibility-fixtures.md#read-the-refused-inputs)):
    - `gitlab-crash`: GitLab's own code raised an exception that the recorder does not accept. It
      fails the run unless it is listed.
    - `refused`: a limit of the recorder, or text that is not valid UTF-8. It says nothing about
      GitLab and never fails the run.

Changed:

- **YAML syntax errors are compared by exact text at tier 1.** The tool must report exactly one
  error, a YAML syntax error, at the recorded line and column and with the recorded text
  (`internal/compat/compare.go`,
  [Comparison](../../reference/fixture-format.md#comparison)). This replaces the `category` policy of
  [Consequences](#consequences), which was to last until a differential fuzz run passed. Bead
  `gct-ct9` holds the account of that run.

What does not change:

- **Tier 2 compares them exactly too** (bead `gct-vsc.10`). It falls back to one error at the
  recorded line and column only when the instance's Psych or libyaml version is known to differ
  from the recording's (rule `yaml-syntax-other-version`, `tools/oracle/lib/tier2.rb`).
- The fuzzer compares under the default Ruby only.
