# lockfile Specification

## Purpose

Defines how external include content reaches the analysis without the network: the
lockfile `.gitlab-ci-tool.lock`, its content store, what `check` does when an entry is
missing, mismatched or stale, and the `lock` command that writes them
([ADR-0005](../../../docs/explanation/decisions/0005-explicit-external-resolution.md),
[ADR-0014](../../../docs/explanation/decisions/0014-lockfile-format.md), accepted).
The format is specified field by field: six top-level fields, ten entry fields, and the
`request`, `resolved` and `failure` fields of each of the five entry types. CLI goldens are in
`internal/cli/testdata`; external-include fixtures carry a lockfile and its store objects.

## Requirements

### Requirement: Analysis never uses the network
`check`, `dump`, `includes`, `explain`, `trace`, `where-used` and `diff` SHALL read external include content only from the lockfile and its store, whatever flags are given, and SHALL make no network request. Only `lock --allow-network` SHALL construct the `http` and `gitlab` sources.

#### Scenario: Failing transport
- **WHEN** `check` runs on an entry with `remote:`, `project:` and `component:` includes, with every network transport replaced by one that fails the test when called
- **THEN** the test passes, whether or not the includes are locked

### Requirement: The lockfile is canonical JSON at the repository root
The lockfile SHALL be `.gitlab-ci-tool.lock` at the repository root: UTF-8 JSON with two-space indentation, object keys in the order this spec lists them, entries sorted bytewise by `key`, and a final newline. Optional fields that are absent SHALL be omitted, never written as null, except `context_digest`.

#### Scenario: Two lock runs
- **WHEN** `lock` runs twice on the same inputs with the same resolutions
- **THEN** the second run leaves the file byte-identical, `generated_at` included

### Requirement: A lockfile the tool cannot read is a usage error
A lockfile that does not parse, lacks a required field, holds an unknown field, repeats a `key`, has a `lockfile_version` other than `1`, or holds a `resolved` value that is malformed or contradicts its entry's request SHALL be a usage error naming the file and the problem (exit 3). A format change that an older reader would misread SHALL increment `lockfile_version`.

#### Scenario: Newer version
- **WHEN** the lockfile has `"lockfile_version": 2`
- **THEN** `check` says the lockfile version 2 is not supported and exits 3 (golden `check-lockfile-version`)

#### Scenario: Resolved field edited by hand
- **WHEN** the `resolved.reference` of a component entry is not the text after `@` in its address
- **THEN** `check` names the entry and the field and exits 3; the value is never used

### Requirement: lockfile_version and tool identify the format and the writer
The first top-level field SHALL be `lockfile_version`, the integer `1`. The second SHALL be `tool`, the version string of the tool that wrote the file, as `version` prints it; `tool` is informational and SHALL never be compared.

#### Scenario: Fresh lockfile
- **WHEN** `lock --allow-network` writes a lockfile
- **THEN** it starts with `"lockfile_version": 1` and `"tool": "<version>"` (golden `lock-remote`)

### Requirement: gitlab and context_digest record what the entries were resolved for
The third top-level field SHALL be `gitlab`, an object with `version` (such as `19.7.0`), `edition` (`ce` or `ee`) and `commit` (40 lowercase hex digits) of the pinned profile. The fourth SHALL be `context_digest`: `sha256:` and 64 lowercase hex digits of the `--context` file re-encoded with sorted keys and no insignificant space, without the `value` of a variable marked `masked`, or null when `lock` ran without one.

#### Scenario: No context
- **WHEN** `lock --allow-network` runs without `--context`
- **THEN** the lockfile holds `"context_digest": null` and the pinned `gitlab` object (golden `lock-remote`)

#### Scenario: A masked value is not digested
- **WHEN** two context files differ only in the value of a masked variable
- **THEN** their `context_digest` is the same

### Requirement: generated_at and entries close the top level
The fifth top-level field SHALL be `generated_at`, the RFC 3339 UTC time, to the second, of the last write; it SHALL never be compared. The sixth SHALL be `entries`, the array of entries, possibly empty.

#### Scenario: Nothing external
- **WHEN** `lock` runs on a configuration with only local includes
- **THEN** the lockfile holds `"entries": []` and `lock` exits 0

