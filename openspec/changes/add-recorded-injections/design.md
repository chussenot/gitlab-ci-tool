# Design: recorded server-side injections

## What is known and what is not

Known, from the non-EE code at the pin: `Gitlab::Ci::Config`, `Config::Stages` and the
`ProjectConfig` sources are extension points (`prepend_mod`, `lib/gitlab/ci/config.rb:325`,
`lib/gitlab/ci/project_config/{compliance,security_policy_default}.rb`, whose `content` is nil).
Not known: how a required template or a policy is combined with the project's configuration.
No non-EE code does it and no recording shows it.

So the merge below is **the tool's defined behaviour for a recorded file**. Its equality with
GitLab EE is **not verified**.

## D1. File format

```json
{
  "schema": "gitlab-ci-tool/injections/v1",
  "injections": [
    {"kind": "required_template", "source": "Acme baseline", "merge": "under",
     "content": "scan:\n  script: [make scan]\n"}
  ]
}
```

`kind` is `required_template` or `execution_policy`; `source` is a human label; `merge` is
`over` or `under`; `content` is one YAML document. All four are required. `kind` is a label
only: both kinds combine the same way.

## D2. Merge

Injections apply in file order to the result of stage 5. Mappings merge key by key,
recursively; the project's keys keep their order, new keys come after them. Where both sides
hold a value that is not two mappings, `over` takes the injected value and `under` keeps the
project's; the other one is recorded as overridden. Sequences are replaced, never
concatenated. When an injection changes `stages`, `.pre` and `.post` are put around the list
again.

## D3. Refused content

`include`, `spec:` header, `extends` in a job and `!reference` are refused (exit 3): stages
2 to 4 have already run when stage 5b does, and expanding them in injected content would be
a guess.

## D4. Provenance

No new operation or stage: `policy-inject` and `injected` exist. An injected value has no
position; its detail names `kind: source`. A replaced value is an `override` with cause
`policy-inject`. Each injection is registered as a document of kind `injected`, so an
override can name both sides. A mapping that receives keys keeps its own derivation.

## D5. The statement

One diagnostic, `TOOL003` (info, not incomplete). Without a file, on `check`, `simulate`,
`explain --why-not` and `dump --stage injected`: the injections were not applied. With a file,
on every command that ran stage 5b: they were applied as the file says, which is not checked
against GitLab.

## Limits

Jobs of a policy in `.pipeline-policy-pre` or `.pipeline-policy-post` are still refused at
stage 8, as CE does. Variable precedence, job renaming on a name clash and `workflow:rules`
handling of policy pipelines are not modelled.
