---
title: Cut a release
description: Check that main is releasable, bump the version and write the changelog with Cocogitto, push the tag, verify what the release workflow published, and withdraw a bad release.
audience: maintainers
---

# Cut a release

Versions follow [Semantic Versioning](https://semver.org/) and are derived from the
[conventional commits](../reference/harness.md#commit-types) since the last tag.
Tags are `vX.Y.Z`. The commands below release `v1.0.0`; replace the version for a
later release. You need [mise](development.md), and `gh` signed in to GitHub.

## 1. Check you are ready

```bash
git switch main
git pull --ff-only
git status                                   # clean, untracked files included
mise install
gh run list --branch main --commit "$(git rev-parse HEAD)"   # ci and docs: success
for w in bench corpus difffuzz oracle-recheck oracle-tier2 oracle-drift; do
  gh run list --workflow "$w.yml" --limit 1
done
grep -E '^(version|tag):' gitlab-pin.yaml
```

Do not release unless:

- `ci` and `docs` succeeded on the commit you are releasing;
- the last run of each scheduled workflow succeeded (`bench`, `corpus` and
  `difffuzz` run nightly; `oracle-recheck`, `oracle-tier2` and `oracle-drift` on
  Mondays). Read a failure before deciding that it does not concern the release;
- the pin is the GitLab version the release is meant for, and the
  [compatibility page](../reference/gitlab-compatibility.md) names it. `v1.0.0`
  targets GitLab `19.7.0-ee`. To change the pin, first follow
  [Move the GitLab pin](move-the-gitlab-pin.md).

## 2. Bump

The first release must name its version. With no earlier tag,
`cog bump --auto` computes `v0.1.0`.

```bash
cog bump --version 1.0.0 --dry-run   # prints v1.0.0, changes nothing
cog bump --version 1.0.0
```

For a later release, use `cog bump --auto` (it finds nothing to bump when no commit
since the last tag is a `feat`, a `fix` or a breaking change). To choose the bump
yourself: `cog bump --minor` or `cog bump --patch`; add `--pre rc.1` for a
pre-release.

Cocogitto refuses any branch but `main`, runs the gates of
[`cog.toml`](../../cog.toml) (`fmt-check`, `lint`, `test`, `build`), writes the new
section of `CHANGELOG.md`, commits it as `chore(version): vX.Y.Z` and creates the tag
`vX.Y.Z`. It pushes nothing. For `v1.0.0` it also prints four `Errored commit`
messages, for commits older than the commit convention; they are left out of the
changelog.

Read the new `CHANGELOG.md` section: it becomes the release notes. GitHub limits
their length, so the workflow cuts a section over 120 000 bytes and says so;
the section of `v1.0.0`, which covers the whole history, is cut.

## 3. Push

```bash
git push origin main
gh run watch "$(gh run list --workflow ci.yml --commit "$(git rev-parse HEAD)" --limit 1 --json databaseId --jq '.[0].databaseId')" --exit-status
git push origin v1.0.0
```

Pushing the tag publishes. Push it on its own: GitHub starts no workflow for a push
that creates more than three tags at once. Until the tag is pushed, you can start
over with `git tag -d v1.0.0` and `git reset --hard origin/main~1` (only if the bump
commit is the last one on `origin/main` and nobody has pulled it), or keep the
commit and tag again.

## 4. Watch the release workflow

[`.github/workflows/release.yml`](../../.github/workflows/release.yml) then:

1. checks that the tagged commit is on `main`, and that `CHANGELOG.md` has a section
   for the tag;
2. cross-compiles for Linux, macOS and Windows on amd64 and arm64, with the tag as
   the version, and packages each binary with `README.md`, `CHANGELOG.md`,
   `LICENSE` and `NOTICE`;
3. checks that the Linux amd64 binary reports the tag;
4. attests build provenance (public repositories only);
5. creates the GitHub release with the six archives, `SHA256SUMS` and the changelog
   section as notes. A tag with a `-` (`v1.2.0-rc.1`) is marked as a pre-release.

## 5. Verify what was published

```bash
dir="$(mktemp -d)" && cd "$dir"
gh release download v1.0.0 --repo chussenot/gitlab-ci-tool
sha256sum -c SHA256SUMS                      # six lines, each OK
for f in gitlab-ci-tool_*; do
  gh attestation verify "$f" --repo chussenot/gitlab-ci-tool \
    --signer-workflow chussenot/gitlab-ci-tool/.github/workflows/release.yml \
    --source-ref refs/tags/v1.0.0 || echo "FAILED: $f"
done
for f in *.tar.gz; do tar -tzf "$f"; done    # binary, README, CHANGELOG, LICENSE, NOTICE
for f in *.zip; do unzip -l "$f"; done
tar -xzf gitlab-ci-tool_1.0.0_linux_amd64.tar.gz
./gitlab-ci-tool_1.0.0_linux_amd64/gitlab-ci-tool version    # gitlab-ci-tool v1.0.0, then the GitLab version
```

## If the workflow fails

Nothing is published until the last step. If the failure was transient, re-run the
workflow from the Actions tab. If it needs a change, fix it on `main` and cut the
next patch version; the tag that failed simply has no release.

## Withdraw a bad release

Never move or delete a tag that has a GitHub release: someone may have downloaded
it, and `go install ...@vX.Y.Z` caches it in the Go module proxy for good. Publish a
fix instead.

1. Take the bad release out of "latest", and say why in its notes:

   ```bash
   gh release edit v1.0.0 --prerelease --notes "Do not use: <reason>. Use v1.0.1."
   ```

   If the archives themselves are harmful, remove the release and keep its tag:
   `gh release delete v1.0.0` (without `--cleanup-tag`).

2. Retract the version for `go install`, together with the fix:

   ```bash
   go mod edit -retract=v1.0.0   # then add the reason as a comment above it in go.mod
   ```

3. Commit both as `fix:` and release `v1.0.1` as above. The retraction takes effect
   once `v1.0.1` is published.
