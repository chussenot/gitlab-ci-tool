# Design: entry validation and core keywords

## Context

See proposal.md for the motivation. The stage, its package split and the data model are
fixed in [architecture.md](../../../docs/explanation/architecture.md) (§3 stage 6, §4
`entry` at L1 and `entry/keyword` at L2, §5 typed views as projections, §6 the `KEY`
codes); the GitLab behaviour is in
[research/entries.md](../../../docs/explanation/research/entries.md). The research was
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
- A derivation on every composed value, including inherited and implicit ones.
- `merged` that matches GitLab for the 40 templates slice 1 withholds (bead `gct-auo.1`).

**Non-Goals:**

- Stages 7 and 8 (normalisation, logical validation, `Result#builds`): slice 3.
- The keywords of slice 3 (`release`, `pages`, `publish`, `id_tokens`, `hooks`,
  `secrets`, `identity`, `dast_configuration`, `coverage`, `dependencies`, `trigger`
  content, `parallel`, `manual_confirmation`, `run`, `inputs`) beyond reporting them.
- CI expression syntax (`rules:if`, `only:variables`), Onigmo regexps
  (`rules:changes:regexp`, `rules:exists:regexp`) and JSON-schema keys
  (`image:docker`, `image:kubernetes`, `environment:kubernetes:managed_resources`,
  `environment:kubernetes:dashboard`): reported, not checked.
- `check --format gitlab`: it stays not implemented (slice-1 design D4).
- De-duplicating or rewording GitLab's messages in the GitLab view.

## Decisions

### D1. `check` does not exit 0 before stage 8 exists

GitLab's `valid` is `YamlProcessor::Result#valid?`: once `Config` is valid,
`run_logical_validations!` (`lib/gitlab/ci/yaml_processor.rb:28-32,64-75`) can still fail
on a stage that does not exist, an undefined need or `on_stop` job, or a `needs` cycle.
These are all reachable with core keywords alone (a job's implicit `stage: test` against a
`stages:` list without `test` is enough). So a configuration whose entry stage finds no
error has not been validated, and `check` keeps exiting 2, saying that entry validation
passed and that logical validation is not implemented. It exits 1 on a certain entry
error. The plan's "check can return 0 from here on" (implementation-plan.md §4, epic
`gct-auo`) and `gct-mn1`'s "exits 0, 1 or 2" contradict this; exit 0 needs the four stage-8
checks of the core keywords, which no slice-2 bead holds.
Alternative rejected: exit 0 on a valid entry stage, which reports "valid" for
configurations GitLab rejects.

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

- D1 contradicts the plan and `gct-mn1`. If `check` must exit 0 in this slice, a bead
  porting the stage-8 checks of the core keywords (`logic.stages`, `logic.needs`,
  `logic.environment`, `logic.dag`) has to join the epic.
- The `reports:lsif` warning embeds the instance's help URL; its text is taken from a
  recording, and a case whose URL depends on the oracle's host is a known difference.
