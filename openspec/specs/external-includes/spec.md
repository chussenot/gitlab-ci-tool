# external-includes Specification

## Purpose

Defines the include forms other than `local`: `template`, `project`, `remote`, `component`
and `artifact` (`lib/gitlab/ci/config/external/file/*.rb`, `mapper/{matcher,location_expander}.rb`,
`lib/gitlab/template/**`, `lib/gitlab/ci/components/instance_path.rb`;
[research/includes.md §2.5, §3, §6](../../../docs/explanation/research/includes.md)).
`template` content comes from a bundle vendored at the pin; the content of `project`,
`remote` and `component` comes only from the lockfile (`lockfile` spec). The fixtures of
external includes carry their lockfile and store objects in the txtar, and the oracle stubs
GitLab's sources from the same files.

## Requirements

### Requirement: An include item has exactly one type subkey
An include hash SHALL be classified by its subkeys `local`, `project`, `remote`, `template`, `artifact` and `component`; none SHALL fail with GitLab's valid-subkey message, more than one with ``Each include must use only one of: `local`, `project`, `remote`, `template`, `artifact`, `component` ``. The slice-1 `TOOL` diagnostics for these forms SHALL be removed.

#### Scenario: No type subkey
- **WHEN** the entry includes `[{foo: bar}]`
- **THEN** the GitLab view holds ``` `{"foo":"bar"}` does not have a valid subkey for include. Valid subkeys are: `local`, `project`, `remote`, `template`, `artifact`, `component` ``` (fixture `include/invalid-entry-unknown-subkey`)

### Requirement: Every type checks its location's form
Every type SHALL check that its location is a string and, except `component`, that its base name ends in `.yml` or `.yaml` in any case, with the messages of the `local-includes` spec; the base name of a URL includes its query string.

#### Scenario: Remote URL with a query string
- **WHEN** the entry includes `https://example.com/ci.yml?ref=main`
- **THEN** the GitLab view holds ``Included file `https://example.com/ci.yml?ref=main` does not have YAML extension!`` (fixture `include-forms/remote-url-query`)

### Requirement: template includes read the bundle of the pinned GitLab version
A `template:` location SHALL end with `.gitlab-ci.yml` (``Template file `x` is not a valid location!``) and SHALL be read from the bundle vendored from `lib/gitlab/ci/templates/` at the pin, never from the network. A name not found SHALL fail with ``Included file `x` is empty or does not exist!``. The bundle's upstream commit SHALL equal the pin.

#### Scenario: Template found
- **WHEN** the entry includes `{template: Jobs/Build.gitlab-ci.yml}`
- **THEN** the bundled file is included with no network access (fixture `include-forms/template-subdirectory`)

#### Scenario: Wrong suffix
- **WHEN** the entry includes `{template: Jobs/Build.yml}`
- **THEN** the GitLab view holds ``Template file `Jobs/Build.yml` is not a valid location!`` (fixture `include-forms/template-wrong-suffix`)

#### Scenario: Unknown template
- **WHEN** the entry includes `{template: Nope.gitlab-ci.yml}`
- **THEN** the GitLab view holds ``Included file `Nope.gitlab-ci.yml` is empty or does not exist!`` (fixture `include-forms/template-unknown`)

### Requirement: Templates are looked up as GitLab's template finder does
A template name SHALL be looked up as `GlobalTemplateFinder#find` does: category directories in GitLab's order, the `SAST` special case, excluded patterns, path traversal refused. A lookup that differs between the CE and EE editions SHALL follow the EE recordings and SHALL be a `TOOL` where none exists. Templates SHALL include templates.

#### Scenario: Template that includes a template
- **WHEN** the entry includes `Auto-DevOps.gitlab-ci.yml`
- **THEN** its nested `template:` includes are followed and the corpus case passes at O3 (fixture `templates/Auto-DevOps`)

### Requirement: project includes expand to one location per file
A `project:` include SHALL expand to one location per `file:` entry, a missing or empty `file:` silently yielding none, with `ref` defaulting to `HEAD`, the project name downcased and leading slashes removed from each path. Each location SHALL read the lock entry of `(project, ref, file)`; the `download_code` check SHALL be assumed to pass and the assumption recorded on the edge.

#### Scenario: Two files of one project
- **WHEN** the entry includes `{project: Group/Lib, ref: v1, file: [a.yml, b.yml]}` and both are locked as found
- **THEN** `a.yml` then `b.yml` of `group/lib` at the locked SHA are merged (fixture `include-forms/project-two-files`)

