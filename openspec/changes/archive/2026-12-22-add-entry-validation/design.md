# Design: entry validation and core keywords

## Context

See proposal.md for the motivation. The stage, its package split and the data model are
fixed in [architecture.md](../../../../docs/explanation/architecture.md) (§3 stage 6, §4
`entry` at L1 and `entry/keyword` at L2, §5 typed views as projections, §6 the `KEY`
codes); the GitLab behaviour is in
[research/entries.md](../../../../docs/explanation/research/entries.md). The research was
written against 19.8.0-pre; every behaviour this change states was re-read in the Ruby at
the pin (19.7.0-ee, `e550935b1397`, `/root/oracle/gitlab`). Where the two differ, the pin
wins: `Processable#value` has no `description` key at 19.7.0.

Constraints:

- The diagnostic model is ADR-0006: GitLab view compared, extended view helpful.
- The measuring instrument is `add-compat-harness`; a requirement counts as met when its
  cases pass against tier-1 recordings at 19.7.0-ee, calibrated against tier 2.
- No new module dependency. JSON-schema-validated keys wait for the dependency ADR of
  slice 3.
- Settings and feature flags come from the `gitlabversion.Profile`
  (`ci_max_caches_per_job` 4; the flags of entries.md §8 at their upstream defaults, all off).

## Goals / Non-Goals

**Goals:**

- GitLab's `Config#errors` and `#warnings`, byte for byte and in order, and its
  `Config#stages` and `Config#jobs`, for configurations using the core keywords.
- GitLab's `valid` and first logical error for those configurations (D1).
- A derivation on every composed value, including inherited and implicit ones.
- `merged` that matches GitLab for the 40 templates slice 1 withholds (bead `gct-auo.1`).

**Non-Goals:**

