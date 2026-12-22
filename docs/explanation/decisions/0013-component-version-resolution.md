---
title: "ADR-0013: Resolve component versions as GitLab's code does at the pin, and lock the result"
description: "How the VERSION after @ in a component include is resolved: the order GitLab v19.7.0 actually applies, where the published documentation says otherwise, and what the lockfile pins so check stays deterministic."
audience: contributors
---

# ADR-0013: Resolve component versions as GitLab's code does at the pin, and lock the result

- Status: accepted (2026-12-18, owner: option A; amended 2026-12-22)
- Date: 2026-12-18
- Bead: gct-3i4 (slice 4). The owner decides; this record carries the evidence and a
  recommendation.

## Context

`include: - component: <fqdn>/<project path>/<name>@<VERSION>` names a version that GitLab
turns into a commit SHA against live server state: the CI/CD Catalog tables, the project's
releases, and the repository's refs ([research/includes.md §6](../research/includes.md)).
The tool is offline: `lock` resolves once and pins the result, `check` never fetches
([ADR-0005](0005-explicit-external-resolution.md)). So the question is which resolution
`lock` reproduces, and what `check` says when the pinned answer could have moved.

GitLab's published documentation and its code at the pin ([ADR-0007](0007-pin-upstream-gitlab-version.md),
v19.7.0-ee, `e550935b`) describe different orders.

### What the code does (read at v19.7.0-ee)

All references below are in the GitLab checkout at the pin, outside `ee/` and `doc/`.
`ee/lib/ee/gitlab/ci/components/instance_path.rb` overrides only the access check (pipeline
execution policies); it does not touch resolution.

1. **Address split.** `Ci::Components::FetchService` accepts the address only if it contains
   `@` and starts with `"#{server_fqdn}/"` (`lib/gitlab/ci/components/instance_path.rb:16-22`);
   otherwise `Component '<address>' - the component path is not supported`
   (`app/services/ci/components/fetch_service.rb:20-24`). The address is split on the first
   `@` (`instance_path.rb:25`); the project path is everything before the last `/`, the
   component name what follows (`:73-81`, `:323-330`).
2. **Project.** `Project.find_by_full_path(path, follow_redirects: true)` (`:44-53`): a renamed
   project still resolves through its redirect.
3. **Bundle first.** Before any project lookup, `fetch_content!` tries a bundled component
   (`:30-32`, `:101-116`, `:149-200`): for `~latest` or a partial version the bundle's
   `versions.latest(major, minor)`, for anything else a bundled version whose parsed semver
   equals VERSION (`app/models/ci/catalog/bundled_resource.rb:44-54`). A hit wins over the
   repository and skips the `download_code` check (`:37`).
4. **SHA.** `find_catalog_version&.sha || sha_by_released_tag || sha_by_ref`
   (`instance_path.rb:55-64`), memoised per request by `(project id, VERSION)`:
   1. *Catalog version*, only if the project is a catalog resource (`:286-305`). `version_match`
      (`:192-200`) classifies VERSION: `~latest` (`LATEST`, `:14`) → `versions.latest`;
      `/^\d+(\.\d+)?$/` (`SHORTHAND_SEMVER_PATTERN`, `:12`) → `versions.latest(major[, minor])`;
      anything else → `versions.by_name(VERSION).first`, a published version whose release
      **tag equals VERSION byte for byte** (`app/models/ci/catalog/resources/version.rb:28`).
      `latest` keeps rows with a semver, drops prereleases, filters major/minor and orders by
      major, minor, patch descending (`version.rb:52-62`,
      `app/models/concerns/semantic_versionable.rb:10-15`). That order has no tie-break, so
      tags `v1.2.0` and `1.2.0` both published make the winner database-dependent (`version.rb:31`
      adds an id tie-break to a different scope, not this one).
   2. *Release tag*: `project.releases.find_by_tag(VERSION)&.sha` (`instance_path.rb:307-309`),
      for any project, catalog or not. The SHA is the one stored on the release row, which
      cannot change after creation (`app/models/release.rb:43`, `:114-116`), not the tag's
      current target.
   3. *Git ref*: `project.commit(VERSION)&.id` (`instance_path.rb:311-313`) →
      `Repository#commit` → `Gitlab::Git::Commit.find` → Gitaly `FindCommit` with VERSION as a
      revision (`app/models/repository.rb:126-131`, `:1683-1691`;
      `lib/gitlab/git/commit.rb:69-81`; `lib/gitlab/gitaly_client/commit_service.rb:482-507`,
      `:721-730`). VERSION is refused locally if it starts with `-` or contains `:`, NUL or
      whitespace (`commit.rb:492-499`). How a name that is both a tag and a branch, or a short
      hex string, is resolved is decided by Gitaly/git, not by GitLab's Ruby.
