---
title: Development harness
description: The mise tasks, the pinned tools, the CI workflows, the commit types and release tags, and the repository layout.
audience: contributors
---

# Development harness

## mise tasks

Run with `mise run <task>`. Defined in [`mise.toml`](../../mise.toml).

| Task | Does | In CI |
|---|---|---|
| `check` | `commits-check`, then every gate below it, serially, in this order | `ci`, `docs` |
| `fmt-check` | Fails if a Go file is not `gofmt`-clean | `ci` |
| `fmt` | Formats the Go code | |
| `lint` | `go vet`, then `golangci-lint` ([`.golangci.yml`](../../.golangci.yml)) | `ci` |
| `lint-scripts` | `shellcheck --severity=warning` on `scripts/*.sh`, `.claude/hooks/*.sh`, the shell scripts of `tools/oracle/` and the `commit-msg` hook, then the self-tests of `tools/oracle/fetch`, of `scripts/trim.sh` ([`scripts/trim_test.sh`](../../scripts/trim_test.sh)), of `scripts/release-notes.sh` ([`scripts/release-notes_test.sh`](../../scripts/release-notes_test.sh)) and of the hook ([`scripts/commit-msg_test.sh`](../../scripts/commit-msg_test.sh)) | `ci` |
| `test` | `go test -race` on every package | `ci` |
| `build` | Builds `dist/gitlab-ci-tool`, stamped with `git describe` | `ci` |
| `install` | Builds, then with `sudo` copies the binary to `/usr/bin/gitlab-ci-tool` and writes its bash, zsh and fish [completion](cli.md#completion) scripts, each where the shell's directory under `/usr/share` exists | none |
| `check-docs` | Front matter, Diátaxis sections, `nav` against the files ([`scripts/check-docs.sh`](../../scripts/check-docs.sh)) | `docs` |
| `docs-build` | Strict MkDocs build into `site/` | `docs` |
| `compat-matrix` | Replay the compatibility cases, then regenerate the matrix in `gitlab-compatibility.md` (`tools/compatgen`) | `go` (as `compat-matrix-check`) |
| `compat-matrix-check` | Fail if regenerating the matrix would change the page | `go` |
| `diag-docs` | Regenerate [`diagnostics.md`](diagnostics.md) from the diagnostic code registry (`tools/diaggen`) | `go` (as `diag-docs-check`) |
| `diag-docs-check` | Fail if regenerating the diagnostic codes page would change it | `go` |
| `upstream-check` | Fail if a mapped Go path is missing or a `// Upstream:` header is unmapped; with `GITLAB_DIR` set to a checkout at the pin, also check the upstream files and the entry-class inventory (`tools/upstream`, [§ below](#upstream-map)) | `go` (no checkout); `oracle-recheck` (with one) |
| `openspec-check` | `openspec validate --all --strict`: every spec of `openspec/specs/` and every open change; a requirement over 500 characters fails, archived changes are not checked | `go` |
| `bench` | Baseline benchmarks of `internal/bench` (`engine.Run` end to end, each stage), five runs each, with `-benchmem`; results in [testing §7](../explanation/testing.md#7-performance) | |
| `bench-budgets` | Fails when a workload of `internal/bench` passes its time or allocation [budget](../explanation/testing.md#71-budgets); not in `check`, where the load of the machine would decide | `bench` (nightly) |
| `bench-overhead` | `engine.Run` benchmarks with and without derivations (`-tags provstub`, a build that is wrong on purpose and exists only for this) | `bench` (nightly) |
| `difffuzz` | The differential fuzzer (`tools/difffuzz`): `mise run difffuzz -- -seed 1 -count 5000`. Needs the oracle; [how to run it and read a run](../how-to/record-compatibility-fixtures.md#fuzz-the-tool-against-the-oracle) | `difffuzz` (nightly) |
| `corpus` | Fetches the sources [`testdata/corpus/sources.json`](../../testdata/corpus/sources.json) pins into the user cache directory (`-- -cache DIR` to change it), builds, and runs `check` twice on each entry file (`tools/corpus`): fails on a crash, an internal error, two different answers, a fetch that fails, or a verdict or first error code other than the manifest records (`-- -update` rewrites them). Needs the network; not in `check` ([testing §3](../explanation/testing.md#3-where-cases-come-from)) | `corpus` (nightly) |
| `docs-serve` | Local preview with live reload | |
| `trim` | Prints what would free disk; `-- --apply` removes it ([Cloud session limits](#cloud-session-limits), [`scripts/trim.sh`](../../scripts/trim.sh)) | |
| `commits-check` | `cog check` on the commits since `origin/main`, merge commits aside; in a clone without `origin/main` it says it was skipped and passes. The first step of `check` | `ci` (pull requests, the pull request's commits) |

## Pinned tools

The versions are in [`mise.toml`](../../mise.toml); the download URL and sha256 of
each, per platform, in [`mise.lock`](../../mise.lock). OpenSpec's npm dependency
tree is locked under `.mise/locks/`.

| Tool | Used for |
|---|---|
| Go | The language |
| golangci-lint | The `lint` task |
| Node | OpenSpec, and the Ponytail plugin's hooks |
| OpenSpec (`openspec`) | Specifications: `openspec/specs/`, `openspec/changes/` |
| beads (`bd`) | Work items: `.beads/` |
| pact | Multi-agent coordination: leases, messages, audit; its protocol is in `AGENTS.md` |
| recount | Audit: joins `.pact/events.jsonl` to agent session transcripts |
| Cocogitto (`cog`) | Conventional-commit check, version bump, `CHANGELOG.md` |
| shellcheck | The `lint-scripts` task |
| uv | Runs MkDocs with the pinned `mkdocs-material` (`MKDOCS_MATERIAL`) |

Pinned outside `mise.toml`: mise itself (`MISE_VERSION` in
[`.claude/hooks/session-start.sh`](../../.claude/hooks/session-start.sh) and in each
workflow), and the Ponytail plugin (its marketplace tag in
[`.claude/settings.json`](../../.claude/settings.json) and in the session hook).

## CI workflows

| Workflow | Runs on | Jobs |
|---|---|---|
| [`ci.yml`](../../.github/workflows/ci.yml) | pull requests, pushes to `main` | `go`: fmt-check, lint, test, the generated-page, upstream-map and OpenSpec checks, build, smoke test, binary as an artifact. `scripts`: shellcheck. `commits`: `cog check` on the pull request's commits |
| [`docs.yml`](../../.github/workflows/docs.yml) | pull requests, pushes to `main` | `build`: check-docs, strict build. `deploy`: GitHub Pages, from `main` only |
| [`oracle-test.yml`](../../.github/workflows/oracle-test.yml) | pull requests touching `tools/oracle/` or `testdata/compat/keywords/`, by hand | `test`: `tier2_test.rb`, `txtar_test.rb`, `minispec_test.rb`, `drift_test.rb` and `context_test.rb` of `tools/oracle/test/`, in the pinned Ruby 3.3 image. No GitLab container, so the test of `context_test.rb` that needs a checkout is skipped |
| [`oracle-recheck.yml`](../../.github/workflows/oracle-recheck.yml) | weekly, by hand | `record-check`, on each pinned Ruby in the oracle image: `bundle_test.rb`, `runner_test.rb`, `record --check`, and `context_test.rb` with Ruby's default json and with the bundle's (a skip fails it). On Ruby 3.3 also `upstream-check` and the spec miner |
| [`bench.yml`](../../.github/workflows/bench.yml) | nightly, by hand | `budgets`: `bench-budgets`, then `bench-overhead`, whose numbers are kept 90 days as the artifact `bench` |
| [`corpus.yml`](../../.github/workflows/corpus.yml) | nightly, by hand | `corpus`: the `corpus` task, then `BenchmarkMonorepo` on the fetched GitLab configuration; both outputs are the artifact `corpus`, kept 90 days. Not on a pull request: it fetches from third-party hosts. The sources are kept in the Actions cache ([below](#what-the-workflows-fetch-from-gitlabcom)) |
| [`oracle-drift.yml`](../../.github/workflows/oracle-drift.yml) | weekly, by hand (input `ref`) | `drift`: the steps of `tools/oracle/drift` against the candidate tag, in oracle images built at the pin and at the candidate. Summary as job summary, results as the artifact `drift`. Read-only; no pull request |
| [`difffuzz.yml`](../../.github/workflows/difffuzz.yml) | nightly, by hand | `difffuzz`: the differential fuzzer for 30 minutes on Ruby 3.3.14 in the oracle image, the run number as the seed. The findings are the `difffuzz-findings` artifact; an unknown divergence fails the job. It pushes nothing and opens no issue |
| [`release.yml`](../../.github/workflows/release.yml) | tags `vX.Y.Z` and `vX.Y.Z-*` | `verify`: tag on `main`, changelog section exists. `build`: six targets, archives, `SHA256SUMS`. `publish`: provenance attestation (public repositories), GitHub release |

### What the workflows fetch from gitlab.com

gitlab.com refuses many anonymous git requests for `gitlab-org/gitlab` ("unable to handle this
request due to load"), so the workflows ask rarely and try again:

- `oracle-recheck.yml`, `oracle-drift.yml` and `difffuzz.yml` take the GitLab checkout from
  [`.github/actions/oracle-checkout`](../../.github/actions/oracle-checkout/action.yml): the
  Actions cache, else `tools/oracle/fetch`. It is fetched again after a re-pin, after a change to
  the directories or files the recorder reads, or once GitHub drops an entry unused for 7 days.
- `corpus.yml` caches the sources of the last run that passed; `tools/corpus` fetches a commit
  only when it lacks it.
- `tools/oracle/fetch`, `tools/oracle/drift` (the tag list) and `tools/corpus` try a git request
  five times over about ten minutes. A refusal of all five fails the job: start it again later.

Actions are pinned to commit SHAs; Dependabot ([`.github/dependabot.yml`](../../.github/dependabot.yml))
proposes updates weekly.

## Commit types

Commits follow [Conventional Commits](https://www.conventionalcommits.org/):
`type(scope): description`. CI rejects a pull request containing a commit that
Cocogitto cannot parse.

A message is checked when the commit is made, where fixing it is free: the `commit-msg`
hook ([`.beads/hooks/commit-msg`](../../.beads/hooks/commit-msg), beside the hooks `bd`
installs) runs `cog verify` and refuses what CI would refuse. Merge commits pass, as in
CI. Where `cog` is not on `PATH`, or cannot run, the hook says so and lets the commit
through: `cog` stops where no git config file gives `user.name`, and an identity given by
the environment alone (`GIT_AUTHOR_NAME`) is such a case. A message that is already pushed
can only be fixed by rewriting the branch.

A revert is `revert: <subject of the reverted commit>`. Git's default message,
`Revert "..."`, is not a conventional commit, so never `git revert --no-edit`: run
`git revert --no-commit <sha>`, then `git commit -m "revert: ..."`.

| Type | For | Bumps | Changelog section |
|---|---|---|---|
| `feat` | A user-visible capability | minor | Features |
| `fix` | A bug fix | patch | Bug Fixes |
| `perf` | A performance improvement | none | Performance Improvements |
| `refactor` | Code change without behaviour change | none | Refactoring |
| `test` | Tests only | none | Tests |
| `docs` | Documentation only | none | Documentation |
| `build` | Build system, toolchain, dependencies | none | Build system |
| `ci` | Workflows | none | Continuous Integration |
| `chore` | Anything else, including `chore(version)` from `cog bump` | none | Miscellaneous Chores |
| `style` | Formatting only | none | Style |
| `revert` | Reverting a commit | none | Revert |

A `!` after the type (`feat!:`) or a `BREAKING CHANGE:` footer bumps the major
version; before 1.0.0, Cocogitto bumps the minor version instead.

## Release tags and artifacts

| Item | Format |
|---|---|
| Tag | `vX.Y.Z`, or `vX.Y.Z-<pre>` for a pre-release (`tag_prefix` in [`cog.toml`](../../cog.toml)) |
| Archive | `gitlab-ci-tool_X.Y.Z_<os>_<arch>.tar.gz`; `.zip` for Windows |
| Targets | `linux`, `darwin`, `windows` × `amd64`, `arm64` |
| Checksums | `SHA256SUMS`, one line per archive |
| Notes | The tag's section of [`CHANGELOG.md`](../../CHANGELOG.md) |

## Upstream map

Code that ports GitLab logic is traceable to the GitLab files it reproduces
([architecture.md §10](../explanation/architecture.md#10-upstream-traceability)).

- `gitlab-pin.yaml` holds the pinned GitLab commit, in one place; `tools/upstream` reads its `commit`.
- `docs/upstream-map.yaml` maps a Go file, or a package directory, to
  GitLab files, each with an optional `lines: FROM-TO` and a note. It is a strict subset of
  YAML, parsed by `tools/upstream` itself; the format is documented at the top of the file.
- **Convention:** a non-test Go file under `internal/` that ports GitLab logic starts, before
  the `package` clause, with one `// Upstream: <gitlab path>` line per GitLab file (a
  `:FROM-TO` suffix is allowed). The test in `tools/upstream` fails when such a path is not
  listed for that file, or for a directory containing it, in the map.
- A path `gem:<name>-<version>/<path in the gem>` names a file of a gem GitLab depends on
  (the `json_schemer` port); with a checkout, the check verifies that GitLab's `Gemfile.lock`
  pins that version. A mapped file that is not Go (a vendored schema) is a verbatim copy; with
  a checkout, the check compares its bytes with the upstream file.

| Command | Does |
|---|---|
| `mise run upstream-check` | Checks that every mapped Go path exists, no `// Upstream:` header is unmapped, and every line of `tools/upstream/unsupported-entries.txt` (an entry class the tool does not port, with its reason) is not also mapped. When `GITLAB_DIR` is set and is a directory, it runs `check --gitlab "$GITLAB_DIR"` (the row below); otherwise upstream files and the entry-class inventory are not checked, and the output says so. The pull request CI job has no checkout; the weekly `.github/workflows/oracle-recheck.yml` runs the task against the checkout of the oracle image. |
| `mise run oracle-check` | Slow, not part of `check`. Builds the oracle container (`tools/oracle/Dockerfile`) and, once per pinned Ruby, runs `tools/oracle/test/bundle_test.rb` (every library the recorder loads that GitLab's `Gemfile.lock` pins is at GitLab's version), `tools/oracle/test/runner_test.rb` (which Ruby errors the recorder takes for a crash of GitLab) and `oracle record --check testdata/compat`: fails, naming the case and field, when a committed recording differs from what GitLab's code answers now. Needs docker; runs weekly as `.github/workflows/oracle-recheck.yml`, which also fails when `tools/oracle/mine --no-record` changes a case of `testdata/compat/keywords/`. |
| `mise run drift -- <step> --ref vX.Y.Z-ee` | What a candidate GitLab would change against the pin (`tools/oracle/drift`; steps `prepare`, `record`, `cases`, `upstream`, `flags`, `messages`, `calibration`, `summary`, `all`; results in `dist/drift/`). `upstream`, `flags` and `messages` need only two checkouts and Ruby; `record` needs the oracle's gems or `--image`; for `all`, `prepare` and `record` run `ruby tools/oracle/drift` under a Ruby of the pin (`mise run` does not choose it). Not part of `check`: [Move the GitLab pin](../how-to/move-the-gitlab-pin.md). |
| `mise run oracle-tier2-test` | The oracle's Ruby unit tests (`tools/oracle/test/`): the tier-2 comparison on fake API responses, the case archive, the spec miner, the context of a `dry_run` case and the drift comparisons on made-up trees. No Docker, no GitLab checkout; needs Ruby 3.3 or later; not part of `check` because Ruby is not a pinned tool. On a pull request touching `tools/oracle/` or `testdata/compat/keywords/`, `.github/workflows/oracle-test.yml` runs them, where the context test that needs a checkout is skipped; `oracle-recheck.yml` runs `context_test.rb` again in the oracle image, where a skip fails. The tier-2 run itself, `tools/oracle/tier2 run`, boots the pinned GitLab EE container, lints every case through the CI Lint API and fails on an unexplained difference with tier 1; it needs docker and runs weekly as `.github/workflows/oracle-tier2.yml`. |
| `mise run pr-artifact -- <pr>` | Publishes the status report (per-slice plan progress, open work, compatibility replay by area) to the pull request's Artifacts tab; the same name updates the artifact, so run it after each push. Needs `gh` with write access to the pull request. |
| `go run ./tools/upstream check --gitlab DIR` | Also checks that the checkout is at the pin, every mapped upstream file exists, every line range fits and every entry class file of the pin (`lib/gitlab/ci/config/entry/`, and the names of EE's) is mapped or listed in `unsupported-entries.txt`. |
| `go run ./tools/upstream diff --trees OLDDIR NEWDIR` | The mapped upstream files that differ between two source trees (`changed`, `removed`, `added`, or `absent` from both), without git: step 3 of the drift run. |
| `go run ./tools/upstream diff --gitlab DIR OLD NEW` | Lists the mapped upstream files that changed between two commits (`git diff --name-only`): the review checklist of a re-pin. |

## Architecture test

`internal/archtest` encodes the layer table of architecture.md §4.1 once, and runs in
`mise run test`. It fails when a package under `internal/` imports a higher layer, is missing
from the table, or, outside `source` and `cli`, imports `os`, `os/exec`, `net` or `net/*` in a
non-test file. A new package is added to the table in the same commit that creates it.

The same package checks that every file of `.github/workflows/` is valid YAML with `jobs`: GitHub
never runs a workflow it cannot parse, and says so only on its own pages. It does not check
the workflow syntax itself.

## Cloud session limits

- **Disk.** The allowance is about 70 GB; `df` shows a larger disk, and `Avail` near 0
  is the signal. A full disk shows as `no space left on device` in `mise run check`
  and can stop the GitLab container's database. The Go build cache once reached 31 GB
  with one copy of every package per worktree, and the container takes 17 GB. What
  keeps it bounded:
  - `mise.toml` adds `-trimpath` to `GOFLAGS`, so worktrees share cache entries (a
    second worktree added 155 MB without it, nothing measurable with it). A `go` run
    outside mise does not get the flag.
  - The session hook, at every start, resume and compact, removes cache entries unused
    for 120 minutes and reports the free space.
  - In a long session, run `mise run trim` after a landing: it prints what it would
    remove, and `mise run trim -- --apply` removes it. Besides the same cache entries,
    it removes a git worktree only if its branch is merged into the shared branch (the
    main checkout's, or `--branch NAME`), `git status` there is clean, it is not locked,
    not the main checkout or the current worktree, and nothing in it or its git metadata
    changed for 6 hours (`--hours N`). Ignored files of a removed worktree go with it;
    branches are kept.

  Only the cache's entries, in its two-hex-digit directories, are removed: the fuzz
  corpus (`fuzz/`) and any other file there are left alone. By hand, safe while builds
  run: `find "$(go env GOCACHE)"/[0-9a-f][0-9a-f] -type f -mmin +120 -delete`. Never `go clean -cache` while
  anything builds.
- **Restart.** The machine can restart in the middle of a session. The checkout,
  worktrees, scratch directory, caches and subagents survive. Running commands stop,
  and the `gct-tier2` container stays exited: run `docker start gct-tier2` (healthy
  after about 3 minutes, API token and data kept), then rerun what was cut.

## Repository layout

| Path | Contains |
|---|---|
| `cmd/gitlab-ci-tool/` | The binary's entry point |
| `docs/` | This documentation, in four Diátaxis sections |
| `examples/` | Six small projects that use every command; `internal/cli/tutorial_test.go` runs the commands of their `README.md` |
| `openspec/` | Specifications (`specs/`) and changes in progress (`changes/`) |
| `.beads/` | Issue tracker configuration and its committed export, `issues.jsonl` |
| `.pact/` | pact's event and message logs (committed) and its runtime state (ignored) |
| `.claude/` | Claude Code settings, the session hook, agents and skills |
| `.agents/skills/` | Agent skills shared by Claude Code and Codex (beads, OpenSpec) |
| `.codex/` | Codex hooks and configuration written by `bd init` |
| `tools/` | Phase 0 experiments (the Ruby oracle spike, the YAML divergence experiment), `tools/upstream`, the upstream map check, and the generators of reference pages (`tools/compatgen`, `tools/diaggen`) |
| `gitlab-pin.yaml` | The pinned GitLab commit |
| `scripts/` | The docs gate, the MkDocs hooks, the release-notes extractor |
| `AGENTS.md`, `CLAUDE.md` | Agent instructions; the beads and pact blocks are tool-managed |