- Stage 7 (`parallel`, `parallel:matrix`, the normaliser's errors), `Result#builds`, and the
  stage-8 checks of later-slice keywords (`trigger:include` jobs, `pages:publish`,
  `identity`): slice 3. The five stage-8 checks of the core keywords are in this slice (D1).
- The keywords of slice 3 (`release`, `pages`, `publish`, `id_tokens`, `hooks`,
  `secrets`, `identity`, `dast_configuration`, `coverage`, `dependencies`, `trigger`
  content, `parallel`, `manual_confirmation`, `run`, `inputs`) beyond reporting them.
- CI expression syntax (`rules:if`, `only:variables`), Onigmo regexps
  (`rules:changes:regexp`, `rules:exists:regexp`) and JSON-schema keys
  (`image:docker`, `image:kubernetes`, `environment:kubernetes:managed_resources`,
  `environment:kubernetes:dashboard`): reported, not checked.
- The `jobs` array of the CI Lint format: it needs `Result#builds` (slice 3) and is omitted (D10).
- De-duplicating or rewording GitLab's messages in the GitLab view.

## Decisions

### D1. `check` exits 0 once the stage-8 checks of the core keywords pass

GitLab's `valid` is `YamlProcessor::Result#valid?`: once `Config` is valid,
`run_logical_validations!` (`lib/gitlab/ci/yaml_processor.rb:28-32,64-75`) can still fail
on a stage that does not exist, an undefined need or `on_stop` job, or a `needs` cycle.
These are all reachable with core keywords alone (a job's implicit `stage: test` against a
`stages:` list without `test` is enough). The owner's decision (bead `gct-auo.6`) is to port
those four checks in this slice (bead `gct-auo.8`, spec `logical-validation`): the stage
exists and is not a reserved policy stage (recorded in the EE fixtures `ee-reserved-stage-*`), needed jobs exist in the same or an earlier
stage and are not duplicated, an `on_stop` job exists and stops the same environment, and
`needs` has no cycle. A fifth, `dependencies` (depended jobs exist in the same or an earlier
stage), was added by a later owner decision (bead `gct-auo.13`): without it `check` could not
answer for any job that lists `dependencies`. Stage 7 needs no port for this: `Config::Normalizer` returns the jobs
unchanged when no job has `parallel` and `ci_check_limits_during_job_normalization` is off
(its upstream default, read from the profile).

`check` exits 0 when all of these hold: stages 1 to 8 ran, no diagnostic is `TOOL` (nothing
out of scope was met, at any stage), and no stage reported a GitLab-view error. The compat
cases pin that GitLab's recording says `valid: true` in exactly those cases. It exits 1 on a
certain error from any stage (a `LOG` error is certain only when no `TOOL` diagnostic was
reported, `logical-validation` spec), and 2 otherwise. In this slice, exit 2 is still forced
by: `rules:if` and `only:variables` expression syntax; Onigmo regexps (`rules:changes:regexp`,
`rules:exists:regexp`); the JSON-schema keys (`image:docker`, `image:kubernetes`,
`environment:kubernetes:managed_resources`, `environment:kubernetes:dashboard`); a need's
`parallel`; and every later-slice keyword, which carries the stage-8 checks GitLab runs for it
(`dependencies`, `trigger:include` jobs, `pages:publish`, EE `identity`, the needs expanded by
`parallel`).
Alternatives rejected: never exit 0 in this slice, saying that entry validation passed and
logical validation is not implemented (the earlier version of this decision): correct, but
`check` would be useless for exactly the configurations the slice supports, and the
checks are small and already have mined cases. Exit 0 on a valid entry stage alone: it
reports "valid" for configurations GitLab rejects.

### D2. The framework mirrors GitLab's three passes, not a schema check

Each entry node runs, in this order: its `:new` validators at construction (key and parent
already known, no children), child creation only if `:new` found nothing, composition of
the children, its `:composed` validators (which clear and re-run every context-less
validator), then inheritance. Errors are read after composition as own messages, then the
children's, recursively. Reproducing this literally is what makes gating, the spurious
`:composed` errors of invalid nodes and the duplicated `default:` errors fall out without
special cases. Alternative rejected: validate a declarative schema in one pass and patch the
order afterwards, which cannot reproduce gating.

### D3. Inheritance shares the default's node; every path reports it

A job that inherits `image` holds the very node `default:` composed (and `default:` may
hold the top-level `image`). The GitLab view therefore repeats that node's errors and
warnings once per holder, with the node's own location (`default:image`, `image`). The
extended view de-duplicates them into one diagnostic whose related locations name every
job that inherited it. The composed value carries a `default` derivation pointing at the
default's value; it is never copied.

### D4. Typed views are read from the tree; new values get derivations

Entry nodes keep the `tree.Node` they were built from. A composed value that is the same
as the merged value is that node. A value GitLab builds (a flattened `script`, `image: x`
as `{name: x}`, a stringified variable) is a new node with a `normalize`
derivation whose input is the source node; a value GitLab adds with no source (`stage:
test`, the implicit `only`, cache defaults with no source key) is an `inject`. A Ruby Symbol
in GitLab's value (`name: :build`, `scheduling_type: :dag`) stays a symbol node, as the
oracle records it (`{"$sym": "dag"}`).

### D5. Unimplemented checks are `TOOL`, and certainty follows the gate

A keyword outside the core set, or a check needing an engine the tool lacks (see Non-Goals),
yields one `TOOL` diagnostic at its position and makes the result incomplete. Entry
errors are collected, not raised, so a `KEY` diagnostic stays certain unless something the
tool skipped could have changed whether GitLab reports it: a skipped check in the `:new`
validation of one of its ancestors (GitLab might not have created the node at all), or a
`:composed` check that reads the skipped value. Those diagnostics are marked not certain.
Root-level classification is unaffected: it reads keys only.

### D6. Locations and messages come from one formatter

The GitLab-view message is `"<location> <attribute> <message>"` lowercased whole (Ruby
Unicode `String#downcase`), with `jobs ([a-z\s]+) config should implement` rewritten to
underscores; the attribute is ActiveModel's `humanize` (leading `_` dropped, trailing `_id`
dropped, `_` to space, capitalised before the downcase); `:base` has no attribute. Messages
GitLab builds outside the validator (the `UnknownStrategy` messages, `variable definition
must be either a string or a hash`, the `default:` conflict) bypass it and keep their case.
The extended view keeps the original case, indexes (`rules[1]`) and positions.