### Requirement: key, type and request identify an entry
Each entry SHALL start with `key`, a string unique in the file made of the `type`, a space and the type's key fields; then `type`, one of `remote`, `project-file`, `project-tree`, `component`, `template`; then `request`, an object of the fields that were asked for, after variable expansion, as each type specifies.

#### Scenario: Remote key
- **WHEN** `lock --allow-network` resolves `https://example.com/ci.yml`
- **THEN** its entry starts with `"key": "remote https://example.com/ci.yml"`, `"type": "remote"`, `"request": {"url": "https://example.com/ci.yml"}` (golden `lock-remote`)

### Requirement: outcome and failure record how the request ended
After `request`, an entry SHALL hold `outcome`: `found`, or one of the failures its type lists. A failure SHALL be one GitLab would report with certainty, the same way on every attempt (see "Only certain failures are locked"). When `outcome` is not `found`, `failure` SHALL follow, an object of the parameters GitLab's message needs (possibly empty).

#### Scenario: Project failure entry
- **WHEN** `lock --allow-network` asks for ref `nope` of `group/lib` and the server reports no such ref
- **THEN** the entry has `"outcome": "ref-not-found"` and `"failure": {}`, and no `resolved`, `digest` or `size` (golden `lock-project-ref-not-found`)

### Requirement: resolved, digest and size describe found content
When `outcome` is `found`, the entry SHALL hold `resolved`, an object of the resolved identity as each type specifies; `digest`, `sha256:` and 64 lowercase hex digits of the content; and `size`, the content's length in bytes. They SHALL be absent otherwise.

#### Scenario: Found remote
- **WHEN** `https://example.com/ci.yml` answers a 120-byte body
- **THEN** its entry holds `"outcome": "found"`, `"resolved": {"url": …}`, `"digest": "sha256:…"` and `"size": 120` (golden `lock-remote`)

### Requirement: assumptions and resolved_at end an entry
An entry SHALL end with `assumptions`, a sorted array of the server checks assumed to pass offline (in this slice only `download_code`, on `project-file`, `project-tree` and `component` entries), and `resolved_at`, the RFC 3339 UTC time of the resolution, which SHALL never be compared.

#### Scenario: Project assumption
- **WHEN** a project file is locked
- **THEN** its entry holds `"assumptions": ["download_code"]` and the include edge shows the assumption

### Requirement: A remote entry pins a URL's body
A `remote` entry's key field SHALL be the URL; `request` and `resolved` SHALL hold `url`; its content SHALL be the response body. Its failures SHALL be `http-status`, with `failure.status` a 4xx status code other than 408, 425 and 429, and `empty-response`.

#### Scenario: Remote 404
- **WHEN** `lock --allow-network` gets 404 for a URL
- **THEN** the entry has `"outcome": "http-status"` and `"failure": {"status": 404}` (golden `lock-remote-404`)

### Requirement: A project-file entry pins a file of another project
A `project-file` entry's key fields SHALL be `<project>@<ref>:<file>`; `request` SHALL hold `project` (downcased), `ref` (as written, `HEAD` when absent) and `file` (leading slashes removed); `resolved` SHALL hold `project` (canonical full path), `sha` (40 hex digits, 64 in a SHA-256 repository) and `file`; its content SHALL be the file's bytes. Its failures SHALL be `project-not-found`, `ref-not-found`, `file-not-found` and `file-empty`.

#### Scenario: Project file
- **WHEN** `lock --allow-network` resolves `{project: Group/Lib, ref: v1, file: a.yml}`
- **THEN** the entry's key is `project-file group/lib@v1:a.yml` and `resolved` names the SHA of `v1` (golden `lock-project-file`)

### Requirement: Only certain failures are locked
A failure that depends on the moment (a timeout, a connection error, HTTP 408, 425, 429 or 5xx) or on access the request lacked SHALL never be recorded; the request is not resolved (`SRC013`). A project an anonymous request cannot see or read SHALL be not resolved; with a token it SHALL be `project-not-found`, GitLab's message for a missing and a hidden project alike.

#### Scenario: Rate-limited remote not locked
- **WHEN** the remote server answers 429 during `lock --allow-network`
- **THEN** no entry is written for the URL, `SRC013` reports the failure and `lock` exits 2 (golden `lock-remote-429`)

