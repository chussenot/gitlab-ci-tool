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

**Status:** the Phase 0 study and design are done, and the development harness is
in place. The tool itself is not implemented yet; the binary only reports its
version, and makes no compatibility claim.

## How this documentation is organised

It follows [Diátaxis](https://diataxis.fr/): four sections, each answering one
kind of question.

| Section | Answers | Start with |
|---|---|---|
| [Tutorials](tutorials/index.md) | "I am new: walk me through it" | Nothing yet: the first tutorial comes with the first command |
| [How-to guides](how-to/index.md) | "How do I do this?" | [Set up a development environment](how-to/development.md) |
| [Reference](reference/index.md) | "What are the facts?" | [GitLab compatibility](reference/gitlab-compatibility.md) |
| [Explanation](explanation/index.md) | "Why is it like this?" | [Architecture](explanation/architecture.md) and the [Phase 0 study](explanation/research/index.md) |