#### Scenario: Not locked
- **WHEN** no lock entry exists for the request
- **THEN** a `SRC` diagnostic names the request, no network request is made and `check` exits 2 (golden `lock-project-not-visible`)

### Requirement: A recorded project failure gives GitLab's message
A lock entry recording `project-not-found`, `ref-not-found`, `file-not-found` or `file-empty` SHALL give GitLab's message for it in the GitLab view, as a certain error: ``Project `p` not found or access denied! Make sure any includes in the pipeline configuration are correctly defined.``, ``Project `p` reference `r` does not exist!``, ``Project `p` file `f` does not exist!``, ``Project `p` file `f` is empty!``.

#### Scenario: Missing ref
- **WHEN** the lock records `ref-not-found` for `group/lib` at `nope`
- **THEN** the GitLab view holds ``Project `group/lib` reference `nope` does not exist!`` and `check` exits 1 (fixture `include-forms/project-ref-missing`)

### Requirement: remote includes read locked bytes
A `remote:` location SHALL be a URL GitLab's URL sanitizer accepts (``Remote file `x` does not have a valid address!``), read from the lock entry of the URL. A recorded HTTP status (a 4xx; 408, 425, 429 and 5xx are never recorded) SHALL give ``Remote file `x` could not be fetched after 1 attempt because of HTTP code `<code>` error!``, a recorded empty body ``Remote file `x` could not be fetched because the response was empty!``.

#### Scenario: HTTP 404 recorded
- **WHEN** the lock records `http-status` 404 for the URL
- **THEN** the GitLab view holds ``Remote file `https://example.com/ci.yml` could not be fetched after 1 attempt because of HTTP code `404` error!`` (fixture `include-forms/remote-http-404`)

### Requirement: A remote URL GitLab refuses by itself needs no lock entry
A URL GitLab refuses before it looks the host up SHALL need no lock entry, and `lock` SHALL NOT request it. The schemes `ssh` and `git` SHALL give ``Remote file `x` could not be fetched after 3 attempts because of HTTP error!``. A port over 65535, an empty host or one that does not start with a letter or a digit, and a cloud metadata address SHALL give ``Remote file could not be fetched because URL is blocked: <reason>!``.

#### Scenario: ssh URL
- **WHEN** a `remote:` include names `ssh://example.com/x.yml`
- **THEN** the GitLab view holds ``Remote file `ssh://example.com/x.yml` could not be fetched after 3 attempts because of HTTP error!``, `check` exits 1 and `lock --allow-network` makes no request (fixture `include-forms/remote-url-ssh`)

### Requirement: The waits on refused remote URLs count against GitLab's limit on fetching
GitLab waits 3 seconds on each `remote:` URL over `ssh` or `git`, one include after the other, and gives the fetching of all includes 30 seconds, or 90 with the feature flag `ci_config_fetch_timeout_override`. From the tenth such URL that GitLab reaches, or the thirtieth with the flag, in an `include:` list or a `spec:include`, the GitLab view SHALL hold only `Request timed out when fetching configuration files.` (`INC028`). A URL that follows an error GitLab raises on the spot SHALL NOT count.

#### Scenario: Nine refused URLs
- **WHEN** nine `remote:` includes name `ssh://` URLs
- **THEN** the GitLab view holds the first include's error (fixture `include-forms/remote-url-ssh-nine`)

#### Scenario: Ten refused URLs
- **WHEN** ten `remote:` includes name `ssh://` or `git://` URLs, across nested files and after a missing local file
- **THEN** the GitLab view holds `Request timed out when fetching configuration files.` and no other error (fixture `include-forms/remote-url-ssh-ten`)

#### Scenario: The tenth in a spec:include
- **WHEN** the tenth refused URL is in the `spec:include` of an included file
- **THEN** the GitLab view holds the timeout (fixture `include-forms/remote-url-ssh-ten-spec-include`)

#### Scenario: A nested list fails first
- **WHEN** a nested include list fails after four refused URLs and six more follow in the includer
- **THEN** the GitLab view holds the nested list's first error and no diagnostic names the limit (fixture `include-forms/remote-url-ssh-nested-first`, `TestRemoteFetchTimeout` in `internal/include`)