#### Scenario: Anonymous request for a hidden project not locked
- **WHEN** `lock --allow-network` runs without a token and the API answers 404 for the project of an `include: project`
- **THEN** no entry is written for the request, `SRC013` says the pipeline's user may see the project, and `lock` exits 2 (golden `lock-project-not-visible`)

### Requirement: A project-tree entry pins a project's file list
A `project-tree` entry's key fields SHALL be `<project>@<ref>`; `request` SHALL hold `project` and `ref` (a ref or a SHA); `resolved` SHALL hold `project` and `sha`; its content SHALL be the tree's blob paths, bytewise sorted, each followed by `\n`. Its failures SHALL be `project-not-found` and `ref-not-found`. Wildcards and `rules:exists` in another project read it.

#### Scenario: Tree for a nested wildcard
- **WHEN** a locked project file includes `ci/*.yml`
- **THEN** `lock` writes a `project-tree` entry for that project at the file's SHA (golden `lock-project-tree`)

### Requirement: A component entry pins a component address
A `component` entry's key field SHALL be the expanded address; `request` SHALL hold `address`; `resolved` SHALL hold `project`, `sha`, `path` (`templates/<name>.yml` or `templates/<name>/template.yml`), `name`, `version` (empty unless a catalog release or a bundled version), `reference` (the text after `@`) and `step`; its content SHALL be the template file. Its failure SHALL be `component-error`, `failure.message` holding GitLab's text after `Component '<address>' - `.

#### Scenario: Partial version
- **WHEN** `lock --allow-network` resolves `gitlab.com/group/comp/build@1.2` to release `1.2.3`
- **THEN** the entry's `resolved` holds `"version": "1.2.3"` and `"reference": "1.2"` (golden `lock-component`)

### Requirement: A component entry records the step that matched
A `component` entry's `resolved.step` SHALL be the step of ADR-0013's order that gave the SHA: `bundle` (a GitLab-maintained component bundled with the instance), `catalog` (a published catalog version), `release` (a release whose tag is the reference) or `ref` (any branch, tag or SHA).

#### Scenario: Reference that is only a branch
- **WHEN** `lock --allow-network` resolves `gitlab.com/group/comp/build@main` and `main` is neither a catalog version nor a release
- **THEN** the entry's `resolved` holds `"step": "ref"` and `"version": ""`

### Requirement: A tie between two spellings of a version is not guessed
When no bundle settles `~latest` or a partial version, and the highest matching catalog version, prereleases excluded, is published more than once under one semantic version (`5.0.0` and `v5.0.0`), the component SHALL be not resolved (`SRC013`), whether or not the tags share a commit: GitLab's order between them is not defined. The message SHALL name both versions.

#### Scenario: Tie at the highest match
- **WHEN** a catalog resource has published `5.0.0` and `v5.0.0` and `lock` resolves its component at `~latest`
- **THEN** no entry is written, `SRC013` names both, and `lock` exits 2

#### Scenario: Exact version of a tie
- **WHEN** `lock` resolves the same component at `v5.0.0`
- **THEN** the entry's `resolved` holds `"step": "catalog"` and `"version": "v5.0.0"`

### Requirement: A bundled component is locked from the bundle
`lock` SHALL look a component up in the instance's bundles before its project. A hit SHALL be recorded with step `bundle`, the bundle's SHA, version and entry file; the bundle's other files SHALL be readable in the project at that SHA with the same bytes, else the request is not resolved.

#### Scenario: Bundled component
- **WHEN** `lock --allow-network` resolves `gitlab.com/components/scan/scan@2` and the instance bundles version `2.1.0`
- **THEN** the entry's `resolved` holds `"step": "bundle"` and `"version": "2.1.0"`, and `check` composes it with no network (golden `lock-component-bundled`)

### Requirement: A floating version is locked from the bundle list
When GraphQL does not list the instance's bundles, `~latest` or a partial version of a GitLab-maintained component SHALL be resolved from the instance's REST bundle list (ADR-0013, amendment of 2026-12-22): when its project is public and addressed by its current path, and the list's highest match, prereleases excluded, is not lower than the catalog's, `lock` SHALL record that bundle, step `bundle`. The list SHALL be read to its last page, at most 300 pages of 100.

