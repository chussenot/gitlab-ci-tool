---
title: Command line
description: The commands gitlab-ci-tool accepts today, its exit codes, and how the binary reports its version.
audience: users
---

# Command line

The binary has no configuration-processing command yet. The planned commands
(`check`, `explain`, `trace`, `includes`, `dump`, `diff`) are described in
[Architecture §7](../explanation/architecture.md#7-command-line) and will be
specified in `openspec/specs/` before they are built.

## Commands

| Command | Effect |
|---|---|
| `gitlab-ci-tool version` | Print `gitlab-ci-tool <version>` and exit 0 |
| `gitlab-ci-tool --version`, `-v` | Same as `version` |
| `gitlab-ci-tool --help`, `-h`, `help` | Print the usage to standard output and exit 0 |

```console
$ gitlab-ci-tool --help
gitlab-ci-tool: parse, validate and explain GitLab CI configuration offline.

Usage:
  gitlab-ci-tool version    Print the version and exit
  gitlab-ci-tool --version  Same as version
  gitlab-ci-tool --help     Print this help
```

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 2 | Usage error: no command, an unknown command, or extra arguments. The usage is printed to standard error |

## Version

The version printed is, in order of preference:

1. the version set at link time: the release tag for a release binary, the output of
   `git describe --tags --always --dirty` for `mise run build`;
2. the module version recorded by
   `go install github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@vX.Y.Z`;
3. `dev`, for a plain `go build` or `go run`.
