---
title: Command line
description: The commands gitlab-ci-tool accepts, their flags, output formats and exit codes, and how the binary reports its version.
audience: users
---

# Command line

`gitlab-ci-tool` composes a GitLab CI configuration made of local files and explains
where every value comes from. It never runs a pipeline and never uses the network.
This slice does not validate keywords: `check` says so and never exits 0.
The design is in [Architecture §7](../explanation/architecture.md#7-command-line).

## Commands

| Command | Effect |
|---|---|
| `check [FILE]` | Print the GitLab view, then the extended view, of the diagnostics. Always says keyword validation is not implemented; exits 1, 2 or 3, never 0 |
| `dump [FILE]` | Print the configuration after `--stage loaded\|included\|extended\|referenced\|merged` (default `merged`, GitLab's `merged_yaml`); `--provenance` annotates every value. A later stage (`injected`, `composed`, `normalized`) is not implemented: exit 3 |
| `includes [FILE]` | Print the include graph in GitLab's processing order: `--format tree` (default), `dot` or `json`. Includes that were not followed show their reason |
| `explain PATH [FILE]` | Explain one value of the merged configuration: `build.image`, `build.script[1]` (also GitLab's `jobs:build:image` and the JSON Pointer `/build/image`). A path that does not exist exits 3 and names the nearest one |
| `trace --job NAME [FILE]` | Show every key of a job with its value, position and derivation |
| `where-used LOCATION [FILE]` | Show what a source file (`templates/base.yml`), or one line of it (`templates/base.yml:2`), contributes to: the values it is the `origin` of, those that came `via` it and those it left `shadowed` |
| `version`, `--version`, `-v` | Print `gitlab-ci-tool <version>` and, on a second line, the pinned GitLab version, edition and commit |
| `help`, `--help`, `-h` | Print the usage to standard output, exit 0 |
| `diff`, `lock`, `simulate` | Not implemented in this slice: an error and exit 3 |

## Flags

The configuration commands (`check`, `dump`, `includes`, `explain`, `trace`,
`where-used`) share these flags, which may come before or after the arguments.

| Flag | Meaning |
|---|---|
| `FILE`, `-f FILE`, `--file FILE` | Entry file, relative to the repository root (default `.gitlab-ci.yml`) |
| `-C DIR` | Repository root: local includes resolve from it (default the current directory) |
| `--mode pipeline\|lint` | The GitLab entry point to reproduce (default `pipeline`); in `lint` mode error messages have no `` `.gitlab-ci.yml`: `` prefix |
| `--format` | `text` (default) or `json`. `includes` takes `tree` (the default, also spelled `text`), `dot` and `json`; `dump` takes `yaml` for `text`. `check` also takes `gitlab`, the CI Lint JSON (below) |
| `--setting NAME=VALUE` | Override an application setting: `max_yaml_size_bytes`, `max_yaml_depth`, `ci_max_includes`, `ci_max_total_yaml_size_bytes`, `ci_max_caches_per_job`. `ruby=VERSION` picks the Ruby GitLab runs on, one of `gitlab-pin.yaml` `ruby`: `3.3.14` (the default, as the omnibus image) or `3.4.13`. It changes how hashes are printed in messages (`{"a"=>1}` or `{"a" => 1}`), YAML parsing (Psych 5.1.2 raises on `0x_`; `Float()` refuses `1.`) and `merged_yaml` quoting (Psych 5.2.2 quotes `Y` and `N`); see [ADR-0011](../explanation/decisions/0011-ruby-version-is-a-profile-setting.md). Any other version is a usage error |
| `--feature-flag NAME=BOOL` | Override a GitLab feature flag of the pinned profile |

Standard output carries only the result. In text mode the diagnostics of every command
but `check` go to standard error. JSON output is one object with `"schema":
"gitlab-ci-tool/v1"`, the `command`, its `data` and the `diagnostics` of both views, in a
fixed key order. The same files and arguments always give the same bytes.

The shape of every JSON output, and the fields of each command's `data`, are in
[Output formats](output-formats.md). A worked run of each command is in the
[first tutorial](../tutorials/first-provenance.md).

## check --format gitlab

`check --format gitlab` prints one line of JSON in the shape of the answer of GitLab's
CI Lint API (`POST /projects/:id/ci/lint`), with no envelope and nothing on standard
error, so that a script written against the API can read it. The exit code is the one
`check` gives in any other format.

| Key | Value |
|---|---|
| `valid` | `true` only when `check` exits 0 |
| `errors` | The errors of the GitLab view, in order |
| `warnings` | The warnings of the GitLab view, in order, at most 25 (GitLab's `Warnings::MAX_LIMIT`) |
| `merged_yaml` | GitLab's `merged_yaml`, byte for byte as `dump` prints it; `null` when GitLab's `Config` fails (a YAML or include error) |
| `includes` | One object per include, keys `type`, `location`, `blob`, `raw`, `extra`, `context_project`, `context_sha`; `null` when `merged_yaml` is. `blob`, `raw`, `context_project` and `context_sha` name the GitLab instance, project and commit, which the tool does not know: they are always `null` |
| `not_checked` | Only when `check` exits 2: one string per `TOOL` diagnostic (an unsupported feature), in order. `valid` is then `false` even when `errors` is empty |

The API's `jobs` key (`include_jobs`) is not printed. The API reads the content as
CI Lint does, which is `--mode lint`: in the default `pipeline` mode an error of the
include or YAML stages carries the `` `.gitlab-ci.yml`: `` prefix that the API's never
does.

```console
$ gitlab-ci-tool check --format gitlab --mode lint
{"valid":false,"errors":["jobs:a when should be one of: on_success, on_failure, always, manual, delayed"],"warnings":[],"merged_yaml":"---\na:\n  script:\n  - echo\n  when: bogus\n","includes":[]}
```

## Exit codes

| Code | Meaning |
|---|---|
| 0 | No error, and the analysis was complete. Never returned by `check` in this slice |
| 1 | The GitLab view holds a certain error |
| 2 | No certain error, but the result is incomplete (an unsupported include, an unreadable source, an error after one), or, for `check`, keywords are not validated |
| 3 | Usage error (the usage is printed on standard error), a missing entry file, a path or job that does not exist, a command or format not implemented in this slice, or an internal error |

`dump --stage merged` prints nothing when the GitLab view holds an error: GitLab has no
merged configuration then.

## Version

The version printed is, in order of preference:

1. the version set at link time: the release tag for a release binary, the output of
   `git describe --tags --always --dirty` for `mise run build`;
2. the module version recorded by
   `go install github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@vX.Y.Z`;
3. `dev`, for a plain `go build` or `go run`.

The second line names the GitLab release the tool reproduces
([ADR-0007](../explanation/decisions/0007-pin-upstream-gitlab-version.md)), read from
`gitlab-pin.yaml` at build time:

```console
$ gitlab-ci-tool version
gitlab-ci-tool v0.1.0
gitlab 19.7.0-ee (e550935b1397)
```
