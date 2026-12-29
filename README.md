---
title: gitlab-ci-tool
description: An offline, deterministic Go reimplementation of how GitLab parses, composes and validates .gitlab-ci.yml, that explains where every value comes from.
audience: everyone
---

# gitlab-ci-tool

An offline, deterministic reimplementation of how GitLab parses, composes and validates
`.gitlab-ci.yml`, written in Go, that also explains **where every value comes from**.

GitLab tells you *that* a configuration is invalid, and CI Lint shows the merged result. It
does not tell you which include, `extends` ancestor, `!reference`, YAML anchor or `default:`
block produced a value, or what that value overrode. It also needs a server, a token and a
project. `gitlab-ci-tool` aims to reproduce GitLab's behaviour exactly, prove it with
differential tests against GitLab's own code, and keep the full derivation of every value.

## Status

**Phase 0 (research and design) is complete, and slice 5 works: composition with
provenance, every include form, `spec:` inputs, validation of every keyword, and pipeline
simulation.** The tool
composes a configuration (local, template and external includes, `include:rules`,
`spec:inputs`, `extends`, `!reference`, `.pre`/`.post`), validates the
keywords, expands `parallel`, runs the logical checks, builds the jobs GitLab would create,
explains where each value comes from, and says which jobs a pipeline would have in a given
context. It says a
configuration is valid only when it checked everything; what it does not check yet, it
reports. What exists:

- a study of GitLab's configuration engine, read from source and checked by running GitLab's
  own code ([Phase 0 study](docs/explanation/research/index.md));
- the architecture, provenance model, testing strategy and decisions;
- the first five slices of the implementation plan
  ([implementation plan](docs/explanation/implementation-plan.md));
- two reproducible experiments under [`tools/`](tools/);
- the harness: pinned toolchain, CI, documentation site, releases, and the agent workflow
  (OpenSpec, beads, pact, recount).

## What works today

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

the tool answers "where does `build.image` come from?" (real output, without the tree of operations that follows it):

```
$ gitlab-ci-tool explain build.image
build.image = "golang:1.25"
  written at  .gitlab-ci.yml:4:10
  overrides   "alpine" (by extends)
    written at  templates/base.yml:2:10
    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
    via         extends .go-template → .base-template (templates/language.yml:3:12)
```

The same files give the merged configuration (`dump`), the include graph (`includes`), the
derivation of a whole job (`trace --job build`) and what a source line reaches
(`where-used`). `check` validates the configuration and says whether it is valid. [Walk through it](docs/tutorials/first-provenance.md).

`diff` compares two configurations, or two git revisions, value by value. External
includes (`project`, `remote`, `component`) are pinned in a committed lockfile, so every
command but `lock` runs offline. `simulate` says which jobs a pipeline would
have in a given context, and which rule decided. Commands give identical output for identical input, and support JSON. The tool never runs jobs.

## Examples

[`examples/`](examples/README.md) has six small projects that together use every command except `completion` (shell set-up). The
[tour](docs/tutorials/command-tour.md) goes through them in the order you would use the commands on your
own project. To get the binary, see [Install gitlab-ci-tool](docs/how-to/install.md).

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

The documentation is in [`docs/`](docs/index.md), sorted on the four
[Diátaxis](https://diataxis.fr/) sections, and published at
<https://chussenot.github.io/gitlab-ci-tool/>.

| Section | Start with |
|---|---|
| [How-to guides](docs/how-to/index.md) | [Install gitlab-ci-tool](docs/how-to/install.md), [Find where a value comes from](docs/how-to/find-where-a-value-comes-from.md), [Set up a development environment](docs/how-to/development.md), [Cut a release](docs/how-to/release.md) |
| [Reference](docs/reference/index.md) | [Command line](docs/reference/cli.md), [GitLab compatibility](docs/reference/gitlab-compatibility.md), [Development harness](docs/reference/harness.md) |
| [Explanation](docs/explanation/index.md) | [Architecture](docs/explanation/architecture.md), [Provenance model](docs/explanation/provenance.md), [Decisions](docs/explanation/decisions/index.md), [Phase 0 study](docs/explanation/research/index.md), [Agent workflow](docs/explanation/agent-workflow.md) |
| [Tutorials](docs/tutorials/index.md) | [Tour: the commands in the order you use them](docs/tutorials/command-tour.md), [See where every value of a job comes from](docs/tutorials/first-provenance.md), [See which jobs a pipeline would have](docs/tutorials/first-simulation.md) |

## Contributing

The toolchain is pinned with mise, and one task runs the same gates as CI; commits are
[conventional](docs/reference/harness.md#commit-types) and CI checks them. Behaviour is
specified in `openspec/` before it is built, and work is tracked with beads. Start with
[Set up a development environment](docs/how-to/development.md).

## Licence

[Apache-2.0](LICENSE). The logic ported from GitLab's MIT-licensed code, and every other
derived part, is listed in [NOTICE](NOTICE).
GitLab is a trademark of GitLab Inc. This project is not affiliated with or endorsed by
GitLab Inc.