#### Scenario: The flag's limit
- **WHEN** 29 `remote:` includes name `ssh://` URLs and the flag is on
- **THEN** the GitLab view holds the first include's error, and with 30 the timeout (fixtures `include-forms/remote-url-ssh-override-twenty-nine`, `include-forms/remote-url-ssh-override-thirty`)

### Requirement: A remote URL GitLab's HTTP client raises on is a crash of GitLab
A `remote:` URL on which GitLab's HTTP client raises SHALL be reported as a crash of GitLab (`INC027`) in `pipeline` mode, and as not checked (`TOOL001`, `include.remote`) in `lint` mode. `lock` SHALL NOT request it.

#### Scenario: Space in the path
- **WHEN** a `remote:` include names `https://example.com/my build.yml`
- **THEN** the GitLab view holds `Undefined error (00000000000000000000000000)` alone, the extended view names `URI::InvalidURIError` and `check` exits 1 (fixture `include-forms/remote-url-space`)

#### Scenario: Space in the path, CI Lint
- **WHEN** the same configuration is checked with `--mode lint`
- **THEN** a `TOOL001` diagnostic names `include.remote`, the GitLab view is empty and `check` exits 2

### Requirement: integrity is checked on the locked bytes and cache has no effect
`integrity: sha256-<base64>` SHALL be compared with the SHA-256 of the locked bytes of the remote file, a mismatch failing with ``Remote file `x` failed integrity check!``. `cache:` SHALL have no effect offline and SHALL be reported as an `info` diagnostic of the extended view.

#### Scenario: Integrity mismatch
- **WHEN** a remote include's `integrity` does not match its locked bytes
- **THEN** the GitLab view holds ``Remote file `https://example.com/ci.yml` failed integrity check!`` and `check` exits 1 (fixture `include-forms/remote-integrity-mismatch`)

### Requirement: component includes need a project context
A `component:` location SHALL be a string; outside a project context (inside a remote or template file) it SHALL fail with `Unable to use components outside of a project context`.

#### Scenario: Component inside a remote file
- **WHEN** a locked remote file includes a component
- **THEN** the GitLab view holds `Unable to use components outside of a project context` (fixture `include-forms/component-in-remote`)

### Requirement: component includes read the locked resolution
A component address SHALL be resolved only by `lock`, following the code at the pin (bundled component, then catalog version, then release tag, then any ref; see bead `gct-3i4`). `check` SHALL read the entry's project, SHA, template path, version and reference; a recorded failure SHALL give the message GitLab gave, as recorded. Nested `local:` includes SHALL resolve in the component's project at its SHA.

#### Scenario: Component from the lock
- **WHEN** the entry includes `{component: $CI_SERVER_FQDN/group/comp/build@1.2}` and the lock resolves it to version `1.2.3` at a SHA
- **THEN** the component's template is included and `$[[ component.version ]]` is `1.2.3` where `spec:component` lists `version` (golden `lock-component`)

### Requirement: artifact includes are reproduced outside child pipelines
An `artifact:` include in the analysed pipeline SHALL fail with `Including configs from artifacts is only allowed when triggering child pipelines`, a certain error. Analysing a child pipeline, where `artifact:` and `job:` resolve, is out of scope.

#### Scenario: Artifact at the top level
- **WHEN** the entry includes `{artifact: gen.yml, job: build}`
- **THEN** the GitLab view holds `Including configs from artifacts is only allowed when triggering child pipelines` and `check` exits 1 (fixture `include-forms/artifact-valid-shape`)

### Requirement: Each type sets the context of its nested includes
Nested includes SHALL run in GitLab's context per type: `local` keeps the includer's; `project` uses the target project at its resolved SHA with the pipeline's variables; `component` uses its project and SHA, the pipeline's variables and its component data; `remote` and `template` reset project, SHA and variables. Every edge SHALL record the context it was evaluated in.

#### Scenario: Local include inside a project file
- **WHEN** a locked project file `group/lib:a.yml` includes `b.yml`
- **THEN** `b.yml` is read from `group/lib` at the same locked SHA, from its lock entry (fixture `include-forms/project-default-ref-nested-local`)

#### Scenario: Local include inside a template
- **WHEN** a bundled template includes `{local: x.yml}`
- **THEN** the GitLab view holds an error ending in ``Local file `x.yml` does not have project!`` (no recorded case: no template bundled at the pin has a `local:` include)

