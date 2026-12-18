---
title: Find where a value comes from
description: Use explain, trace and where-used to find which file, include and extends chain produced a value of the merged configuration, and what it overrode.
audience: users
---

# Find where a value comes from

Run these from the repository root, or pass `-C DIR`. The examples use the project of the
[first tutorial](../tutorials/first-provenance.md).

## One value: which file wrote it, and what did it override?

```console
$ gitlab-ci-tool explain build.image
```

Name the value with a dotted path (`build.image`, `build.script[1]`), GitLab's colon form
(`jobs:build:image`) or a JSON Pointer (`/build/image`). The output gives the position that
wrote the value (`written at`), what it replaced (`overrides`), the include chain of each
position (`include`) and the `extends` chain it travelled (`via`). For the reading of each
line, see [step 5 of the tutorial](../tutorials/first-provenance.md#5-explain-one-value).

If the path does not exist, the command exits 3 and names the nearest one:

```console
$ gitlab-ci-tool explain build.imag
gitlab-ci-tool: path "build.imag" does not exist; nearest existing path: build.image (has image, tags, script, extends)
```

The path is read in the *merged* configuration. A value set in a hidden job such as
`.base-template` is explained as `.base-template.image`.

## Every value of one job

```console
$ gitlab-ci-tool trace --job build
```

This prints each key of the job with the same detail as `explain`, grouped by how it arrived:
written in the job itself, or inherited through `extends`. Use it when the question is "why
does this job look like this?" rather than about one key.

## Where one line of a file ends up

```console
$ gitlab-ci-tool where-used templates/base.yml:3
```

Give a file of the configuration, or `file:line`. Each result is a value of the merged
configuration with a role:

- `origin`: the line wrote this value;
- `via`: the value reached its place through an operation recorded at that line (for
  example, an `extends`);
- `shadowed`: the line holds a value that lost to another.

Use it before editing a shared template, to see every job the line reaches. An unknown file
exits 3 and lists the files of the configuration.

## For a script or another tool

Add `--format json` to any of the three commands. The fields are in
[Output formats](../reference/output-formats.md#5-explain).
