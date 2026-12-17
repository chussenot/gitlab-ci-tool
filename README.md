# gitlab-ci-tool

An offline, deterministic reimplementation of how GitLab parses, composes and validates
`.gitlab-ci.yml`, written in Go, that also explains **where every value comes from**.

GitLab tells you *that* a configuration is invalid, and CI Lint shows the merged result. It
does not tell you which include, `extends` ancestor, `!reference`, YAML anchor or `default:`
block produced a value, or what that value overrode. It also needs a server, a token and a
project. `gitlab-ci-tool` aims to reproduce GitLab's behaviour exactly, prove it with
differential tests against GitLab's own code, and keep the full derivation of every value.

## Status

**Phase 0 (research and design) is complete. There is no implementation yet, and the tool
makes no compatibility claim.** What exists:

- a study of GitLab's configuration engine, read from source and checked by running GitLab's
  own code ([docs/research/study.md](docs/research/study.md));
- the architecture, provenance model, testing strategy and decisions;
- an implementation plan whose first slice is local composition with provenance, end to end
  ([docs/implementation-plan.md](docs/implementation-plan.md));
- two reproducible experiments under [`tools/`](tools/).

## What it will do

Given these three files:

```yaml
# .gitlab-ci.yml
include: templates/language.yml
build:
  extends: .go-template
  image: golang:1.25
```

```yaml
# templates/language.yml
include: templates/base.yml
.go-template:
  extends: .base-template
```

```yaml
# templates/base.yml
.base-template:
  image: alpine
  tags: [docker]
  script: [make]
```

the tool answers "where does each value of `build` come from?" (illustrative output; the
format will be fixed by golden tests):

```
$ gitlab-ci-tool trace --job build
build                                   .gitlab-ci.yml:2:1
  extends .go-template                  templates/language.yml:2:1   included by .gitlab-ci.yml:1
    extends .base-template              templates/base.yml:1:1       included by templates/language.yml:1

  image   golang:1.25                   .gitlab-ci.yml:4:10
          overrides alpine              templates/base.yml:2:10      via extends .go-template → .base-template
  tags    [docker]                      templates/base.yml:3:9       via extends .go-template → .base-template
  script  [make]                        templates/base.yml:4:11      via extends .go-template → .base-template
  stage   test                          GitLab implicit default
```

Planned commands ([architecture.md §7](docs/architecture.md#7-command-line)):

| Command | Purpose |
|---|---|
| `check` | Validate exactly as GitLab would, then report what GitLab would hide |
| `explain PATH` | Where one value comes from and what it overrode |
| `trace --job NAME` | Full derivation of one job |
| `includes` | The include graph, including includes skipped by rules |
| `dump --stage STAGE` | The configuration after any processing stage, optionally annotated |
| `diff` | Semantic diff of two configurations or two git revisions, with provenance |
| `simulate --context FILE` | Later: which jobs a pipeline would contain, and why |

All commands run offline by default, give identical output for identical input, support JSON,
and use meaningful exit codes. External includes (`project`, `component`, `remote`) are pinned
in a lockfile. The tool never runs jobs.

## How it works

- **GitLab's stages, in GitLab's order.** Load and interpolate, includes, `extends`,
  `!reference`, edge stages, Entry tree (validation and `default:` inheritance), normalisation,
  logical validation. One Go package per stage, mapped to the upstream Ruby files.
- **Provenance in the data model.** Every value node carries a derivation back to source
  positions, through includes, anchors, merge keys, `extends`, `!reference` and defaults.
- **Two views of diagnostics.** Exactly what GitLab reports, and what it hides.
- **Compatibility is measured.** Fixtures are recorded by running GitLab's own Ruby code at a
  pinned version and replayed offline in Go CI. The compatibility matrix is generated from
  those results.

## Documentation

| Document | What it covers |
|---|---|
| [docs/research/study.md](docs/research/study.md) | Phase 0 summary: verdict, findings, risks, open questions, decisions needed |
| [docs/architecture.md](docs/architecture.md) | Stages, packages, data model, diagnostics, CLI, and where the design departs from the initial brief |
| [docs/provenance.md](docs/provenance.md) | The provenance model |
| [docs/testing.md](docs/testing.md) | Differential testing, fixtures, invariants |
| [docs/gitlab-compatibility.md](docs/gitlab-compatibility.md) | Compatibility matrix, behaviours to reproduce, known differences |
| [docs/implementation-plan.md](docs/implementation-plan.md) | Vertical slices, the first slice in detail, decisions needed |
| [docs/decisions/](docs/decisions/) | Architecture decision records |
| [docs/research/](docs/research/) | Detailed research notes with upstream `path:line` references |

## Experiments

| Path | What it shows |
|---|---|
| [`tools/oracle-spike`](tools/oracle-spike/) | GitLab's real configuration code runs outside Rails, with about 70 stubs, in 0.7 s per configuration |
| [`tools/yaml-divergence`](tools/yaml-divergence/) | How Psych (as GitLab calls it) differs from Go YAML libraries, on 90 tricky inputs |

## Licence

Not yet chosen; see [implementation-plan.md §6](docs/implementation-plan.md#6-decisions-needed-before-slice-0).
GitLab is a trademark of GitLab Inc. This project is not affiliated with or endorsed by
GitLab Inc.
