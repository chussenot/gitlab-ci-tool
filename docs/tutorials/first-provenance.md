---
title: "Tutorial: see where every value of a job comes from"
description: A first run of gitlab-ci-tool on a three-file project, from the include graph to the derivation of one job, ending on what check says today and why.
audience: users
---

# Tutorial: see where every value of a job comes from

In this tutorial you build a small GitLab CI project of three files, ask
`gitlab-ci-tool` how its configuration is composed, and follow one value back to the line
that wrote it. It takes about ten minutes. Each step ends with what you should see.

You need a checkout of this repository with the toolchain installed
([Set up a development environment](../how-to/development.md)). Nothing else, and no network.

## 1. Create the project

From the root of your checkout, build the binary and put it on your path for this shell:

```console
$ mise run build
$ export PATH="$PWD/dist:$PATH"
```

Check that it runs:

```console
$ gitlab-ci-tool version
```

You should see two lines: the tool version, then `gitlab 19.7.0-ee` and a commit, the
GitLab release the tool reproduces.

Now make a project outside the checkout, with three files.

```console
$ mkdir -p /tmp/threefile/templates && cd /tmp/threefile
```

`.gitlab-ci.yml`, the entry file. It includes a template and overrides one of its values:

```yaml
include: templates/language.yml
build:
  extends: .go-template
  image: golang:1.25
```

`templates/language.yml`, which includes another file and defines `.go-template` on top of
`.base-template`:

```yaml
include: templates/base.yml
.go-template:
  extends: .base-template
```

`templates/base.yml`, which defines the values `build` inherits:

```yaml
.base-template:
  image: alpine
  tags: [docker]
  script: [make]
```

Create each file with exactly that content, in that place. These are the files of
`internal/cli/testdata/fixtures/threefile` in the repository, which the tool's own tests
use.

## 2. See the include graph

Run the command. You should see the three files, each indented under the file that includes it:

```console
$ gitlab-ci-tool includes
.gitlab-ci.yml
  → templates/language.yml (include[0], line 1)
    → templates/base.yml (include[0], line 1)
```

Each line names the include item (`include[0]`) and the line of the `include:` key. This is
the order GitLab processes the files in.

## 3. See the merged configuration

Run the command. You should see GitLab's `merged_yaml`: the configuration after includes, `extends` and
`!reference`, key order included.

```console
$ gitlab-ci-tool dump
---
".base-template":
  image: alpine
  tags:
  - docker
  script:
  - make
".go-template":
  image: alpine
  tags:
  - docker
  script:
  - make
  extends: ".base-template"
build:
  image: golang:1.25
  tags:
  - docker
  script:
  - make
  extends: ".go-template"
```

Look at `build`: it has the `tags` and `script` of the base, and its own `image`,
`golang:1.25`, not `alpine`. The `include:` keys are gone and the `extends:` keys remain,
as in GitLab.

## 4. Ask where each value was written

Run the command with `--provenance`. You should see the same configuration, with the position where each value was written
appended as a comment:

```console
$ gitlab-ci-tool dump --provenance
---
".base-template":
  image: alpine # templates/base.yml:2
  tags:
  - docker # templates/base.yml:3
  script:
  - make # templates/base.yml:4
".go-template":
  image: alpine # templates/base.yml:2
  tags:
  - docker # templates/base.yml:3
  script:
  - make # templates/base.yml:4
  extends: ".base-template" # templates/language.yml:3
build:
  image: golang:1.25 # .gitlab-ci.yml:4
  tags:
  - docker # templates/base.yml:3
  script:
  - make # templates/base.yml:4
  extends: ".go-template" # .gitlab-ci.yml:3
```

`build.tags` and `build.script` come from `templates/base.yml`, lines 3 and 4, although the
job never mentions them. `build.image` comes from `.gitlab-ci.yml`, line 4.

## 5. Explain one value

Run the command. You should see:

```console
$ gitlab-ci-tool explain build.image
build.image = "golang:1.25"
  written at  .gitlab-ci.yml:4:10
  overrides   "alpine" (by extends)
    written at  templates/base.yml:2:10
    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
    via         extends .go-template → .base-template (templates/language.yml:3:12)
derivation
  extended override .gitlab-ci.yml:4:10-4:21 {by extends, doc0 over [doc2]}
    loaded parse .gitlab-ci.yml:4:10-4:21 {lexeme "golang:1.25" style plain tag !!str}
    overrides:
      extended extends .gitlab-ci.yml:3:12-3:24 {build → .go-template → .base-template}
        extended extends templates/language.yml:3:12-3:26 {.go-template → .base-template}
          loaded parse templates/base.yml:2:10-2:16 {lexeme "alpine" style plain tag !!str}
```

