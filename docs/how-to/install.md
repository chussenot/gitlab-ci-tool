---
title: Install gitlab-ci-tool
description: Get the gitlab-ci-tool binary from a release archive, with go install or from a checkout, and check the download.
audience: users
---

# Install gitlab-ci-tool

`gitlab-ci-tool` is one static binary. Take it from a release archive, or build it with Go. The
commands below install `v1.0.0`; the [releases page](https://github.com/chussenot/gitlab-ci-tool/releases)
lists the versions.

## From a release archive

There is an archive for Linux, macOS (`darwin`) and Windows, each for `amd64` and `arm64`:
`gitlab-ci-tool_<version>_<os>_<arch>.tar.gz`, or `.zip` for Windows.

1. Download the archive and the checksums. Set `target` to your system:

   ```bash
   target=linux_amd64
   base=https://github.com/chussenot/gitlab-ci-tool/releases/download/v1.0.0
   curl -fLO "$base/gitlab-ci-tool_1.0.0_$target.tar.gz"
   curl -fLO "$base/SHA256SUMS"
   ```

2. Check the archive. On macOS, use `shasum -a 256` in place of `sha256sum`:

   ```bash
   grep "_$target\." SHA256SUMS | sha256sum -c -
   ```

   You should see the name of the archive, then `OK`. To check also that the release workflow of the
   repository built it, with the [GitHub CLI](https://cli.github.com/):

   ```bash
   gh attestation verify "gitlab-ci-tool_1.0.0_$target.tar.gz" --repo chussenot/gitlab-ci-tool
   ```

3. Unpack it and put the binary in a directory of your `PATH`:

   ```bash
   tar -xzf "gitlab-ci-tool_1.0.0_$target.tar.gz"
   sudo install -m 0755 "gitlab-ci-tool_1.0.0_$target/gitlab-ci-tool" /usr/local/bin/gitlab-ci-tool
   ```

On Windows, unpack the `.zip` and put `gitlab-ci-tool.exe` in a directory of your `PATH`.

## With Go

With the Go version of [`go.mod`](../../go.mod) or newer:

```bash
go install github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@v1.0.0
```

The binary goes to `$(go env GOPATH)/bin`, or to `GOBIN` when it is set. That directory must be on your
`PATH`.

## From a checkout

For a version that is not released. You need [mise](https://mise.jdx.dev/getting-started.html), which
installs the pinned Go ([Set up a development environment](development.md)). From the root of the
checkout:

```bash
mise trust
mise install go
mise run build     # writes dist/gitlab-ci-tool
mise run install   # builds, then copies it to /usr/bin with sudo
```

## Check the installation

```bash
gitlab-ci-tool version
```

You should see `gitlab-ci-tool` and the version you installed, then the GitLab release the tool
reproduces. [Command line](../reference/cli.md#version) says how a build gets its version.

Then follow the [tour of the commands](../tutorials/command-tour.md).

## Shell completion

`completion` prints the completion script of your shell. For the current session:

```bash
source <(gitlab-ci-tool completion bash)   # zsh: completion zsh, after compinit
gitlab-ci-tool completion fish | source    # fish
```

To keep it, and for where each shell reads the script from, see
[`completion`](../reference/cli.md#completion).
