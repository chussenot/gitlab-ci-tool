# frozen_string_literal: true

# Infrastructure stand-ins for what GitLab gets from Rails, the database, Redis, Gitaly
# and its logging stack. Nothing here replaces CI configuration code: every class under
# lib/gitlab/ci and lib/gitlab/config runs as shipped. Where a stub carries data
# (settings defaults, enum values, model constants), the data is read from the
# checkout's own source at boot, never copied by hand.
#
# The full list, with the reason for each, is in docs/how-to/record-compatibility-fixtures.md.

require 'ostruct'
require 'yaml'

module OracleStubs
  # Everything a recording depends on that is not in the case's files: reset per case.
  class State
    attr_accessor :settings_overrides, :flag_overrides, :settings_read, :flags_read, :exceptions

    def initialize
      reset!
    end

    def reset!(settings: {}, feature_flags: {})
      @settings_overrides = settings.transform_keys(&:to_s)
      @flag_overrides = feature_flags.transform_keys(&:to_s)
      @settings_read = {}
      @flags_read = {}
      @exceptions = []
    end
  end

  STATE = State.new

  SERVICE_CONSTANTS = {
    'ee/app/services/security/pipeline_execution_policies/create_scheduled_pipeline_service.rb' =>
      %w[Security::PipelineExecutionPolicies::CreateScheduledPipelineService PIPELINE_SOURCE],
    'ee/app/services/security/security_orchestration_policies/create_pipeline_service.rb' =>
      %w[Security::SecurityOrchestrationPolicies::CreatePipelineService PIPELINE_SOURCE]
  }.freeze

  module_function

  def install!(gitlab_dir)
    @gitlab_dir = gitlab_dir
    replace_autoloaded_constant(Object, :Feature)
    replace_autoloaded_constant(Gitlab, :CurrentSettings)
    replace_autoloaded_constant(Gitlab, :ErrorTracking)
    replace_autoloaded_constant(Gitlab, :AppLogger)
    replace_autoloaded_constant(Gitlab, :AppJsonLogger)
    replace_autoloaded_constant(Gitlab, :Routing)
    replace_autoloaded_constant(Gitlab, :Metrics)
    replace_autoloaded_constant(Gitlab, :HTTP)
    replace_autoloaded_constant(Object, :Ability)
    define_settings
    define_feature_flags
    define_logging
    define_routing
    define_models
    define_ee_services
    define_gettext
    define_instance_identity
    define_external_sources
    require File.join(gitlab_dir, 'app/validators/json_schema_validator.rb')
  end

  # Zeitwerk has registered an autoload for the real (database-, Redis- or
  # Rails-backed) constant; drop it so the stand-in below is what GitLab's code sees.
  def replace_autoloaded_constant(namespace, name)
    namespace.send(:remove_const, name) if namespace.autoload?(name, false) || namespace.const_defined?(name, false)
  end

  # --- Application settings ---------------------------------------------------
  # Defaults are what ApplicationSetting.build_from_defaults gives a fresh instance:
  # the column defaults of the application_settings table (db/structure.sql), overlaid
  # by ApplicationSettingImplementation.defaults (app/models/application_setting_
  # implementation.rb). case.yaml `settings` overrides them. Every setting read is
  # recorded for the stamp.
  def setting_default(name)
    @implementation_defaults ||= implementation_defaults
    @implementation_defaults.fetch(name) do
      (@column_defaults ||= column_defaults).fetch(name) do
        raise NotImplementedError, "oracle: no default known for setting #{name}"
      end
    end
  end

  def implementation_defaults
    src = File.read(File.join(@gitlab_dir, 'app/models/application_setting_implementation.rb'))
    src.scan(/^\s{8}(\w+): ([^\n]+?),?\s*(?:#[^\n]*)?$/).each_with_object({}) do |(key, expr), acc|
      next unless expr.match?(/\A[\d_.]+(\.(megabytes?|kilobytes?|gigabytes?|bytes?|minutes?|hours?|days?|seconds?))?\z|\A(true|false|nil)\z/)

      acc[key] = eval(expr) # rubocop:disable Security/Eval -- numeric literals from the pinned checkout
    end
  end

  def column_defaults
    sql = git_file('db/structure.sql')
    table = sql[/^CREATE TABLE application_settings \((.*?)^\);/m, 1] or raise 'oracle: application_settings not found'
    table.scan(/^\s+(\w+) [\w ]+? DEFAULT (.+?)(?: NOT NULL)?,?$/).each_with_object({}) do |(key, default), acc|
      case default
      when 'true', 'false' then acc[key] = default == 'true'
      when /\A-?\d+\z/ then acc[key] = default.to_i
      when /\A'([^']*)'::(text|character varying)\z/ then acc[key] = Regexp.last_match(1)
      end
    end
  end

  def setting(name)
    name = name.to_s
    value = STATE.settings_overrides.fetch(name) { setting_default(name) }
    STATE.settings_read[name] = value
    value
  end

  def define_settings
    settings = Class.new do
      def method_missing(name, *args)
        return super if name.end_with?('=', '?', '!') || !args.empty?

        OracleStubs.setting(name)
      end

      def respond_to_missing?(_name, _priv = false) = true
    end.new

    Gitlab.const_set(:CurrentSettings, Module.new do
      define_singleton_method(:current_application_settings) { settings }
      define_singleton_method(:current_application_settings?) { true }
      define_singleton_method(:method_missing) { |name, *args| settings.public_send(name, *args) }
      define_singleton_method(:respond_to_missing?) { |_n, _p = false| true }
    end)
  end

  # --- Feature flags ----------------------------------------------------------
  # A flag's value is its `default_enabled` in config/feature_flags or
  # ee/config/feature_flags, unless case.yaml `feature_flags` overrides it; actors are
  # ignored (one value per flag, as on a self-managed instance with no gates set).
  def flag_definitions
    @flag_definitions ||= Dir[File.join(@gitlab_dir, '{,ee/}config/feature_flags/**/*.yml')].each_with_object({}) do |f, acc|
      y = YAML.safe_load_file(f)
      acc[y['name']] = y['default_enabled'] == true if y.is_a?(Hash) && y['name']
    end
  end

  def flag(name, default_enabled_if_undefined: nil)
    name = name.to_s
    value = STATE.flag_overrides.fetch(name) do
      flag_definitions.fetch(name) do
        raise NotImplementedError, "oracle: undefined feature flag #{name}" if default_enabled_if_undefined.nil?

        default_enabled_if_undefined
      end
    end
    STATE.flags_read[name] = value
    value
  end

  def define_feature_flags
    Object.const_set(:Feature, Module.new do
      define_singleton_method(:enabled?) do |key, _thing = nil, type: nil, default_enabled_if_undefined: nil|
        OracleStubs.flag(key, default_enabled_if_undefined: default_enabled_if_undefined)
      end
      define_singleton_method(:disabled?) do |key, thing = nil, type: nil, default_enabled_if_undefined: nil|
        !enabled?(key, thing, type: type, default_enabled_if_undefined: default_enabled_if_undefined)
      end
    end)
  end

  # --- Logging and error tracking ----------------------------------------------
  # Production GitLab logs and reports exceptions without raising; the oracle keeps
  # them so a recording made through an unexpected path is visible.
  def define_logging
    null_logger = Module.new do
      %i[info warn error debug fatal unknown].each { |m| define_singleton_method(m) { |*_a, **_k| nil } }
      define_singleton_method(:build) { self }
    end
    Gitlab.const_set(:AppLogger, null_logger)
    Gitlab.const_set(:AppJsonLogger, null_logger)
    # A log field name gitlab-labkit defines, read while a no-op log line is built.
    Object.const_set(:Labkit, Module.new) unless defined?(::Labkit)
    ::Labkit.const_set(:Fields, Module.new { const_set(:CLASS_NAME, 'class_name') }) unless defined?(::Labkit::Fields)

    # Prometheus metrics (lib/gitlab/metrics.rb needs gitlab-labkit): no-ops, except the
    # monotonic clock the pipeline logger and include deadlines read.
    null_metric = Object.new
    def null_metric.method_missing(*) = self
    def null_metric.respond_to_missing?(*) = true
    Gitlab.const_set(:Metrics, Module.new do
      const_set(:System, Module.new do
        define_singleton_method(:monotonic_time) { Process.clock_gettime(Process::CLOCK_MONOTONIC, :float_second) }
        define_singleton_method(:real_time) { Process.clock_gettime(Process::CLOCK_REALTIME, :float_second) }
      end)
      define_singleton_method(:method_missing) { |*| null_metric }
      define_singleton_method(:respond_to_missing?) { |*| true }
    end)

    Gitlab.const_set(:ErrorTracking, Module.new do
      define_singleton_method(:track_exception) { |e, *_a, **_k| OracleStubs::STATE.exceptions << e; nil }
      define_singleton_method(:log_exception) { |e, *_a, **_k| OracleStubs::STATE.exceptions << e; nil }
      define_singleton_method(:track_and_raise_exception) { |e, *_a, **_k| raise e }
      define_singleton_method(:track_and_raise_for_dev_exception) do |e, *_a, **_k|
        OracleStubs::STATE.exceptions << e
        nil
      end
    end)
  end

  # --- Routes -----------------------------------------------------------------
  # The two URL helpers include metadata uses, for an instance at http://localhost
  # (config/gitlab.yml.example: host localhost, port 80, https false).
  INSTANCE_URL = 'http://localhost'

  def define_routing
    escape = lambda do |path|
      path.gsub(%r{[^a-zA-Z0-9\-._~!$&'()*+,;=:@/]}) { |c| c.bytes.map { |b| format('%%%02X', b) }.join }
    end
    helpers = Module.new do
      define_singleton_method(:project_blob_url) { |project, id| "#{INSTANCE_URL}/#{project.full_path}/-/blob/#{escape.call(id)}" }
      define_singleton_method(:project_raw_url) { |project, id| "#{INSTANCE_URL}/#{project.full_path}/-/raw/#{escape.call(id)}" }
    end
    Gitlab.const_set(:Routing, Module.new { define_singleton_method(:url_helpers) { helpers } })
  end

  # --- ActiveRecord models ----------------------------------------------------
  # CI config code reads a few enums and constants off models. The values are taken
  # from the model sources; the models themselves are not loaded.
  def model_constant(file, name)
    git_constant(file, name)
  end

  # A constant literal from a file of the pinned commit. Read through git so that files
  # outside the sparse checkout (app/services) need not be checked out.
  def git_constant(file, name)
    src = git_file(file)
    line = src[/^\s*#{name} = (.+)$/, 1] or raise "oracle: #{name} not found in #{file}"
    eval(line) # rubocop:disable Security/Eval -- a constant literal from the pinned checkout
  end

  def git_file(file)
    path = File.join(@gitlab_dir, file)
    return File.read(path) if File.exist?(path)

    out = IO.popen(['git', '-C', @gitlab_dir, 'show', "HEAD:#{file}"], &:read)
    raise "oracle: cannot read #{file} from the checkout" unless $?.success?

    out
  end

  def model_enum(file, name)
    src = File.read(File.join(@gitlab_dir, file))
    body = src[/enum :#{name}, (\{.*?\})/m, 1] or raise "oracle: enum #{name} not found in #{file}"
    ActiveSupport::HashWithIndifferentAccess.new(eval(body)) # rubocop:disable Security/Eval -- enum literal from the checkout
  end

  def define_models
    require File.join(@gitlab_dir, 'app/models/concerns/enums/ci/commit_status.rb')
    reasons = ActiveSupport::HashWithIndifferentAccess.new(Enums::Ci::CommitStatus.failure_reasons)
    new_commits = model_enum('app/models/ci/pipeline_metadata.rb', 'auto_cancel_on_new_commit')
    job_failures = model_enum('app/models/ci/pipeline_metadata.rb', 'auto_cancel_on_job_failure')

    ci = Object.const_defined?(:Ci) ? Ci : Object.const_set(:Ci, Module.new)
    ci.const_set(:Build, Class.new { define_singleton_method(:failure_reasons) { reasons } })
    ci.const_set(:PipelineMetadata, Class.new do
      define_singleton_method(:auto_cancel_on_new_commits) { new_commits }
      define_singleton_method(:auto_cancel_on_job_failures) { job_failures }
    end)
    ci.const_set(:JobArtifact, Class.new)
    Ci::JobArtifact.const_set(:EXPOSED_PATH_REGEX, model_constant('app/models/ci/job_artifact.rb', 'EXPOSED_PATH_REGEX'))
    Ci::JobArtifact.const_set(:MAX_EXPOSED_AS_LENGTH,
      model_constant('app/models/ci/job_artifact.rb', 'MAX_EXPOSED_AS_LENGTH'))
    ci.const_set(:BuildNeed, Class.new)
    Ci::BuildNeed.const_set(:MAX_JOB_NAME_LENGTH, model_constant('app/models/ci/build_need.rb', 'MAX_JOB_NAME_LENGTH'))
    # Variables::Collection::Item.fabricate tests an Item against these two classes before
    # it answers for itself. No record of either exists here: the concern is GitLab's own,
    # the virtual model (which needs GlobalID and plan limits) is only a name, until
    # OracleDryRun.install_variables loads it.
    require File.join(@gitlab_dir, 'app/models/concerns/ci/has_variable.rb')
    ci.const_set(:PipelineVariableItem, Class.new)
    project = Object.const_defined?(:Project, false) ? Project : Object.const_set(:Project, Class.new)
    project.const_set(:MAX_BUILD_TIMEOUT, model_constant('app/models/project.rb', 'MAX_BUILD_TIMEOUT'))
  end

  # --- EE services ------------------------------------------------------------
  def define_ee_services
    # EE: the security-policy Prometheus histogram service (ee/app/services, not on
    # the autoload path), which policy contexts delegate `measure` to at class load.
    policies = if Security.const_defined?(:SecurityOrchestrationPolicies, false)
                 Security::SecurityOrchestrationPolicies
               else
                 Security.const_set(:SecurityOrchestrationPolicies, Module.new)
               end
    policies.const_set(:ObserveHistogramsService, Class.new do
      define_singleton_method(:measure) { |*_a, **_k, &blk| blk.call }
    end)

    # EE: pipeline sources of the policy services (ee/app/services, not autoloaded
    # outside Rails), which policy contexts compare the pipeline source against.
    SERVICE_CONSTANTS.each do |file, (klass, const)|
      mod = klass.split('::')[0..-2].inject(Object) do |ns, name|
        ns.const_defined?(name, false) ? ns.const_get(name, false) : ns.const_set(name, Module.new)
      end
      service = mod.const_set(klass.split('::').last, Class.new)
      service.const_set(const, git_constant(file, const))
    end
  end

  # gettext: GitLab's spec/fast_spec_helper.rb also makes `_` return its key.
  # Entry validators run inside Gitlab::Config::Entry::Validator, a SimpleDelegator
  # (a BasicObject), which does not see Object's methods: it gets them too, as in
  # production where FastGettext's helpers reach it.
  module Gettext
    private

    def _(str) = str
    def s_(str) = str.split('|', 2).last
    def n_(singular, plural, count) = count == 1 ? singular : plural
    def N_(str) = str
  end

  def define_gettext
    Object.include(Gettext)
    Gitlab::Config::Entry::Validator.include(Gettext)
  end

  # --- A self-managed instance with default configuration -----------------------
  # Gitlab.com? reads Gitlab.config (config/gitlab.yml, not loaded here) and decides
  # Gitlab::Saas.enabled?, which `identity:` reaches through feature_available?: false,
  # as on an instance whose url is not gitlab.com.
  # Rails.application.routes.url_helpers.help_page_url is the documentation link of a
  # warning or error message: the route `help/*path` on the instance url, the path as the
  # caller wrote it (`.md` and `_index` kept: tier 2 saw `.../code_intelligence.md`).
  # Commit stands for ::Commit, which Entry::Release resolves `Commit` to:
  # `release: ref:` accepts a full SHA (Commit.reference_valid?, a pattern match).
  def define_instance_identity
    Gitlab.define_singleton_method(:com?) { false }

    help_page = lambda do |path, anchor: nil|
      url = "#{INSTANCE_URL}/help/#{path}"
      anchor ? "#{url}##{anchor}" : url
    end
    routes = Module.new { define_singleton_method(:url_helpers) { Module.new { define_singleton_method(:help_page_url, &help_page) } } }
    application = Module.new { define_singleton_method(:routes) { routes } }
    Rails.define_singleton_method(:application) { application }

    Object.const_set(:Commit, Class.new { define_singleton_method(:reference_valid?) { |ref| !!(ref =~ /\A#{Gitlab::Git::Commit::SHA_PATTERN}\z/) } })
  end

  # --- What lies outside the case's repository ----------------------------------------
  # Each stand-in replaces one read of the database, Gitaly or the network; the data is
  # the case's own (OracleFake::World, from its external.yaml). What decides, from the
  # include classes up to Ci::Components::FetchService, is GitLab's code.
  def define_external_sources
    world = -> { OracleFake::World.current }

    # The routes table: a full path, matched case-insensitively.
    Project.define_singleton_method(:where_full_path_in) { |paths, **| world.call.projects_by_full_path(paths) }
    Project.define_singleton_method(:find_by_full_path) { |path, **| world.call.find_project(path) }

    # Ability.allowed? (DeclarativePolicy over memberships and visibility): the answer the
    # case declares for `download_code`; the pipeline's user may set variables, as they may push.
    Object.const_set(:Ability, Module.new do
      define_singleton_method(:allowed?) do |_user, ability, subject|
        next true if ability == :set_pipeline_variables
        unless ability == :download_code && subject.is_a?(OracleFake::Project)
          raise NotImplementedError, "oracle: ability #{ability} on #{subject.class} is not modelled"
        end

        subject.download_code?
      end
    end)

    # Gitlab::HTTP (lib/gitlab/http.rb over the gitlab-http gem): the remote server. HTTParty
    # and the gem's UrlBlocker are the real ones (OracleFake::RemoteRequest runs them), the
    # blocker configured for the instance url as config/initializers/7_gitlab_http.rb does.
    %w[httparty net/http ipaddress].each { |lib| require lib }
    require File.join(@gitlab_dir, 'gems/gitlab-http/lib/gitlab/http_v2/configuration.rb')
    require File.join(@gitlab_dir, 'gems/gitlab-http/lib/gitlab/http_v2/url_blocker.rb')
    http_config = Gitlab::HTTP_V2::Configuration.new
    http_config.allowed_internal_uris = [URI(INSTANCE_URL)]
    Gitlab::HTTP_V2.define_singleton_method(:configuration) { http_config }
    Gitlab.const_set(:HTTP, Module.new do
      const_set(:Error, HTTParty::Error)
      const_set(:BlockedUrlError, Class.new(StandardError))
      const_set(:ResponseSizeTooLarge, Class.new(StandardError))
      const_set(:HTTP_TIMEOUT_ERRORS, [].freeze)
      define_singleton_method(:get) { |url, options = {}| OracleFake::RemoteRequest.new(url, options) }
    end)

    # Gitlab.config (config/gitlab.yml): the server_fqdn of the instance url above,
    # which a component address starts with.
    fqdn = URI(INSTANCE_URL).host
    config = Struct.new(:gitlab).new(Struct.new(:server_fqdn).new(fqdn))
    Gitlab.define_singleton_method(:config) { config }

    # Component fetching: GitLab's own service files (app/services, not autoloaded outside
    # Rails), the plain classes it builds and the in-tree gem file InstancePath includes,
    # loaded from the checkout.
    require File.join(@gitlab_dir, 'gems/gitlab-platform-core/lib/gitlab/loop_helpers.rb')
    %w[app/services/service_response.rb app/services/ci/components/fetch_service.rb].each do |file|
      eval(git_file(file), TOPLEVEL_BINDING, File.join(@gitlab_dir, file)) # rubocop:disable Security/Eval -- GitLab's file at the pinned commit
    end
    require File.join(@gitlab_dir, 'app/models/ci/catalog/components_project.rb')
    Object.const_set(:Packages, Module.new) unless Object.const_defined?(:Packages, false)
    require File.join(@gitlab_dir, 'app/models/packages/sem_ver.rb')

    # Ci::Catalog::BundledResource (the catalog_bundled_resources table): no row, so both
    # lookups find nothing, as the model's own queries do on an empty table.
    no_rows = Object.new
    no_rows.define_singleton_method(:exists?) { false }
    no_rows.define_singleton_method(:first) { nil }
    Ci::Catalog.const_set(:BundledResource, Class.new do
      define_singleton_method(:by_natural_key) { |*| no_rows }
      define_singleton_method(:find_bundled_version) { |**| nil }
    end)
  end
end
