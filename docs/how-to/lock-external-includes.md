---
title: Lock external includes
description: Pin the remote, project and component includes of a configuration in a committed lockfile, check it in CI with no network, and update it.
audience: users
---

# Lock external includes

`check` and every other analysis command never use the network. A `remote`, `project` or
`component` include is read from `.gitlab-ci-tool.lock` and its store, which
`gitlab-ci-tool lock --allow-network` writes. Until it is locked, such an include is not
followed and `check` exits 2:

```console
$ gitlab-ci-tool check
GitLab view
-----------
  nothing reported

Extended view
-------------
  .gitlab-ci.yml:2:5: error SRC007: remote https://gitlab.com/gitlab-org/gitlab-foss/-/raw/master/lib/gitlab/ci/templates/Workflows/MergeRequest-Pipelines.gitlab-ci.yml: not in .gitlab-ci-tool.lock; run gitlab-ci-tool lock --allow-network (include chain: .gitlab-ci.yml → https://gitlab.com/gitlab-org/gitlab-foss/-/raw/master/lib/gitlab/ci/templates/Workflows/MergeRequest-Pipelines.gitlab-ci.yml)

Not checked (the result may differ from GitLab's, so this configuration is not reported as valid):
  - remote https://gitlab.com/gitlab-org/gitlab-foss/-/raw/master/lib/gitlab/ci/templates/Workflows/MergeRequest-Pipelines.gitlab-ci.yml: not in .gitlab-ci-tool.lock; run gitlab-ci-tool lock --allow-network (include chain: .gitlab-ci.yml → https://gitlab.com/gitlab-org/gitlab-foss/-/raw/master/lib/gitlab/ci/templates/Workflows/MergeRequest-Pipelines.gitlab-ci.yml)
```

[`examples/03-external-includes`](../../examples/03-external-includes/README.md) has such a configuration, with
its lockfile.

`template:` includes need no lockfile: they come from the GitLab templates bundled with the
tool. `artifact:` includes are not locked; GitLab rejects them outside a child pipeline.

## Lock for the first time