5. **Version reported.** `matched_version` is the catalog version's semver string, with the
   `v` kept when the tag had one (`instance_path.rb:66-71`,
   `semantic_versionable.rb:24-30`); it is nil when step 4.1 did not match, so a release-tag
   or git-ref hit has an empty `$[[ component.version ]]`.
6. **File.** `templates/<name>.yml`, then `templates/<name>/template.yml`, at the SHA
   (`instance_path.rb:202-212`, `:258-264`).
7. **Payload.** On success the include records `{project, sha, name, version, reference}`,
   `reference` being VERSION as written (`fetch_service.rb:39-48`;
   `lib/gitlab/ci/config/external/file/component.rb:146-173`), and the nested context reads the
   component project at that SHA (`component.rb:106-116`).

Errors, all prefixed `Component '<address>' -` with the address unmasked
(`fetch_service.rb:49-76`), checked in this order once nothing was fetched:

| Condition | Message suffix | Line |
|---|---|---|
| VERSION is `~latest`, project exists, not a catalog resource | `The ~latest version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead.` | `fetch_service.rb:49-53`, `instance_path.rb:83-85` |
| VERSION matches `^\d+(\.\d+)?$`, project exists, not a catalog resource | `The partial semantic version reference is not supported for non-catalog resources. Use a tag, branch, or commit SHA instead.` | `fetch_service.rb:54-58`, `instance_path.rb:87-89` |
| No project, VERSION is a full SHA or not semver-like, a bundle row exists for the path | ``Only released versions of GitLab-maintained components can be used on this instance. Use a version such as `1.2.3`, `1.2`, or `~latest` instead.`` | `fetch_service.rb:59-63`, `instance_path.rb:91-93`, `:123-130` |
| Anything else unresolved (no project, no SHA, no file) | `content not found` | `fetch_service.rb:64-65` |
| `download_code` denied | ``project is `Internal`, it cannot be accessed by an External User`` or `project does not exist or you don't have sufficient permissions` | `fetch_service.rb:67-76` |

The two non-catalog messages fire only when **nothing resolved**: a release or ref literally
named `1.2` on a non-catalog project is used without complaint.

### What the documentation says

