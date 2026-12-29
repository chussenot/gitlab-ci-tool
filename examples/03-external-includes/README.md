---
title: "Example: external includes and the lockfile"
description: A template, a project and a remote include read offline from a committed lockfile, and an include that is not locked.
audience: users
---

# Example: external includes and the lockfile

A `template`, a `project` and a `remote` include, read from a committed lockfile without the network.
The walk through it is in
[step 8 of the tour](../../docs/tutorials/command-tour.md#8-how-do-i-read-includes-from-elsewhere-lock).

| File | Contains |
|---|---|
| `.gitlab-ci.yml` | The three includes, all locked |
| `new-include.yml` | The same configuration and one more include, which is not locked |
| `.gitlab-ci-tool.lock` | What each include resolved to |
| `.gitlab-ci-tool/store/` | The content of each include |

The project `acme/ci-templates` and the host `ci.example.com` do not exist. The lockfile was written
from made-up answers, so the content of the store is the only copy.

In order, from this directory:

```console
$ gitlab-ci-tool check new-include.yml               # not checked: lint.yml is not locked
$ echo $?
2
$ gitlab-ci-tool lock new-include.yml                # without the network, lock cannot add it
$ echo $?
2
$ gitlab-ci-tool lock                                # .gitlab-ci.yml: every include is locked
$ gitlab-ci-tool includes                            # the includes, read from the lockfile
$ gitlab-ci-tool check --locked                      # valid; the form to use in CI
$ gitlab-ci-tool explain deploy-production.image     # a value from the other project
```

`lock` tells what is missing and leaves the lockfile as it is:

```console
$ gitlab-ci-tool lock new-include.yml
new-include.yml:3:5: error SRC012: remote https://ci.example.com/lint.yml: not locked, and the network is disabled: run gitlab-ci-tool lock --allow-network (include chain: new-include.yml → https://ci.example.com/lint.yml)
.gitlab-ci-tool.lock: not written: 1 requests could not be resolved; the existing entries and store objects are kept
```

In your own project, `gitlab-ci-tool lock --allow-network` fetches what is missing. It is the only
command that uses the network: [Lock external includes](../../docs/how-to/lock-external-includes.md).