#### Scenario: Floating version in the bundle list
- **WHEN** the bundle list holds `v1.1.0` and `2.0.0-rc.1` of a public GitLab-maintained resource whose highest catalog version is `v1.1.0`, and `lock` resolves its component at `~latest`
- **THEN** the entry holds `"step": "bundle"`, `"version": "v1.1.0"` and the bundle's SHA (golden `lock-component-bundle-list`)

### Requirement: A bundle the instance does not show is not guessed
When GraphQL does not list the instance's bundles, a GitLab-maintained component at a floating version that the bundle list does not settle, or at an exact version the instance does not serve, SHALL be not resolved (`SRC013`), never resolved from the project.

#### Scenario: Catalog version higher than the listed bundles
- **WHEN** the highest listed bundle that matches is `v1.2.0` and the catalog has `2.0.0`
- **THEN** no entry is written and `lock` exits 2 with `SRC013`

#### Scenario: Bundles not listed
- **WHEN** neither GraphQL nor the bundle list shows a bundle for a GitLab-maintained component at `~latest` and the instance's bundled components flag is not known to be on
- **THEN** no entry is written, `SRC013` says why, and `lock` exits 2 (golden `lock-component-bundle-unknown`)

### Requirement: A template entry records the bundled template for drift
A `template` entry's key field SHALL be the template name; `request` SHALL hold `name`; `resolved` SHALL hold `name`, `path` (the path in the bundle) and `gitlab_version`; its content SHALL be the bundled file. It has no failure: a template not in the bundle is not locked.

#### Scenario: Template entry
- **WHEN** `lock` runs on an entry including `Jobs/Build.gitlab-ci.yml`
- **THEN** the lockfile holds a `template` entry with the bundle's digest, without `--allow-network`

### Requirement: Content is stored by digest and verified on every read
The content of every `found` entry SHALL be stored once, exactly as fetched, in `.gitlab-ci-tool/store/sha256/<64 hex digits>` beside the lockfile. Every read SHALL compare the object's SHA-256 and length with `digest` and `size`; a missing object or a mismatch SHALL be a `SRC` error naming the entry and the document, the include SHALL NOT be followed, and the result SHALL be incomplete.

#### Scenario: Object edited by hand
- **WHEN** a store object's bytes no longer match its entry's digest
- **THEN** a `SRC` diagnostic names the entry and the document, the bytes are not parsed and `check` exits 2 (golden `check-lock-digest-mismatch`)

#### Scenario: Object missing
- **WHEN** an entry's store object is absent
- **THEN** a `SRC` diagnostic names it and `check` exits 2

### Requirement: An unlocked request makes the result incomplete
With no lockfile, or no entry for an external request, `check` SHALL emit a `SRC` error of the extended view naming the request and the `lock --allow-network` command, SHALL NOT follow the include, and SHALL make the result incomplete (exit 2); diagnostics after it in GitLab's order SHALL be uncertain.

#### Scenario: Request not locked
- **WHEN** the entry includes a remote file and the lockfile has no entry for it
- **THEN** the extended view holds a `SRC` error naming the URL and the command, and `check` exits 2 (golden `check-remote-not-locked`)

### Requirement: A recorded failure is a certain GitLab error
An entry whose `outcome` is a failure SHALL make `check` report GitLab's message for that failure in the GitLab view, as a certain error (exit 1), as the `external-includes` spec gives it per type.

#### Scenario: Recorded missing file
- **WHEN** the lock records `file-not-found` for `group/lib@main:a.yml`
- **THEN** the GitLab view holds ``Project `group/lib` file `a.yml` does not exist!`` and `check` exits 1 (fixture `include-forms/project-file-absent-at-ref`)

### Requirement: A stale lockfile warns, and fails under --locked
A lockfile whose `gitlab` object differs from the pinned profile or whose `context_digest` differs from the current context's, and a `template` entry whose digest differs from the bundle's, SHALL be stale: `check` SHALL emit a `SRC` warning naming what changed and use the locked content (templates: the bundle). With `--locked` it SHALL emit a `SRC` error instead, use no stale entry, and the result SHALL be incomplete.

#### Scenario: Locked under another pin
- **WHEN** the lockfile's `gitlab.version` differs from the pinned version
- **THEN** `check` warns and uses the entries; `check --locked` reports a `SRC` error and exits 2 (golden `check-lock-stale`)