### D7. `merged` gets GitLab's in-place rewrites after stage 6

GitLab's `Config#to_hash` is the hash its entries hold, and `artifacts`, `retry`,
`allow_failure` and `release:assets` rewrite it when their value is read. The value is
read for every job when `Config` is valid (logical validation reads `Config#jobs`), not
when it is invalid. The engine therefore derives the GitLab-view `merged` from the stage-5
tree plus the rewrites of entries stage 6 read, each with a `normalize` derivation, and
`internal/entryrewrite`'s guard goes. `dump --stage merged` prints that view; the stage-5
tree stays available to provenance queries.

### D8. O2 is recorded as a new oracle field

The oracle records `jobs` as `Result#builds`, which is stage 7-8 output and is null
whenever logical validation fails. O2 needs `Config#stages` and `Config#jobs` whenever
`Config` is valid, so recordings gain `composed: {stages, jobs}` (null when `Config` is
invalid or was never built). Existing recordings are re-recorded; no other field changes.

### D9. Durations are an exact port, with GitLab's raising mode

`config/initializers/chronic_duration.rb` sets `ChronicDuration.raise_exceptions = true`,
so an unparsable string raises and the validator reports it; the empty string parses to
nil. The port returns (seconds, ok, error) and keeps both behaviours. The timeout limit is
the constant `ChronicDuration.output(Project::MAX_BUILD_TIMEOUT)`, `"1 mo 10 hrs 29 mins 6
secs"` (2 629 746 s); the port does not need `output`. A limit comparison is GitLab's
`value.from_now < limit.from_now`: two successive clock reads, so a value equal to the
limit passes; the port compares with `<=` and a recorded case pins it.

### D10. `check --format gitlab` answers in the CI Lint shape and fails safe

The plan deferred the format from slice 1 to this slice. `check --format gitlab` prints one
JSON object with the keys of GitLab's CI Lint API that the tool can answer exactly: `valid`,
`errors`, `warnings`, `merged_yaml` and `includes`, all taken from the GitLab view. `jobs`
is omitted, not approximated: it is `Result#builds`, which arrives in slice 3.

`valid` is true only when `check` exits 0. When the analysis is incomplete (exit 2),
`valid` is false and a tool-specific key `not_checked` lists what was not checked, one
string per diagnostic that makes the analysis incomplete (an unsupported feature, an
unreadable source), in diagnostic order, so the list is never empty. The format implies
`--mode lint`, the entry point the API uses, unless `--mode` is given. The key is present whenever the analysis is incomplete: always on exit 2, and on
exit 1 when a keyword was not checked, because `errors` may then lack errors GitLab
reports. An answer without it is a complete one. Alternative considered: refusing the format on
exit 2. Rejected because a script that reads only `valid` already fails safe with
`valid: false`, and one that wants the reason can read `not_checked`; a refusal gives
neither the errors found so far. The cost is that `valid: false` with empty `errors` is an
answer GitLab never gives; `not_checked` is what tells it apart. The exit codes are those
of D1, whatever the format.

## Risks / Trade-offs

- [Message order differs in a corner the research did not cover] → order is taken from
  validator declaration order in the Ruby, then pinned by mined cases (`gct-7ke`) before
  each keyword is written.
- [Most real configurations use `rules:if`, so they stay incomplete] → accepted for this
  slice; the expression parser is slice 4/5 work. Reported, not approximated.
- [EE strategies change `needs` messages] → the pin is EE; `needs:pipeline` and
  `needs:project` follow EE, and a CE profile is not offered.
- [Recording the new `composed` field touches every entry case] → one re-record run; the
  runner ignores the field for cases recorded before it existed.

## Migration Plan

`docs/reference/cli.md` gains `dump --stage composed`, the `KEY` codes and the stage-6
wording of `check` (`gct-e5q`). The diagnostics page is regenerated. No data to migrate.

## Open Questions

- The `reports:lsif` warning embeds the instance's help URL; its text is taken from a
  recording, and a case whose URL depends on the oracle's host is a known difference.
