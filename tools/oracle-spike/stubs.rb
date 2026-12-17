# frozen_string_literal: true
# Minimal stand-ins for Rails-app singletons referenced by lib/gitlab/ci/config/**.

require 'ostruct'

module Stubs
  class NullLogger
    def instrument(*_args, **_kw) = yield
    def instrument_once_with_sql(*_args, **_kw) = yield
    def observe(*) = nil
    def log_when(*) = nil
    def commit(*) = nil
  end
end

# CE build: `prepend_mod` / `prepend_mod_with` / `include_mod_with` are injected by
# config/initializers/0_inject_enterprise_edition_module.rb. In CE they are no-ops.
class Module
  def prepend_mod(*) = nil
  def prepend_mod_with(*, **) = nil
  def include_mod_with(*, **) = nil
  def extend_mod_with(*, **) = nil
  def include_mod(*) = nil
  def extend_mod(*) = nil
end

module Gitlab
  def self.ee? = false
  def self.jh? = false
  def self.com? = false
  def self.dev_or_test_env? = false

  module CurrentSettings
    SETTINGS = OpenStruct.new(
      max_yaml_size_bytes: 2.megabytes,   # application_settings default (db/structure.sql)
      max_yaml_depth: 100,
      ci_max_includes: 150,
      ci_max_total_yaml_size_bytes: 314_572_800,
      ci_max_caches_per_job: 4
    )
    def self.current_application_settings = SETTINGS
    def self.method_missing(name, *args) = SETTINGS.respond_to?(name) ? SETTINGS.public_send(name, *args) : super
    def self.respond_to_missing?(name, priv = false) = SETTINGS.respond_to?(name) || super
  end

  module EncodingHelper
    BOM = "\xEF\xBB\xBF".dup.force_encoding('UTF-8')
    def self.strip_bom(str) = str.start_with?(BOM) ? str.delete_prefix(BOM) : str
    def self.valid_utf8?(str) = str.dup.force_encoding('UTF-8').valid_encoding?
  end

  module ErrorTracking
    def self.track_exception(*, **) = nil
    def self.track_and_raise_for_dev_exception(e, *, **) = raise(e)
    def self.track_and_raise_exception(e, *, **) = raise(e)
  end

  # used by duration validator
  module SafeRequestStore
    def self.fetch(_key) = yield
    def self.[](_k) = nil
    def self.[]=(_k, _v); nil; end
  end
end

# Feature flags: emulate default_enabled from config/feature_flags/**.yml
module Feature
  DEFS = {}
  def self.load_defs(root)
    Dir[File.join(root, 'config/feature_flags/**/*.yml'), File.join(root, 'ee/config/feature_flags/**/*.yml')].each do |f|
      y = YAML.safe_load_file(f) rescue next
      DEFS[y['name'].to_sym] = !!y['default_enabled'] if y.is_a?(Hash) && y['name']
    end
  end

  def self.enabled?(name, *_args, **_kw)
    DEFS.fetch(name.to_sym) { warn "[stub] unknown feature flag #{name}, assuming false"; false }
  end

  def self.disabled?(name, *a, **k) = !enabled?(name, *a, **k)
end
Feature.load_defs(UPSTREAM)

# ::Ci model constants referenced from Entry classes (would normally be ActiveRecord)
module Ci
  class Build
    # app/models/concerns/enums/ci/commit_status.rb failure_reasons keys (abridged; spike only)
    def self.failure_reasons
      %w[unknown_failure script_failure api_failure stuck_or_timeout_failure runner_system_failure
         missing_dependency_failure runner_unsupported stale_schedule job_execution_timeout archived_failure
         unmet_prerequisites scheduler_failure data_integrity_failure forward_deployment_failure
         user_blocked project_deleted ci_quota_exceeded pipeline_loop_detected no_matching_runner
         trace_size_exceeded builds_disabled environment_creation_failure deployment_rejected
         failed_outdated_deployment_job protected_environment_failure insufficient_bridge_permissions
         downstream_bridge_project_not_found invalid_bridge_trigger upstream_bridge_project_not_found
         insufficient_upstream_permissions bridge_pipeline_is_child_pipeline downstream_pipeline_creation_failed
         secrets_provider_not_found reached_max_descendant_pipelines_depth ip_restriction_failure
         reached_max_pipeline_hierarchy_size reached_downstream_pipeline_trigger_rate_limit]
        .index_with { 0 }
    end
  end

  class PipelineMetadata
    def self.auto_cancel_on_new_commits = { 'conservative' => 0, 'interruptible' => 1, 'none' => 2 }
    def self.auto_cancel_on_job_failures = { 'none' => 0, 'all' => 1 }
  end

  class JobArtifact
    EXPOSED_PATH_REGEX = /\A[^*]*\z/
    MAX_EXPOSED_AS_LENGTH = 100
  end
end

require 'pathname'
module Rails
  def self.root = Pathname.new(UPSTREAM)
  def self.env = ActiveSupport::StringInquirer.new('production')
end
# gettext helpers used in validators
def _(s) = s
def s_(s) = s
def n_(s, p, n) = n == 1 ? s : p
require 'json_schemer'
require File.join(UPSTREAM, 'app/validators/json_schema_validator.rb')
require 'gitlab_chronic_duration'
module Gitlab
  module Metrics
    module System
      def self.monotonic_time = Process.clock_gettime(Process::CLOCK_MONOTONIC, :float_second)
    end
  end
end
module Ci
  class BuildNeed
    MAX_JOB_NAME_LENGTH = 255 # app/models/ci/build_need.rb
  end
end
class Project
  MAX_BUILD_TIMEOUT = 1.month # app/models/project.rb
end
module Gitlab
  class AppJsonLogger
    def self.info(*, **) = nil
    def self.warn(*, **) = nil
    def self.error(*, **) = nil
    def self.debug(*, **) = nil
  end
  AppLogger = AppJsonLogger
end