Read it from the top. `build.image` is `golang:1.25`, written at line 4, column 10 of
`.gitlab-ci.yml`. It overrides `alpine`, which was written in `templates/base.yml` and
reached `build` through the `extends` chain `build` to `.go-template` to `.base-template`.
The `include` line gives the chain that brought `templates/base.yml` into the
configuration. Below `derivation`, the same story as a tree of operations, down to the
`parse` of each value.

## 6. Trace a whole job

Run the command. You should see every key of `build`, grouped by how it arrived: the keys the job wrote
itself, then the keys that came through its `extends` chain.

```console
$ gitlab-ci-tool trace --job build
job build at .gitlab-ci.yml:2:1
own file .gitlab-ci.yml
  image = {name: "golang:1.25"}
    written at  .gitlab-ci.yml:4:10
    via         normalize at .gitlab-ci.yml:4:10 {Entry::Image}
    overrides   "alpine" (by extends)
      written at  templates/base.yml:2:10
      include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
      via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
      via         extends .go-template → .base-template (templates/language.yml:3:12)
  extends = ".go-template"
    written at  .gitlab-ci.yml:3:12
    overrides   ".base-template" (by extends)
      written at  templates/language.yml:3:12
      include     templates/language.yml ← .gitlab-ci.yml (include[0])
      via         extends build → .go-template (.gitlab-ci.yml:3:12)
extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
  tags[0] = "docker"
    written at  templates/base.yml:3:10
    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
    via         extends .go-template → .base-template (templates/language.yml:3:12)
  script[0] = "make"
    written at  templates/base.yml:4:12
    include     templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])
    via         extends build → .go-template (.gitlab-ci.yml:3:12) → .base-template (templates/language.yml:3:12)
    via         extends .go-template → .base-template (templates/language.yml:3:12)
GitLab implicit defaults
  ignore = false
    inject    ignored? (lib/gitlab/ci/config/entry/job.rb:231-237)
  job_variables = {}
    inject    default variables {} (lib/gitlab/ci/config/entry/variables.rb:13-15)
    via         normalize {Entry::Variables}
  only = {refs: ["branches", "tags"]}
    inject    default only: of a job (lib/gitlab/ci/config/entry/policy.rb:14)
    via         normalize {Entry::ComplexPolicy}
  root_variables_inheritance = true
    inject    declared default true (lib/gitlab/ci/config/entry/inherit.rb:19-25)
  scheduling_type = :stage
    inject    scheduling_type (lib/gitlab/ci/config/entry/job.rb:210)
  stage = "test"
    inject    default stage (lib/gitlab/ci/config/entry/stage.rb:17-19)
```

`image` and `extends` are the job's own; `image` shows as GitLab's image entry reads it,
`{name: ...}`, through a `normalize` step. `tags` and `script` come from the base through
`extends build → .go-template → .base-template`. Every value written in a file carries a
file, a line and a column. The last group is what GitLab adds when it reads the job: no
file wrote `stage: test`, GitLab's implicit default did, and the trace names the rule.

## 7. Ask what `check` says

Run the command. You should see:

```console
$ gitlab-ci-tool check
GitLab view
-----------
  nothing reported

Extended view
-------------
  -: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given

The configuration is valid: every stage ran and nothing out of scope was met.
```

and the command exits with status 0 (`echo $?` prints `0`).

`check` reports what GitLab would report: the GitLab view holds GitLab's own messages, the
extended view the tool's, with a position for each. Neither holds an error; the one line of the extended view says that
server-side injections were not applied, which only a GitLab server knows. The tool says "valid"
only when it checked everything GitLab checks for this configuration; when it meets
something it does not check (a remote include that is not locked, an `include:rules`
clause it does not evaluate), it lists
it under "Not checked" and exits 2 instead.

## What you did

You composed a configuration from three files and followed a value back to the line that
wrote it, through an `extends` chain and two includes.

Next:

- [Find where a value comes from](../how-to/find-where-a-value-comes-from.md), for your own
  project.
- [See what a stage did](../how-to/see-what-a-stage-did.md).
- [Command line](../reference/cli.md) and [Output formats](../reference/output-formats.md).
- [Provenance model](../explanation/provenance.md), for why the tool records this.
