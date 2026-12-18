---
title: gitlab-ci-tool
description: An offline, deterministic Go reimplementation of how GitLab parses, composes and validates .gitlab-ci.yml, that explains where every value comes from.
audience: everyone
---

# gitlab-ci-tool

`gitlab-ci-tool` reproduces how GitLab parses, composes and validates
`.gitlab-ci.yml`, offline and deterministically, and keeps the derivation of every
value: which include, `extends` ancestor, `!reference`, anchor or `default:` block
produced it, and what it overrode. It never runs a pipeline.

**Status:** the Phase 0 study and design are done, and slice 1 works: the binary
composes configurations made of local files (includes, `extends`, `!reference`) and
explains where every value comes from. It does not validate keywords yet, so `check`
never reports a configuration as valid. See the [command line](reference/cli.md) and the
[GitLab compatibility matrix](reference/gitlab-compatibility.md).

## How this documentation is organised

It follows [Diátaxis](https://diataxis.fr/): four sections, each answering one
kind of question.

| Section | Answers | Start with |
|---|---|---|
| [Tutorials](tutorials/index.md) | "I am new: walk me through it" | [See where every value of a job comes from](tutorials/first-provenance.md) |
| [How-to guides](how-to/index.md) | "How do I do this?" | [Find where a value comes from](how-to/find-where-a-value-comes-from.md) |
| [Reference](reference/index.md) | "What are the facts?" | [Command line](reference/cli.md) |
| [Explanation](explanation/index.md) | "Why is it like this?" | [Architecture](explanation/architecture.md) and the [Phase 0 study](explanation/research/index.md) |