#### Scenario: Context changed
- **WHEN** the lockfile was written with one `--context` and `check` runs with another
- **THEN** a `SRC` warning names the context digest change

### Requirement: Unused entries are reported
An entry no request of the analysis used SHALL be reported as an `info` diagnostic, and as a `SRC` warning under `--locked`; it SHALL NOT change the exit code.

#### Scenario: Include removed
- **WHEN** an include is removed from the configuration and the lockfile is not updated
- **THEN** `check` reports the entry as unused and its exit code is unchanged

### Requirement: lock collects every external request
`lock [FILE]` SHALL run the analysis up to include expansion with the same root, mode, context and flags as `check`, and collect every external request, header includes, project trees and the nested includes of locked content included. It SHALL keep each existing entry whose object verifies and whose lockfile is not stale.

#### Scenario: Nested request
- **WHEN** a remote file, once locked, includes another remote file
- **THEN** one `lock --allow-network` run locks both

#### Scenario: Request built from a masked variable
- **WHEN** `lock --allow-network` runs on a project include `Grp/$TOKEN`, `TOKEN` masked
- **THEN** no request is sent, no entry is written, and `lock` exits 2 with `TOOL001`

### Requirement: lock resolves only with --allow-network
Requests not kept SHALL be resolved through the `http` source (remote) and the `gitlab` source (project files, project trees, components) only when `--allow-network` is given; templates SHALL be locked from the bundle. Without `--allow-network`, each request needing the network SHALL be a `SRC` error naming it; `--offline` with `--allow-network` SHALL be a usage error.

#### Scenario: Network not allowed
- **WHEN** `lock` runs without `--allow-network` on an entry with one unlocked remote include
- **THEN** a `SRC` error names the URL and says the network is disabled, and `lock` exits 2 (golden `lock-network-disabled`)

#### Scenario: Transient failure not locked
- **WHEN** the remote server answers 503 during `lock --allow-network`
- **THEN** no entry is written for the URL, a `SRC` error reports the failure and `lock` exits 2

### Requirement: lock prunes and writes only on change
`lock` SHALL drop unused entries and store objects only in a run that resolved every request, and SHALL write only when content, timestamps excluded, changed.

#### Scenario: Unused entry pruned
- **WHEN** an include is removed from the configuration and `lock --offline` runs
- **THEN** its entry and store object are removed and `lock` exits 0

### Requirement: lock's exit code tells how far it got
`lock` SHALL exit 0 when every request is locked; 1 when a certain GitLab error stops include expansion, leaving an existing lockfile and store unchanged but for entries no request can match; 2 when a request stays unresolved, likewise, or writing what was resolved when there is no lockfile, and when `--locked` meets a stale lockfile; 3 on a usage or internal error.

#### Scenario: Stale lockfile under --locked
- **WHEN** `lock --locked` runs and the lockfile is stale
- **THEN** it writes nothing and exits 2

#### Scenario: Syntax error in the entry
- **WHEN** `lock` runs on an entry with a YAML syntax error and the lockfile holds no entry with a masked key or value
- **THEN** it prints the error, writes nothing and exits 1

### Requirement: lock drops entries with a masked key or value
An entry whose key holds `[MASKED]`, or that holds the value of a variable the context marks `masked`, SHALL be dropped, no request being able to match it, and named in the output even when the run is incomplete, a request stays unresolved or a certain GitLab error stops include expansion, every other entry being kept. `lock --locked` on a stale lockfile SHALL write nothing; it SHALL instead report a `SRC` error naming each such entry, with the value masked, and exit 2.

#### Scenario: Entry with a masked key
- **WHEN** the lockfile holds `template [MASKED]xx.gitlab-ci.yml` from an earlier build and `lock` runs with a request it cannot resolve
- **THEN** that entry and its store object are removed, the other entries are kept, and `lock` exits 2

#### Scenario: Entry holding a value masked since
- **WHEN** the lockfile holds `template Jobs/Build.gitlab-ci.yml`, the context then marks a variable of value `Jobs/Build` as `masked`, and `lock` runs with a request it cannot resolve
- **THEN** that entry and its store object are removed and named with the value masked, the other entries are kept, and `lock` exits 2