1. On a machine that can reach the GitLab instance, from the repository root:

   ```console
   $ gitlab-ci-tool lock --allow-network
   .gitlab-ci-tool.lock: 1 entries, written
   ```

   It follows every include, nested ones and `spec:include` files included, and locks each
   external request. If the configuration reads CI variables in include locations or
   `include:rules`, pass the same `--context FILE` you will give `check`
   ([context file](../reference/cli.md#context-file)): the lockfile records which context it
   was resolved for. An external include whose location uses a variable the context marks
   `masked`, or that holds a masked value literally, is never locked, so it is never
   checked: keep secrets out of include locations,
   or accept an incomplete result (exit 2) for those includes.

2. Check that the analysis is now complete:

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

   A request GitLab would fail on, such as a missing project file or an HTTP 404, is locked
   as that failure: `check` then reports GitLab's error and exits 1.

3. Commit `.gitlab-ci-tool.lock` and the `.gitlab-ci-tool/store/` directory. The store holds
   the locked content; without it every entry is a `SRC008` error.

## Read private projects and components

`lock` reads projects and components through the API of `https://<server_fqdn>`:
`gitlab.com`, or the `server_fqdn` of the context file. Without a token the requests are
anonymous. Put a token in an environment variable and name it:

```console
$ GITLAB_TOKEN=… gitlab-ci-tool lock --allow-network
$ gitlab-ci-tool lock --allow-network --token-env CI_LOCK_TOKEN
```

`GITLAB_TOKEN` is the default. The token is sent only to `server_fqdn`, in the
`PRIVATE-TOKEN` header, and is written to no file, diagnostic or output. Access is that of
the token's user. Without a token, a project the anonymous request cannot see is left
unresolved (`SRC013`) rather than locked as not found, since the pipeline's user may see it.
`lock` uses no proxy.

For an instance on a private or loopback address, add `--allow-private-network`. If that
instance has no TLS, add `--insecure-http` too, with its host and port as the `server_fqdn`
of the context file:

```console
$ gitlab-ci-tool lock --context ci-context.json --allow-network --allow-private-network --insecure-http
```

The token then crosses the network unencrypted, so `lock` refuses to call a server whose
address is not loopback, private or link-local (`SRC013`).

### Example: a self-hosted instance

A configuration includes files of a private project of `gitlab.example.com`, an instance on
a private address:

```yaml
include:
  - project: 'platform/building-blocks'
    ref: 'v1.4.0'
    file: 'blocks/lint/block.yml'
```

Run without a context file, `lock` asks `gitlab.com`, which does not know the project. The
message does not name the server it asked, so it reads as a missing token alone:

```console
$ gitlab-ci-tool lock --allow-network
.gitlab-ci.yml:2:5: error SRC013: project-file platform/building-blocks@v1.4.0:blocks/lint/block.yml: could not be resolved, nothing was locked: project platform/building-blocks is not visible, or its repository not readable, without a token; the pipeline's user may see it, so nothing is recorded (set the token with --token-env) (include chain: .gitlab-ci.yml → blocks/lint/block.yml)
.gitlab-ci-tool.lock: 0 entries, written
```

1. Name the instance in a context file, `ci-context.json`:

   ```json
   {"schema": "gitlab-ci-tool/context/v1", "server_fqdn": "gitlab.example.com"}
   ```

2. Lock with that context, a token of a user who can read the project, and, since the
   address is private, `--allow-private-network`:

   ```console
   $ GITLAB_TOKEN=… gitlab-ci-tool lock --context ci-context.json --allow-network --allow-private-network
   .gitlab-ci-tool.lock: 1 entries, written
   ```

3. Give `check` the same context: the lockfile records the context it was resolved for, and
   is stale for any other.

   ```console
   $ gitlab-ci-tool check --context ci-context.json
   ```

Commit `ci-context.json` with the lockfile and the store, so that the job that
[checks in CI](#check-in-ci) passes it too.

GitLab may read a GitLab-maintained component (`gitlab.com/components/…`) from a bundle its
instance holds, not from the project. `lock` finds `~latest` and partial versions of such a
component in the instance's public bundle list. When the list does not settle which version
GitLab reads, `lock` leaves the component unresolved (`SRC013`): write an exact version
(`@1.2.3`), which it can look up. The cases are in [Command line](../reference/cli.md#lock).

## Check in CI

Run `check` with `--locked` in the pipeline, with the `--context` given to `lock`, if any:

```console
$ gitlab-ci-tool check --locked
```

The job needs no token and no network. `--locked` turns a stale lockfile (resolved for
another GitLab version or another context) from a warning into an error, and exits 2. A new
include that nobody locked exits 2 with `SRC007`. Read the exit codes as in
[Validate a configuration in CI](validate-in-ci.md).

## Update the lockfile

After adding or removing an include, run `lock --allow-network` again. It keeps every
entry whose stored content still verifies, resolves only the new requests, and removes the
entries and store objects no include uses:

```console
$ gitlab-ci-tool lock --allow-network
.gitlab-ci-tool.lock: 0 entries, written
```

Without `--allow-network`, `lock` only prunes and re-locks templates; a request that needs
the network is a `SRC012` error and `lock` exits 2. A run that leaves any request
unresolved (no network, a timeout, an HTTP 429 or 5xx), or that a configuration error stops, keeps the lockfile and the store as they
were, but for the entries that hold a value the context now marks `masked`: `lock` drops those
and names them. With `--locked` and a stale lockfile it writes nothing, and names them in an
error instead.

An entry of a remote file that is not all ASCII and has no `charset`, which an earlier version of
the tool wrote, is resolved again too. Until then `check` reports the include as not checked:
GitLab reads the file by the charset its server names, which `lock` now records
([charset of a remote file](../reference/lockfile.md#charset-of-a-remote-file)).

A lock entry pins what a branch, `~latest` or partial version pointed to when it was
resolved; GitLab resolves it again on every pipeline. To follow it, resolve every request
again:

```console
$ gitlab-ci-tool lock --allow-network --update
.gitlab-ci-tool.lock: 1 entries, unchanged
```

`lock` rewrites the file only when an entry changed, so an unchanged lockfile leaves no diff
to commit.

The fields of the lockfile are in [Lockfile format](../reference/lockfile.md); the flags of
`lock` in [Command line](../reference/cli.md#lock).