The published [CI/CD components page](https://docs.gitlab.com/ci/components/#component-versions)
(fetched 2026-12-18; it carries 19.7 history notes) lists, highest priority first: a commit
SHA, which it says wins over a tag of the same name; a tag, which wins over a branch of the
same name; a branch; then `~latest` or a partial version, which select the latest published
catalog version matching the pattern, never a prerelease, and which it says work only for
published catalog components. It says `component.version` is set only for a released catalog
version. Its [troubleshooting section](https://docs.gitlab.com/ci/components/#content-not-found-message)
attributes `content not found` with `~latest` to a catalog project with no release. It does
not mention bundled components, project redirects, `v`-prefixed tags, abbreviated SHAs,
releases on non-catalog projects, or what a partial version does when no published version
matches. (Described, not quoted: the page is CC BY-SA and excluded from this repository.)

### Where they differ

| VERSION form | Code at v19.7.0 | Documentation | Verdict |
|---|---|---|---|
| Full semver `1.2.3`, published catalog release tagged `1.2.3` | Catalog version → release SHA; `version` = `1.2.3` | Tag; `version` set | Agree |
| `1.2.3` when the tag is `v1.2.3` | Exact tag match fails at 4.1 and 4.2; git ref `1.2.3` does not exist → `content not found` | Silent | Gap |
| Partial `1` / `1.2`, catalog, a match exists | Highest non-prerelease published version of that major[.minor], `v`-prefixed tags included; tie `v1.2.0`/`1.2.0` unordered, for `~latest` too | Latest matching published version, no prereleases | Agree, except the unordered tie, which `lock` refuses |
| Partial, catalog, **no** published match | Falls through to a release tagged `1`, then a git ref `1` (a branch named `1` is used silently); else `content not found` | Selects published versions only | **Differ** |
| Partial, non-catalog | Release or ref literally named `1`/`1.2` if one exists; else the partial-version error | Only works for catalog components | **Differ** |
| `~latest`, catalog | Highest non-prerelease published version; none → `content not found` | Same, and the troubleshooting note | Agree |
| `~latest`, non-catalog | The `~latest` error | Only for catalog components | Agree (message not documented) |
| Full 40-hex SHA | Catalog/release tag named with that string first, then the commit; `version` empty | SHA wins over a same-named tag | **Differ** (edge: release-tag shadowing) |
| Abbreviated SHA | Passed to Gitaly as a revision; resolved by git's rules: a ref of that name wins, else the commit (observed live) | Only full SHAs shown | Gap |
| Tag with a release, non-catalog | The release row's stored SHA, even if the tag was later moved | "A tag" | **Differ** when a tag moved |
| Tag without a release | Gitaly ref resolution; tag over branch (observed live) | Tag over branch | Agree |
| Branch | Gitaly ref resolution; `version` empty | Lowest-priority named ref | Agree; result moves |
| Bundled component (semver, partial, `~latest`) | Bundle wins over the repository; no access check; SHA/branch refused with the "Only released versions" error when no project exists | Not documented | Gap |
| Renamed project | Redirect followed | Not documented | Gap |

The documented precedence SHA > tag > branch describes git's ref lookup in step 4.3; the code
puts two database lookups in front of it, so any release whose tag equals VERSION wins first.

### What was observed

When this record was first written nothing was live (the tier-2 container was not
listening), and everything above was read from code. The probes below were then run on
2026-12-18 (bead gct-f1m.5) against the tier-2 instance, GitLab 19.7.0-ee, revision
`e550935b139`, a fresh omnibus container whose server FQDN is `localhost`. Each answer is
`POST /api/v4/projects/:id/ci/lint` on a project of that instance, the component template
echoing `$[[ component.sha ]]`, `version` and `reference` into job variables.

| Probe | GitLab's answer | Code reading |
|---|---|---|
| Non-catalog, tags `1.0.0`, `v1.1.0`, `v1.2.3`; `@1`, `@1.0` | The partial-version error, wording as in the table above | Confirmed |
| Same; `@~latest` | The `~latest` error, wording as above | Confirmed |
| Same; `@1.0.0`, `@v1.1.0` | The tag's commit; `version` empty | Confirmed (step `ref`) |
| Same; `@1.1.0` and `@1.2.3` when only `v1.1.0`, `v1.2.3` exist | `content not found` | Confirmed: no `v` is added |
| Non-catalog, branch named `1`; `@1` | The branch's commit, no error | Confirmed: the partial error fires only when nothing resolved |
| Tag `dup` and branch `dup` on different commits; `@dup` | The tag's commit | Gitaly: tag over branch |
| Tag named like the 7-character prefix of another commit; `@<prefix>` | The tagged commit | Gitaly: a ref of that name wins over an abbreviated SHA |
| Abbreviated SHA with no ref of that name | The full commit | Gitaly resolves it |
| Full 40-hex SHA | That commit; `version` empty | Confirmed |
| Release on tag `r`, tag then force-pushed to another commit; `@r` | The release's original commit | Confirmed: the release row's SHA wins. Deleting the tag through the API deletes the release too, so moving it needs a push |
| Catalog resource, releases `1.0.0`, `1.1.0`, `2.0.0-rc.1`, `v1.2.0`; `@1` | `v1.2.0`'s commit, `version` `v1.2.0` | Confirmed: the `v` is kept |
| Same; `@~latest` | `v1.2.0`, the prerelease skipped | Confirmed |
| Same; `@1.0` | `1.0.0` | Confirmed |
| Same; `@2` (only `2.0.0-rc.1`) | `content not found` | Confirmed: the fall-through finds no release or ref `2` |
| Same; `@3` with a branch `3` | The branch's commit, `version` empty | Confirmed: partial fall-through to a branch |
| Same; `@1.2.0` (the tag is `v1.2.0`) | `content not found` | Confirmed: `by_name` is the exact tag |
| Same; `@2.0.0-rc.1` | Its commit, `version` `2.0.0-rc.1` | Confirmed: an exact prerelease is usable |
| Project renamed; component by the old path | Resolved, the blob URL naming the new path | Confirmed: redirect followed |
| Project renamed; `include: project` by the old path | ``Project `<old path>` not found or access denied!…`` | Confirmed: no redirect for project includes |
| `$CI_SERVER_FQDN/…` | Expanded to `localhost` and resolved | Confirmed |
| Another host | `the component path is not supported` | Confirmed |
| A project that does not exist, any VERSION | `content not found` | Confirmed |
| A user who cannot see a private project; a VERSION that resolves | `project does not exist or you don't have sufficient permissions` | Confirmed |
| Same user; a VERSION that resolves to nothing | `content not found` | Not in the table above: the SHA is looked up before the permission check, so the answer leaks whether the reference exists |
| Same user; `@~latest` on that non-catalog project | The `~latest` error | Not in the table above: the project is found without a permission check |
| A guest of a private project (it sees the project, not the code) | As for a user who cannot see it | Confirmed |
| Bundled components on a fresh instance | None: `catalog_bundled_resources` is empty, the `ci_catalog_bundled_components` and `…_sync` flags are off by default, and the `ciCatalogBundledResource` GraphQL field answers null while the first is off | Step 3 never fires on a default instance |

What `lock` reads through the API, recorded from the same instance:

- `GET /projects/:path` of a renamed project answers 301 to `/api/v4/projects/<id>` on the
  same host; a project the token's user cannot see answers 404, the same as a missing one.
  A guest of a private project gets the project (200) and 403 on every repository read
  (commits, releases, files, tree).
- `GET /projects/:id/repository/commits/:ref` resolves as the component path does (tag
  over branch, ref over abbreviated SHA, abbreviated SHA); an unknown ref answers 404
  `Commit Not Found`.
- `GET /projects/:id/releases/:tag` answers `commit.id` = the release's stored SHA, not the
  tag's current target.
- `GET /projects/:id/repository/tree` pages with `X-Next-Page` and `Link`; a page past the
  end answers `[]`.
- GraphQL accepts `PRIVATE-TOKEN`. `ciCatalogResource(fullPath:)` of a project that is not a
  catalog resource answers `data.ciCatalogResource: null` with an error on that field (the
  first `lock` treated that error as a failure, so every non-catalog component was
  unresolved). `versions(name:)` filters by exact tag; `name` is the tag with its `v`,
  `semver` carries only `major`, `minor`, `patch`, and the default order is not semver.

Where the API cannot stand in for GitLab's reads, `lock` records nothing and reports the
request as not resolved (exit 2): a component whose project the token's user cannot see,
or whose repository it cannot read (the API cannot tell a missing project from an
invisible one, and GitLab's answer then depends on whether the reference exists), and a
component whose bundle it cannot see (next paragraph). With an administrator's token the first case
would be decidable, but admin mode can hide projects from such a token too, so `lock` does
not rely on it. `lock` resolves as the token's user, not as the pipeline's: a token that
sees more than the pipeline user records a component GitLab would refuse.

*Added 2026-12-22 (gct-f1m.4), read from code, not observed:* `lock` reads step 3 through
`ciCatalogBundledResource` (the versions) and `GET /ci/catalog/bundled_components/component`
(the bundle), and records a hit with step `bundle`. A null `ciCatalogBundledResource` is not
proof of a miss: the field answers null while `ci_catalog_bundled_components` is off, but
`InstancePath` does not read that flag, and publishing a version of a GitLab-maintained
resource stores its bundle whatever the flag
(`app/services/ci/catalog/resources/versions/create_service.rb`). So for a resource whose
`verificationLevel` is `GITLAB_MAINTAINED`, unless the flag is known to be on, only an exact
version the API serves is a hit, and anything else that could name a bundled version is not
resolved. Other resources are never bundled, so a default self-managed instance is
unaffected. *Corrected the same day (gct-84x):* a resource that was GitLab-maintained keeps
its bundles, see [below](#bundle-and-catalog-on-the-publishing-instance-2026-12-22-gct-84x).

The probes are kept offline as recorded-shape tests of the `gitlab` source
(`internal/source/online/online_test.go`) and the `lock-component-*` goldens of
`internal/cli`. The compatibility fixture format cannot hold them: its `external.yaml`
models projects with one ref table and no catalog, releases, redirects or permissions.

The probes as first planned:

| Probe (throwaway project with `templates/x.yml` whose `spec:component: [sha, version, reference]` echoes into a job's variables, read from `POST /projects/:id/ci/lint` merged YAML) | Confirms |
|---|---|
| Non-catalog; tags `1.0.0`, `v1.1.0`; `@1`, `@1.0`, `@~latest` | Both non-catalog errors and their wording |
| Non-catalog; a branch named `1`; `@1` | Partial version silently resolved as a ref |
| Tag `dup` and branch `dup` on different commits; `@dup` | Tag over branch in Gitaly |
| A tag named like another commit's 7-char prefix; `@<prefix>` | Ref over abbreviated SHA |
| A release on tag `r`, then the tag deleted and recreated elsewhere; `@r` | Release row SHA wins |
| Catalog project; publish `1.0.0`, `1.1.0`, `2.0.0-rc.1`, `v1.2.0`; `@1`, `@~latest`, `@3` with a branch `3` | Partial/latest selection, prerelease exclusion, `v` handling, fall-through |
| Rename the project; old path | Redirect followed |

### Bundle and catalog on the publishing instance (2026-12-22, gct-84x)

*Experiment; `lock` is unchanged. The owner decided on it on 2026-12-22: see the [amendment](#amendment-2026-12-22-floating-versions-from-the-bundle-list-and-one-accepted-limit-accepted-owner).*

Question: on the instance that publishes a GitLab-maintained resource, can `lock` resolve
`~latest` and partial versions through the catalog when `ci_catalog_bundled_components` is
off? **No, not through the catalog alone**: the two tables select different versions in the
states below, and GitLab uses the bundle.

Method: the tier-2 instance (19.7.0-ee, `e550935b139`, server FQDN `localhost`). Each
resource had a twin with the same releases, never GitLab-maintained, which shows the
catalog's answer. `verification_level` was set on the catalog resource from the Rails
runner; releases were published, deleted and republished through the API. Answers are
`POST /projects/:id/ci/lint`; the template names its own version, echoes `component.sha`,
`version` and `reference`, and has an `include: local`. The flags were off unless stated.

| State of the GitLab-maintained resource | Request | GitLab's answer (bundle first) | Catalog's answer (twin) | Basis |
|---|---|---|---|---|
| Every version published while maintained: `1.0.0`, `v1.1.0`, `2.0.0-rc.1`, `v1.2.0`, `1.2.1`, `3.0.0` | `~latest`, `1`, `1.0`, `1.1`, `1.2`, `3` | `3.0.0`, `1.2.1`, `1.0.0`, `v1.1.0`, `1.2.1`, `3.0.0` | The same versions, content and nested include | Observed |
| Same | `2` (only a prerelease), `9` | `content not found` | Same | Observed |
| Same | `1.1.0`, `1.2.0`, `v1.0.0`, `v2.0.0-rc.1` (the tag differs by its `v`) | The bundled version | `content not found` | Observed: **differ** |
| `1.0.0`, `2.0.0` published before it was maintained, nothing since | `~latest`, `1`, `2` | The catalog's: there is no bundle | Same | Observed |
| Then `1.1.0`, `v1.2.0`, `1.3.0-rc.1` published while maintained | `~latest` | `v1.2.0` | `2.0.0` | Observed: **differ** |
| Same | `1`, `1.0`, `2` | `v1.2.0`; `1.0.0` and `2.0.0` by falling back to the catalog | Same | Observed |
| Same, after the backfill's service ran on each version | `~latest` | `2.0.0` | `2.0.0` | Observed: agree again |
| Release `3.0.0` deleted | `~latest`, `3` | `3.0.0`: the bundle stays | `1.2.1`; `content not found` | Observed: **differ** |
| Tag `v1.2.0` deleted (its release goes too) | `v1.2.0` | The bundled version | `content not found` | Observed: **differ** |
| `3.0.0` republished on another commit | `~latest`, `3.0.0` | The new commit: the bundle is overwritten | Same | Observed |
| `v4.0.0` then `4.0.0` published | `~latest`, `4`, `v4.0.0` | `4.0.0`: one bundle per semver, the last published | `v4.0.0` for all three | Observed: **differ** |
| `5.0.0` then `v5.0.0` published | `~latest`, `5`, `5.0.0` | `v5.0.0` | `5.0.0` for all three; the order of a tie is not defined | Observed: **differ** |

No twin was needed for these: the catalog's answer was read from GraphQL.

| State | Request | GitLab's answer | Basis |
|---|---|---|---|
| Level set back to unverified, then `2.0.0` published | `~latest` | `1.1.0`, the last bundled; the catalog's latest is `2.0.0` | Observed: **differ** |
| Removed from the catalog | `~latest`, `1.0.0` | The bundled versions, not the non-catalog error | Observed: **differ** |
| Project renamed, then `1.2.0` published | `~latest` by the old path | `1.1.0`: old bundles stay under the old path. The new path gives `1.2.0` | Observed: **differ** |
| Project deleted | `~latest` | The bundled version | Observed (deletion scheduled, not yet final) |
| Project made private | `~latest` | The bundled version. A new release is refused: `Catalog resource is not public` | Observed |
| Both flags on | A subset of the first table | Unchanged: the flags do not affect resolution | Observed |

What each API shows:

| API | Flag off | Flag on | Basis |
|---|---|---|---|
| GraphQL `ciCatalogBundledResource` | Null for every path | Every bundle, those of the renamed, private, removed, deleted and unverified projects included. `latestVersionName` can be a prerelease, so it is not `~latest` | Observed |
| `GET /ci/catalog/bundled_components/component` | One exact version, `v` ignored; 404 for `~latest` and partials | Not probed; it reads no flag | Observed; read from code |
| `GET /ci/catalog/bundled_components` | **Lists every bundled component with its version and digest, without a token** | The same | Observed |
| Both REST calls, for a project now renamed, private, removed, deleted or unverified | 404, or absent from the list, although GitLab still resolves the bundle | List: the same | Observed |

Read from code, not observed: the REST calls also omit a component row with no digest, which
include resolution would still use (`list_service.rb`, `fetch_service.rb` in
`app/services/ci/catalog/bundled_resources/`; `lib/gitlab/ci/catalog/bundle/reader.rb`). The
backfill task fills in missing digests and bundles
(`lib/tasks/ci/backfill_catalog_bundles_task.rb`); nothing in the API says whether an
operator ran it. No code path found at the pin removes a bundle when a release, a resource
or a project goes away.

**A wrong lock today.** The note above says other resources are never bundled. That is false
for one that was GitLab-maintained and no longer is. Against the instance above, flag off,
`lock` recorded `2.0.0` (step `catalog`) for `~latest` of the unverified resource, where
GitLab used `1.1.0`. For the resource removed from the catalog it recorded the `~latest`
error, where GitLab used the bundle. No API answer reveals either state while the flag is
off.

**Recommendation to the owner.** Do not resolve through the catalog. Keep the refusal, or
replace it by reading the bundle list, which needs no flag:

1. Only if the resource is `GITLAB_MAINTAINED`, its project is public, and the address is the
   project's current path: otherwise the list omits bundles that GitLab uses.
2. Read `GET /ci/catalog/bundled_components` to the last page, and select the highest
   version that matches, without prereleases: B. Select C the same way from the catalog.
3. If B exists and is equal to or higher than C by semver, record **the bundle's** content
   and SHA, never the catalog's: they differ for a `v` tie or a deleted release.
4. If C is higher than B, or there is no B, keep exit 2. Either C predates the maintained
   level (GitLab uses B) or its bundle has no digest (GitLab uses C); `lock` cannot tell.

Residual risk of that rule: a version whose release was deleted, whose bundle has no digest
and which is higher than B would be missed. The list has no filter by path, so its cost grows with the
instance (at most 100 rows a page). The wrong lock above is separate and stays either way.

Observed on gitlab.com on 2026-12-22, without a token: `GET /ci/catalog/bundled_components`
answers 200, paged by cursor, with 91 rows on its only page, for three resources and seven
versions (`components/opentofu` 5.1.1 to 5.3.0, `components/ai-catalog` 0.0.33 and 0.0.34,
`components/secret-detection` 2.4.1). For each of the three, the highest bundled version is
the catalog's latest, read from GraphQL the same day, so the rule above would lock their
`~latest`. `components/sast`, also `GITLAB_MAINTAINED`, has no row (catalog latest `3.5.0`):
step 4 keeps it not resolved until it publishes again. The `ci_catalog_bundled_components`
flag is off there (`oracle-tier3`, run 51066496507).

Not tested: whether the backfill ran on gitlab.com, rows without a digest, a Cells instance
that syncs its bundles, and the final removal of a deleted project.

## Decision drivers

- [ADR-0007](0007-pin-upstream-gitlab-version.md): the target is GitLab's behaviour at the pin,
  not its prose. A pipeline that GitLab accepts must lock to the SHA GitLab would use.
- [ADR-0005](0005-explicit-external-resolution.md): `check` reads only the lock and local
  sources; anything that could have moved since `lock` must be visible, not hidden.
- [ADR-0006](0006-dual-diagnostics-model.md): what GitLab would report and what the tool
  adds are separate diagnostics.

## Options

### A. Follow the code at the pin (recommended)

`lock` reproduces steps 3-7 exactly, with the `gitlab` source's API reads standing in for the
database (catalog versions, releases by tag, commit by ref, in that order), and records which
step matched. GitLab's error messages are reproduced byte for byte. The doc/code differences
above are recorded as known discrepancies, not "fixed".

- Lock results match what GitLab runs, including the silent fall-throughs.
- The API emulation must be calibrated against tier 2 (the probes above), and moves with the
  pin.
- Users who read the docs can be surprised; the `explain`/`includes` output must say which
  step resolved the version.

### B. Follow the documentation

`lock` applies SHA > tag > branch > `~latest`/partial (catalog only), never falling through.

- Simple to explain and matches what users read.
- Locks a different SHA than GitLab in the "Differ" rows (moved release tags, release-tag
  shadowing, partial fall-through), so `check` would certify a pipeline GitLab composes
  differently. Contradicts ADR-0007.
- The documented order is ambiguous where it is silent (bundles, redirects, `v` prefixes).

### C. Refuse ambiguous addresses: require a full version or SHA in the lockfile

`lock` accepts only a full 40-hex SHA or a full semver that matches a published catalog
release; `~latest`, partials, branches and bare tags are refused.

- Every lock entry is immutable by construction; no "moved" state to report.
- Rejects configurations GitLab accepts (branch references are common in development, and
  `@$CI_COMMIT_SHA` self-references are the documented testing pattern), so the tool would
  fail where GitLab succeeds.
- Still needs A's order to check that a full semver really is the catalog release GitLab
  picks. C is therefore a policy that can sit on top of A, not an alternative to it.

## Implications for the lockfile

Whatever the option, a component lock entry needs, for `check` to be deterministic and for
the tool to say what moved:

| Field | Why |
|---|---|
| Address as written and as expanded, with the variables used | Lock key; `$CI_SERVER_FQDN` and `$CI_COMMIT_SHA` are common in addresses |
| Requested reference (VERSION) and its kind (`latest`, `partial`, `semver`, `sha`, `other`, the classes of `instance_path.rb:123-130`) | Decides whether the result can move |
| Step that matched: `bundle`, `catalog`, `release`, `ref` | Explains the result; the docs predict a different step in the "Differ" rows |
| Project full path requested and resolved (after redirect) | Nested `local:` includes resolve in the resolved project |
| Resolved commit SHA (full) | What GitLab reads |
| Matched catalog version (with its `v` if any) or empty | Feeds `$[[ component.version ]]` |
| Template path matched (`templates/x.yml` or `templates/x/template.yml`) | Which file was read |
| `sha256` of the content | Detects a lock edited by hand or a corrupted store |
| Resolution time and server FQDN | "resolved on <date> against <host>" |

`check` never re-resolves. It reports the lock entry as GitLab would see it, plus, for an
entry whose kind is `latest`, `partial`, or `other` resolved through `ref` (a branch or a tag
without a release), a tool-side advisory (ADR-0006), not a GitLab error: the reference floats,
the lock pinned it to `<version or sha>` on `<date>`, and `lock --update` would re-resolve
it. An entry resolved through `release` or `catalog` for a full semver, or a full SHA through
`ref`, gets no advisory. An address with no lock entry stays "not checked" (exit 2), as the
tool already reports unresolved includes. A self-reference to the project being checked
(`<fqdn>/<this project>/x@$CI_COMMIT_SHA`) should be read from the worktree rather than the
lock; that belongs to the lockfile decision being drafted in parallel.

## Recommendation

Option A, with the floating-reference advisory, and C kept available as a later opt-in
policy (for example `lock --require-immutable`) rather than the default. Before slice 4
exits, run the tier-2 probes and amend this record with what Gitaly does for the rows marked
"unverified live".

## Decision

Option A, accepted by the owner on 2026-12-18. `lock` resolves a component's VERSION as
GitLab v19.7.0's code does (bundle, then catalog version, then release tag, then git ref,
with the silent fall-throughs), even where that contradicts the documented order. `check`
reports `~latest`, partial and branch references, and tags without a release, as a
tool-side advisory and does not refuse them. Option C stays available as a later opt-in
policy.

## Consequences

The `gitlab` source implements the three-step lookup and records the step that matched;
`check` reports floating references with the advisory LINT010;
`includes` and `explain` show the requested reference, step, version and SHA;
research/includes.md §6.2 and §11 point here. The tier-2 probes were run on 2026-12-18 and
are recorded under "What was observed"; they are kept as recorded-shape tests rather than
compatibility cases, which cannot express them.

## Amendment 2026-12-22: floating versions from the bundle list, and one accepted limit (accepted, owner)

Two owner decisions on what the experiment of 2026-12-22 found (beads `gct-3vr`, `gct-6k6`).

**1. `lock` resolves a floating version of a GitLab-maintained component from the public
bundle list.** The rule is the four steps recommended above. It applies only to a
`GITLAB_MAINTAINED` resource whose project is public, addressed by the project's current
path. B is the highest version in `GET /ci/catalog/bundled_components` that matches the
request, prereleases excluded, and C the catalog's, selected the same way. When B exists and
is equal to or higher than C, `lock` records the bundle's content and SHA. Otherwise the
component stays not resolved (exit 2), and resolution through the catalog alone stays
refused. For these components this replaces the refusal that applied whenever the instance
did not say what it bundles. The residual risk is accepted: a version whose release was
deleted, whose bundle has no digest and which is higher than B, is missed. Built in bead
`gct-dzo`, with the observed states of the tables above as recorded-shape tests
(`internal/source/online/bundle_test.go`). `lock` reads the list once per run and at most
300 pages of 100, the number of list requests GitLab answers a minute from one address at the
pin (`lib/gitlab/application_rate_limiter/labkit_adapter/supported_rate_limits.rb`); a longer
list resolves nothing.

The rule was then run against the tier-2 instance, in the states the experiment left
(2026-12-22, read-only: `lock --allow-network` through a relay that let only GET requests
and GraphQL queries pass, and CI Lint for GitLab's answer). On the GitLab-maintained
resources `lock` recorded a bundle for 16 requests, each time with the version, commit and
content GitLab used. It refused 15 (exit 2): GitLab refuses 3 of them (`content not found`)
and resolves 12, which are the cases the rule leaves out (the old path of a renamed project,
a private project, a project scheduled for deletion, a version with no listed bundle). No
request was locked to something GitLab does not use. Three states could not be asked
without changing the instance, and rest on the recorded-shape tests alone: a catalog version
higher than the bundled one, a resource with no bundle at all, and a list longer than one
page.

**2. A resource that was GitLab-maintained and no longer is, is a documented limit.** It
keeps its bundles when it is set back to unverified, removed from the catalog, renamed, made
private or deleted, GitLab still reads them, and no API shows them while
`ci_catalog_bundled_components` is off. `lock` takes a resource that is not GitLab-maintained
as never bundled, so for such a resource it records what the catalog says and exits 0, which
can be another version than GitLab uses (the wrong lock described above). The state cannot
be detected, and the alternative, refusing every floating component version on an instance
whose flag is off, would make `lock` unusable for them on gitlab.com. The owner accepts the
wrong result as a limit; the [CLI reference](../../reference/cli.md#lock) states the
assumption.

The run of 2026-12-22 against the tier-2 instance showed what the limit looks like in the
two states the instance holds:

| State | Request | `lock` and `check` | GitLab |
|---|---|---|---|
| Set back to unverified, bundle `1.1.0`, catalog `1.1.0` and `2.0.0` | `~latest` | Locked at `2.0.0`, the catalog's; valid | Reads the bundle, `1.1.0` |
| Same | `1`, `2`, `1.1.0`, `2.0.0` | The same version and commit as GitLab | |
| Removed from the catalog, bundle `1.1.0` | `~latest`, `1` | Locked as GitLab's error for a project that is not a catalog resource; `check` reports the configuration invalid | Reads the bundle, `1.1.0` |
| Same | `1.1.0` | The same commit and content, with an empty `component.version` | `component.version` is `1.1.0` |

The last row is a face of the limit the experiment had not shown: even an exact version
differs, in the value `$[[ component.version ]]` reads.

**Found by the same run, outside both decisions.** A resource that never was
GitLab-maintained had published the same version with and without a `v` (`5.0.0` and
`v5.0.0`, `4.0.0` and `v4.0.0`). For `~latest` and for `4`, `lock` and GitLab chose
differently. The catalog's order of such a tie has no tie-break (see "What the code does"),
so `lock`, which took the first version the catalog lists, could record a version GitLab does
not use. Since bead `gct-66d`, `lock` refuses the tie: when the highest match of `~latest` or
a partial version is published in both spellings, on one commit or two, the component is not
resolved (exit 2) and the message names both. A tie below the highest match does not matter,
and an exact version has none, since GitLab looks it up by its tag. Nor has a bundle, stored
once per semantic version: for a GitLab-maintained resource whose listed bundle is equal to
such a tie or higher, `lock` still records the bundle.