#### Scenario: Entry holding a value masked since, configuration error
- **WHEN** the lockfile holds such an entry and `lock` runs on an entry file with a YAML syntax error
- **THEN** that entry and its store object are removed and named with the value masked, the other entries are kept, and `lock` exits 1

#### Scenario: Entry holding a value masked since, --locked
- **WHEN** the lockfile holds such an entry and is stale, and `lock --locked` runs
- **THEN** the lockfile and the store are unchanged, a `SRC` error names the entry with the value masked, and `lock` exits 2

### Requirement: The http source is restricted
The `http` source SHALL accept only `http` and `https` URLs; refuse a redirect to another host, and any address the IANA special-purpose registries do not list as globally reachable, NAT64 and 6to4 included, unless `--allow-private-network` is given; send no credentials or cookies; stop reading a body at `max_yaml_size_bytes`; and time out as GitLab does (open 10 s, read 30 s). A refused or failed fetch SHALL be a `SRC` error, never an entry.

#### Scenario: Redirect to another host
- **WHEN** `https://example.com/ci.yml` redirects to `https://other.example/ci.yml`
- **THEN** `lock` refuses it with a `SRC` error and writes no entry

#### Scenario: Private address
- **WHEN** a remote include points at `http://127.0.0.1/ci.yml`
- **THEN** `lock --allow-network` refuses it unless `--allow-private-network` is given

#### Scenario: Reserved address
- **WHEN** a remote include's host resolves to `198.18.0.1`, `240.0.0.1` or `64:ff9b::7f00:1`
- **THEN** `lock --allow-network` refuses it as it does a private address

### Requirement: The gitlab source uses an explicit token and never stores it
The `gitlab` source SHALL talk to `https://<server_fqdn>` of the context (`http://` under `--insecure-http`), read its token from the environment variable named by `--token-env` (default `GITLAB_TOKEN`), make anonymous requests without one, and never write the token to the lockfile, the store, a diagnostic or standard output. Access SHALL be that of the token's user.

#### Scenario: Endless pagination
- **WHEN** a project's file list or a component's version list does not end within 2,000 pages of 100
- **THEN** the request is not resolved (`SRC013`), no entry is written and `lock` exits 2; the list is never cut short

#### Scenario: Token not leaked
- **WHEN** `lock --allow-network` runs with a token and a request fails
- **THEN** neither the diagnostics nor the written files contain the token

### Requirement: Plain HTTP reaches a local GitLab only
`lock --insecure-http` SHALL call the GitLab server over `http://`. It SHALL be a usage error without both `--allow-network` and `--allow-private-network`. The address dialled, after DNS resolution, SHALL be loopback, private or link-local; any other SHALL be refused before the connection (`SRC013`). The token SHALL be sent to the server only, and the lockfile SHALL NOT record the scheme.

#### Scenario: Local instance without TLS
- **WHEN** `lock --allow-network --allow-private-network --insecure-http` runs with a `server_fqdn` on loopback that serves plain HTTP
- **THEN** the project's entries are locked as over HTTPS, and `check --locked` reads them

#### Scenario: Flags missing
- **WHEN** `lock --insecure-http` runs without `--allow-private-network`
- **THEN** it names the flags needed, sends nothing and exits 3

#### Scenario: Public address
- **WHEN** `server_fqdn` resolves to a public address, or to the NAT64 form of one, under `--insecure-http`
- **THEN** `lock` refuses to connect, reports `SRC013` and writes no entry for the request

### Requirement: A remote entry records the charset of its response
A `found` `remote` entry SHALL hold `charset`, after `size`: the `charset` parameter of the response's `Content-Type`, as sent. When the response names none, it SHALL be `""` if the content is not all ASCII and absent otherwise. On any other entry it SHALL be a usage error. An entry that lacks it and whose content is not all ASCII SHALL be valid, and `lock` SHALL resolve it again.

#### Scenario: Charset named
- **WHEN** `lock --allow-network` gets `Content-Type: text/plain; charset=ISO-8859-1`
- **THEN** the entry holds `"charset": "ISO-8859-1"` (`TestRemote` in `internal/source/online`)

#### Scenario: Entry of an earlier version
- **WHEN** the lockfile holds a remote entry without `charset` whose content holds `é`, and `lock --allow-network` runs
- **THEN** the URL is requested again and the entry has the field (`TestCharsetField` in `internal/source/lock`)
