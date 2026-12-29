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
#
# Each Ruby's base is pinned by digest (the multi-platform index), so a re-pushed tag
# changes nothing here. BuildKit pulls only the stage RUBY_VERSION names; a Ruby with no
# stage fails the build. To bump a digest, or to add a Ruby at a re-pin, take the
# `Digest:` that this prints, then run `mise run oracle-check`:
#
#   docker buildx imagetools inspect ruby:<version>-slim-bookworm
ARG RUBY_VERSION=3.3.14
FROM ruby:3.3.14-slim-bookworm@sha256:744c94e7385039298982293fbca6c837213440f3e9e684bd7449c37feafbfa82 AS ruby-3.3.14
FROM ruby:3.4.13-slim-bookworm@sha256:1485de241ece6ca3bab3b2c89c5ada167037b49c2e0ffa69e444bd2edba9c97c AS ruby-3.4.13
# Empty, so tools/oracle/setup fetches GitLab. A checkout that tools/oracle/fetch made on the
# host in DIR/gitlab takes its place with `--build-context gitlab-checkout=DIR`; DIR, because
# GitLab's own .dockerignore would apply to a context that is the checkout itself.
FROM scratch AS gitlab-checkout
FROM ruby-${RUBY_VERSION}

ARG GITLAB_COMMIT=e550935b1397d0dc9aac49ed0f18e585e5732e27

RUN apt-get update \
 && apt-get install -y --no-install-recommends git build-essential ca-certificates libssl-dev zlib1g-dev \
 && rm -rf /var/lib/apt/lists/*

ENV GITLAB_DIR=/opt/gitlab \
    ORACLE_BUNDLE_PATH=/opt/oracle-bundle

COPY gitlab-pin.yaml /opt/gitlab-ci-tool/gitlab-pin.yaml
COPY --from=gitlab-checkout / /opt/
COPY tools/oracle /opt/gitlab-ci-tool/tools/oracle
RUN grep -q "commit: ${GITLAB_COMMIT}" /opt/gitlab-ci-tool/gitlab-pin.yaml \
 && /opt/gitlab-ci-tool/tools/oracle/setup \
 && git config --system --add safe.directory "$GITLAB_DIR"

WORKDIR /work
ENTRYPOINT ["/opt/gitlab-ci-tool/tools/oracle/oracle"]
