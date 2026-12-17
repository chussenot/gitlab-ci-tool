# The tier-1 oracle as a container: Ruby 3.4.13 (gitlab-pin.yaml `ruby`), the GitLab
# checkout at the pinned commit, and GitLab's locked gems. Build from the repository root:
#
#   docker build -f tools/oracle/Dockerfile -t gitlab-ci-tool-oracle .
#   docker run --rm -v "$PWD:/work" gitlab-ci-tool-oracle record testdata/compat
#
# Keep RUBY_VERSION and GITLAB_COMMIT equal to gitlab-pin.yaml; the oracle refuses to
# run otherwise.
FROM ruby:3.4.13-slim-bookworm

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