### Requirement: includes metadata covers every type
`check --format gitlab` SHALL list every included file, header include files too, in `includes` as the Lint API does: `type`, `location`, `blob`, `raw`, `extra`, `context_project`, `context_sha`, with each type's values and URLs built from the context's `server_fqdn`.

#### Scenario: Template metadata
- **WHEN** `check --format gitlab` runs on an entry including a template
- **THEN** its `includes` entry equals the recorded one, `raw` under `https://gitlab.com/gitlab-org/gitlab/-/raw/master/lib/gitlab/ci/templates/` (fixture `include-forms/template-subdirectory`)

### Requirement: An external include built from a masked variable is not checked
A remote, project or component include, or a local include of another project, any field of which was expanded from a variable the context marks `masked`, SHALL NOT be read from the lock nor requested; it SHALL be `TOOL001` (feature `include.masked-variable`) naming the include as written, and the result incomplete. So SHALL one whose request holds a masked value literally, the message naming the variable and showing the value masked.

#### Scenario: Masked value written literally
- **WHEN** `check`, `lock` and `lock --allow-network` run on `project: acme-group/proj`, `acme-group` being the value of the masked `NS`
- **THEN** each exits 2 with `TOOL001` naming `NS`, no request is sent and no entry is written for the include

#### Scenario: Nested includes of a masked project
- **WHEN** `project: Grp/$TOKEN`, `TOKEN` masked, names a file that includes a local file
- **THEN** `check` exits 2, never 1, and no request is sent for either file

### Requirement: A null byte in a location is a crash of GitLab
A location of any type but `component` that holds a null byte SHALL be reported as a crash of GitLab (`INC029`) in `pipeline` mode, and as not checked (`TOOL001`, `include.local`) in `lint` mode. GitLab checks every location of a list before it reads a file, so the crash SHALL replace the error of a missing file before it.

#### Scenario: Null byte after a missing file
- **WHEN** the entry includes `missing.yml`, then `"a\0.yml"`
- **THEN** in `pipeline` mode the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `include/null-byte-after-missing-raises`)

### Requirement: A remote file is read by the charset of its response
A remote file that is not all ASCII SHALL be read as UTF-8 when its lock entry says `UTF-8`, and converted from Latin-1 when it says `ISO-8859-1`. When it says `""`, `ASCII-8BIT` or a name Ruby does not know, it SHALL be read as UTF-8, a byte-order mark SHALL NOT be stripped, and invalid bytes SHALL give Psych's syntax error.

#### Scenario: UTF-8 text served as Latin-1
- **WHEN** a file with a job `café` is served as `iso-8859-1`
- **THEN** the job is `cafÃ©` (fixture `include-forms/remote-charset-latin1`)

#### Scenario: No charset, invalid UTF-8
- **WHEN** a file with the byte 0xE9 is served without a charset
- **THEN** the GitLab view holds `incomplete UTF-8 octet sequence` (fixture `include-forms/remote-charset-none-invalid`)

#### Scenario: No charset, byte-order mark
- **WHEN** a file of two jobs that starts with a byte-order mark is served without a charset
- **THEN** only the first job exists (fixture `include-forms/remote-charset-none-bom`)

### Requirement: A remote file whose charset is unknown or not read is not checked
A remote file SHALL be reported as not checked (`TOOL001`, `include.remote`) when it is not all ASCII and its lock entry has no `charset`, the message naming `lock --allow-network`; when it is not all ASCII and the charset is another one Ruby knows; and when the charset is not ASCII-compatible, whatever the content. Under any other charset an all-ASCII file SHALL be read as it is.

#### Scenario: Entry of an earlier version
- **WHEN** the lock entry of a file that holds `é` has no `charset`
- **THEN** `check` reports `TOOL001` and exits 2 (`TestRemoteCharset` in `internal/engine`)

#### Scenario: ASCII file
- **WHEN** an all-ASCII file is served as `windows-1252`
- **THEN** it is read as it is (fixture `include-forms/remote-charset-ascii-body`)

### Requirement: A remote file its charset makes invalid is a crash of GitLab
A remote file served as `UTF-8` that is not valid UTF-8, or as `US-ASCII` that is not all ASCII, SHALL be reported as a crash of GitLab (`INC031`) in `pipeline` mode, and as not checked (`TOOL001`, `include.remote`) in `lint` mode.

#### Scenario: Latin-1 text served as UTF-8
- **WHEN** a file with the byte 0xE9 is served as `utf-8`
- **THEN** the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `include-forms/remote-charset-utf8-invalid`)
