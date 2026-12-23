---
title: See what a stage did
description: Print the configuration after each processing stage with dump --stage, and compare two stages to see what includes, extends or references changed.
audience: users
---

# See what a stage did

GitLab builds the merged configuration in stages, and `dump --stage` prints the tree after
each of them. Comparing two neighbouring stages shows exactly what the second one did.

| `--stage` | The tree after |
|---|---|
| `loaded` | Parsing the entry file alone: includes still in place |
| `included` | Includes merged in, `include:` removed |
| `extended` | `extends` resolved: each job holds its bases' keys |
| `referenced` | `!reference` tags replaced by their targets |
| `merged` | `.pre` and `.post` added around `stages:`, then GitLab's in-place rewrites of `retry`, `allow_failure` and `artifacts:reports`: GitLab's `merged_yaml`, the default |
| `injected` | The content of `--injections FILE` merged in ([recorded injections](../reference/cli.md#recorded-injections)); without the file, the same tree as before |
| `composed` | The entry stage (stage 6): the typed configuration, with `default:` inherited and implicit defaults added |
| `normalized` | Normalisation (stage 7): `stages` and the jobs, each `parallel` job replaced by its generated jobs (`test 1/2`), `needs` and `dependencies` rewritten to name them |

## Compare two stages

```console
$ diff <(gitlab-ci-tool dump --stage included) <(gitlab-ci-tool dump --stage extended)
8a9,13
>   image: alpine
>   tags:
>   - docker
>   script:
>   - make
11d15
<   extends: ".go-template"
12a17,21
>   tags:
>   - docker
>   script:
>   - make
>   extends: ".go-template"
```

Here `extends` copied `image`, `tags` and `script` into `.go-template` and into `build`,
and `build` kept its own `image`. The `extends:` key is still there, now last: the bases'
keys come first, then the job's own, as in GitLab.

## Add the positions

`--provenance` appends the position where each value was written to every line:

```console
$ gitlab-ci-tool dump --stage extended --provenance
```

The tree before `merged` can hold what `merged_yaml` cannot show: a `!reference` tag, or a
string with `$[[ ]]` blocks. They are printed as written. To read a stage as JSON, add
`--format json`; the fields are in [Output formats](../reference/output-formats.md#2-dump).
