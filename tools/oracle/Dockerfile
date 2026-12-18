# The tier-1 oracle as a container: one Ruby of gitlab-pin.yaml `ruby` (the default,
# 3.3.14, unless RUBY_VERSION says otherwise), the GitLab checkout at the pinned
# commit, and GitLab's locked gems. Build from the repository root, one image per Ruby:
#
#   docker build -f tools/oracle/Dockerfile -t gitlab-ci-tool-oracle .
#   docker build -f tools/oracle/Dockerfile --build-arg RUBY_VERSION=3.4.13 -t gitlab-ci-tool-oracle:ruby-3.4.13 .
#   docker run --rm -v "$PWD:/work" gitlab-ci-tool-oracle record testdata/compat
#
# An image records and checks its own Ruby's answers only: record the default Ruby's
# first. Keep RUBY_VERSION one of the pinned Rubies and GITLAB_COMMIT equal to the pin;
# the oracle refuses to run otherwise.
ARG RUBY_VERSION=3.3.14
FROM ruby:${RUBY_VERSION}-slim-bookworm

ARG GITLAB_COMMIT=e550935b1397d0dc9aac49ed0f18e585e5732e27

RUN apt-get update \
 && apt-get install -y --no-install-recommends git build-essential ca-certificates \
 && rm -rf /var/lib/apt/lists/*

ENV GITLAB_DIR=/opt/gitlab \
    ORACLE_BUNDLE_PATH=/opt/oracle-bundle

COPY gitlab-pin.yaml /opt/gitlab-ci-tool/gitlab-pin.yaml
COPY tools/oracle /opt/gitlab-ci-tool/tools/oracle
RUN grep -q "commit: ${GITLAB_COMMIT}" /opt/gitlab-ci-tool/gitlab-pin.yaml \
 && /opt/gitlab-ci-tool/tools/oracle/setup \
 && git config --system --add safe.directory "$GITLAB_DIR"

WORKDIR /work
ENTRYPOINT ["/opt/gitlab-ci-tool/tools/oracle/oracle"]
