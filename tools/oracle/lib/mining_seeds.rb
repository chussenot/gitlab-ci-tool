# frozen_string_literal: true

# Hand-written floor for the mined set: one valid and one invalid configuration per core
# feature id, so a feature keeps both kinds of case whatever the specs of a given pin hold.
# Inputs only; the answer comes from the oracle like every other case. The cases say
# `source: corpus:tools/oracle/lib/mining_seeds.rb` (Mining::SEED_SOURCE): edit them here.
module MiningSeeds
  J = "job:\n  script: echo\n"

  # [feature ids, description, configuration]
  ALL = [
    [%w[root], 'A configuration with one job is valid.', J],
    [%w[root], 'A configuration with no job is an error.', "variables:\n  A: b\n"],
    [%w[job], 'A job with a script is valid.', J],
    [%w[job], 'A job with neither script nor trigger is an error.', "job:\n  image: ruby\n"],
    [%w[hidden-job], 'A hidden job is not a job and may hold a partial configuration.', ".h:\n  image: ruby\n#{J}"],
    [%w[hidden-job], 'A hidden job must be a hash.', ".h: 5\n#{J}"],
    [%w[stages], 'Stages as a list of names is valid.', "stages: [a, b]\njob:\n  script: echo\n  stage: a\n"],
    [%w[stages], 'Stages must be an array of strings.', "stages: a\n#{J}"],
    [%w[stage], 'A job in a declared stage is valid.', "job:\n  script: echo\n  stage: test\n"],
    [%w[stage], 'A job stage must be a string.', "job:\n  script: echo\n  stage: [x]\n"],
    [%w[workflow], 'workflow:rules with an if clause is valid.', "workflow:\n  rules:\n    - if: $CI\n#{J}"],
    [%w[workflow], 'workflow must be a hash.', "workflow: x\n#{J}"],
    [%w[variables], 'Global variables as a hash of scalars are valid.', "variables:\n  A: b\n#{J}"],
    [%w[variables], 'variables must be a hash.', "variables: x\n#{J}"],
    [%w[image], 'An image name is valid.', "image: ruby:3\n#{J}"],
    [%w[image], 'An image must be a string or a hash.', "image: 5\n#{J}"],
    [%w[services], 'A list of service names is valid.', "services: [redis]\n#{J}"],
    [%w[services], 'services must be an array.', "services: 5\n#{J}"],
    [%w[cache], 'A cache with paths is valid.', "job:\n  script: echo\n  cache:\n    paths: [a]\n"],
    [%w[cache], 'A cache must be a hash or an array.', "job:\n  script: echo\n  cache: x\n"],
    [%w[artifacts], 'Artifacts with paths are valid.', "job:\n  script: echo\n  artifacts:\n    paths: [a]\n"],
    [%w[artifacts], 'artifacts must be a hash.', "job:\n  script: echo\n  artifacts: x\n"],
    [%w[environment], 'An environment name is valid.', "job:\n  script: echo\n  environment: production\n"],
    [%w[environment], 'An environment must be a string or a hash.', "job:\n  script: echo\n  environment: [a]\n"],
    [%w[default default.inheritance], 'default: sets an image for every job.', "default:\n  image: ruby\n#{J}"],
    [%w[default default.inheritance], 'default must be a hash.', "default: x\n#{J}"],
    [%w[script], 'script as a string is valid.', J],
    [%w[script], 'script must be a string or an array.', "job:\n  script: 5\n"],
    [%w[tags], 'tags as an array are valid.', "job:\n  script: echo\n  tags: [docker]\n"],
    [%w[tags], 'tags must be an array of strings.', "job:\n  script: echo\n  tags: 5\n"],
    [%w[timeout], 'A duration timeout is valid.', "job:\n  script: echo\n  timeout: 1h\n"],
    [%w[timeout], 'A timeout that is not a duration is an error.', "job:\n  script: echo\n  timeout: abc\n"],
    [%w[retry], 'retry as a number is valid.', "job:\n  script: echo\n  retry: 2\n"],
    [%w[retry], 'retry above the maximum is an error.', "job:\n  script: echo\n  retry: 5\n"],
    [%w[interruptible], 'interruptible: true is valid.', "job:\n  script: echo\n  interruptible: true\n"],
    [%w[interruptible], 'interruptible must be a boolean.', "job:\n  script: echo\n  interruptible: maybe\n"],
    [%w[when], 'when: manual is valid.', "job:\n  script: echo\n  when: manual\n"],
    [%w[when], 'An unknown when value is an error.', "job:\n  script: echo\n  when: sometimes\n"],
    [%w[allow-failure], 'allow_failure: true is valid.', "job:\n  script: echo\n  allow_failure: true\n"],
    [%w[allow-failure], 'allow_failure must be a boolean or a hash.', "job:\n  script: echo\n  allow_failure: x\n"],
    [%w[needs], 'needs naming an earlier job is valid.',
     "stages: [a, b]\nbuild:\n  script: echo\n  stage: a\ntest:\n  script: echo\n  stage: b\n  needs: [build]\n"],
    [%w[needs], 'needs must be an array.', "job:\n  script: echo\n  needs: 5\n"],
    [%w[rules], 'rules with an if clause are valid.', "job:\n  script: echo\n  rules:\n    - if: $A\n"],
    [%w[rules], 'rules must be an array.', "job:\n  script: echo\n  rules: x\n"],
    [%w[only-except], 'only with a list of refs is valid.', "job:\n  script: echo\n  only: [main]\n"],
    [%w[only-except], 'only must be an array or a hash.', "job:\n  script: echo\n  only: 5\n"],
    [%w[inherit], 'inherit:default: false is valid.', "default:\n  image: ruby\njob:\n  script: echo\n  inherit:\n    default: false\n"],
    [%w[inherit], 'inherit must be a hash.', "job:\n  script: echo\n  inherit: x\n"]
  ].freeze
end
