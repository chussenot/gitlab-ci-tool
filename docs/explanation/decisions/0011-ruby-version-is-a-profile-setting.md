---
title: "ADR-0011: The Ruby version is a profile setting, 3.3.14 by default"
description: "The tool reproduces the Ruby the released GitLab image runs, and can be told to reproduce the other supported one."
audience: contributors
---

# ADR-0011: The Ruby version is a profile setting, 3.3.14 by default

- Status: accepted
- Date: 2026-12-18

## Context

[ADR-0007](0007-pin-upstream-gitlab-version.md) pins one GitLab version, 19.7.0. It
recorded one Ruby, 3.4.13, taken from the first entry of GitLab's `.tool-versions`. That
file lists two: `ruby 3.4.13 3.3.14`. GitLab supports both at this version.

The first tier-2 calibration ([ADR-0008](0008-oracle-strategy.md)) compared all 1,471
recorded cases with the released `gitlab/gitlab-ee:19.7.0-ee.0` image. The image runs Ruby
3.3.14 with Psych 5.1.2; tier 1 recorded with Ruby 3.4.13 and Psych 5.2.2. The answers
differ where Ruby itself changed:

- `Hash#inspect` in error messages: `{"b"=>"c"}` on 3.3, `{"b" => "c"}` on 3.4.
- YAML scalar handling in Psych: how `Y` is quoted when dumped, and a `0x` integer with
  underscores, which the older Psych rejects as invalid YAML.

So "what GitLab 19.7.0 answers" is not one answer. It depends on the Ruby the instance
runs, as it already depends on instance settings.

## Decision

1. **The Ruby version is part of the profile**, next to the instance settings in
   `internal/gitlabversion`. It takes the values GitLab's `.tool-versions` lists at the
   pin: `3.3.14` and `3.4.13`.
2. **The default is 3.3.14**, the Ruby of the released omnibus image. It is the target a
   self-managed instance runs and the only one tier 2 can verify.
3. **`gitlab-pin.yaml` names both**: the default first, then the other supported version.
   A re-pin re-reads `.tool-versions`.
4. **Tier 1 records the default with Ruby 3.3.14.** A case whose answer differs under
   3.4.13 carries a second recorded answer for it; a case that does not differ carries one.
   The oracle refuses a Ruby that is not one of the two.
5. **Every Go port whose behaviour depends on the Ruby version reads it from the
   profile**: today `internal/rubycompat/inspect`, the YAML scalar rules in
   `internal/yamlx`, and number parsing in `internal/entry`. A port with one behaviour
   under both versions does not take the parameter.
6. **The tier-2 rule `ruby-version` is removed** once tier 1 records with 3.3.14: the
   differences it explains no longer exist.

## Consequences

- The default answer matches the released image, and tier 2 checks it with no explained
  difference for Ruby.
- The 3.4.13 answers are checked by tier 1 only. Which Ruby gitlab.com runs is unknown
  until tier 3; if it is 3.4.13, tier 3 becomes the check for that profile.
- Two code paths exist wherever Ruby changed behaviour. Each is small and named after the
  Ruby change it reproduces; the list in point 5 is expected to grow slowly.
- The corpus is re-recorded once, and the oracle environment needs both Rubies.

## Alternatives considered

- **Re-pin to 3.3.14 only.** Smaller, but it drops behaviour GitLab supports at this
  version and would be redone when the image moves to 3.4.
- **Keep 3.4.13** and list the differences from the image as known. Rejected: the default
  answer would differ from the only GitLab the project can run.
