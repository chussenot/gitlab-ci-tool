# frozen_string_literal: true

require 'json'
require 'time'
require 'yaml'
require_relative 'dry_run'

# Runs one compatibility case through GitLab's real YamlProcessor and returns the
# oracle result of docs/reference/fixture-format.md.
module OracleRunner
  ORACLE_ID = 'gitlab-src'
  MODES = %w[lint pipeline dry_run].freeze
  CASE_KEYS = %w[entry mode settings feature_flags variables].freeze
  CASE_FILE = 'case.yaml'
  # What lies outside the repository (OracleFake::World): not a repository file.
  EXTERNAL_FILE = 'external.yaml'

  CaseError = Class.new(StandardError)

  # The ArgumentError of String#downcase on invalid UTF-8, and no other ArgumentError.
  INVALID_TEXT = Module.new do
    def self.===(error) = error.is_a?(ArgumentError) && error.message == 'input string invalid'
  end

  # The ArgumentError of a file path or an SQL value that holds a null byte, and no other ArgumentError.
  NULL_BYTE = Module.new do
    def self.===(error) = error.is_a?(ArgumentError) && error.message.end_with?('contains null byte')
  end

  # The ArgumentError of a String operation on bytes invalid in the String's encoding, and no other ArgumentError.
  INVALID_BYTES = Module.new do
    def self.===(error) = error.is_a?(ArgumentError) && error.message.start_with?('invalid byte sequence in ')
  end

  # What calling the method name on an object without one raises, and no other NoMethodError.
  def self.without(name)
    Module.new { define_singleton_method(:===) { |error| error.is_a?(NoMethodError) && error.name == name } }
  end

  # An error of these classes GitLab's own code raises in one of these files, under the
  # checkout: that file is the first one of GitLab in the backtrace.
  def self.raised_in(files, *classes)
    root = "#{ENV.fetch('GITLAB_DIR')}/"
    Module.new do
      define_singleton_method(:===) do |error|
        frame = error.backtrace&.find { |line| line.start_with?(root) } if classes.any? { |c| c === error }
        !frame.nil? && files.include?(frame.delete_prefix(root)[/\A[^:]+/])
      end
    end
  end

  # Exceptions GitLab's own code lets escape YamlProcessor, which pipeline creation turns
  # into "Undefined error (<correlation id>)". Only these: anything else escaping is an
  # oracle gap and must fail the case. The template finder's check of `template:`
  # raises the first; the HTTP client the next two, on an include:remote URL that URI.parse
  # refuses or that has no path to request; joining a non-ASCII `!!binary` String and other
  # non-ASCII text the next; then lowering a validation message that holds a `!!binary`
  # String which is not valid UTF-8, or writing it as JSON in the message about an include
  # entry; and the last, a `release` that is not a hash, or whose `ref` or `released_at` is
  # not a String; and a `trigger:include` item whose `job` is not nil, false, a String or a
  # Symbol, on which the logical checks call `to_sym`; an include location that holds a null
  # byte, on the check of its extension; and the `options` of an input that has no `size` (a
  # Float, a boolean, a !reference); a null rule of `include:rules`; and a remote file whose
  # bytes are invalid in the charset of its response, on its split into documents. A gap of the recorder
  # raises the classes of the last seven just as well: each is accepted only from the files where GitLab raises it.
  ESCAPING_ERRORS = [Gitlab::PathTraversal::PathTraversalAttackError, URI::InvalidURIError,
    OracleFake::RemoteRequest::RequestError, Encoding::CompatibilityError, INVALID_TEXT,
    raised_in(%w[lib/gitlab/json/rails_encoder.rb], JSON::GeneratorError),
    raised_in(%w[lib/gitlab/ci/config/entry/release.rb lib/gitlab/git_ref_validator.rb], TypeError, NoMethodError),
    raised_in(%w[lib/gitlab/ci/yaml_processor.rb], NoMethodError),
    raised_in(%w[lib/gitlab/ci/config/external/file/base.rb], NULL_BYTE),
    raised_in(%w[lib/gitlab/ci/config/entry/base_input.rb], without(:size)),
    raised_in(%w[lib/gitlab/ci/build/rules/rule.rb], without(:each)),
    raised_in(%w[lib/gitlab/config/loader/multi_doc_yaml.rb], INVALID_BYTES)].freeze
  # The one error accepted from the steps after Config::Process, which nothing rescues: no pipeline
  # is created, and none says why. An environment name that holds a null byte, bound into the query
  # for the scoped variables.
  SEED_CRASH = raised_in(%w[app/models/concerns/has_environment_scope.rb], NULL_BYTE)
  # The request's correlation id (Labkit), different on every real request: fixed here.
  CORRELATION_ID = '00000000000000000000000000'

  # Observes the Psych::SyntaxError behind a YAML loading error without changing what
  # GitLab does with it: Loader::Yaml turns it into a FormatError carrying its message.
  module PsychErrorObserver
    def initialize(*args, **kwargs)
      super
    rescue Gitlab::Config::Loader::FormatError => e
      OracleRunner.syntax_errors << e.cause if e.cause.is_a?(Psych::SyntaxError)
      raise
    end
  end

  # The wait between two attempts at a remote file (File::Remote#fetch_with_error_handling,
  # 1 then 2 seconds): the clock GitLab's fetch deadline reads moves by it, and the recording
  # does not wait. Ten refused URLs pass the 30 second limit as they do on a server.
  module RemoteWait
    private

    def sleep(seconds)
      OracleStubs::STATE.waited += seconds
    end
  end

  class << self
    attr_accessor :syntax_errors, :pin

    def setup!(pin)
      @pin = pin
      @syntax_errors = []
      Gitlab::Config::Loader::Yaml.prepend(PsychErrorObserver)
      Gitlab::Ci::Config::External::File::Remote.prepend(RemoteWait)
      OracleDryRun.install!
    end

    # The recording of the default Ruby (the first of gitlab-pin.yaml `ruby`).
    def default_name
      "expected/#{ORACLE_ID}@#{pin.fetch('tag')}.json"
    end

    # The recording of the running Ruby: the default one, or the variant a case carries
    # where its answer under this Ruby differs (ADR-0011).
    def expected_name
      return default_name if RUBY_VERSION == pin.fetch('ruby').split.first

      "expected/#{ORACLE_ID}@#{pin.fetch('tag')}+ruby-#{RUBY_VERSION}.json"
    end

    # Where error was raised: `<file>:<line>` of the first line of its backtrace in GitLab's checkout
    # or in the oracle (tools/oracle/...), nil when none is. For an exception GitLab reported and
    # did not raise, that one's.
    def frame(error)
      error = error.cause if error.is_a?(CaseError) && error.cause
      roots = { "#{ENV.fetch('GITLAB_DIR')}/" => '', "#{File.expand_path('..', __dir__)}/" => 'tools/oracle/' }
      error.backtrace&.each do |line|
        line = File.expand_path(line) # the oracle's own script may run under a relative path
        roots.each { |root, prefix| return prefix + line.delete_prefix(root)[/\A[^:]+:\d+/] if line.start_with?(root) }
      end
      nil
    end

    # files: Array of [name, bytes] from the archive. Returns the result Hash.
    def run(files)
      in_case(files) do |kase, repo, world|
        case kase['mode']
        when 'lint' then build(lint(world.project, repo, kase))
        when 'pipeline' then build(pipeline(world.project, world))
        else dry_run(world.project)
        end
      end
    end

    # The environment of a job of a dry_run case's pipeline; nil for a case of another mode.
    def job_environment(files)
      in_case(files) { |kase, _, world| OracleDryRun.job_environment(world.project) if kase['mode'] == 'dry_run' }
    end

    private

    # Yields the case, its repository files and its world, with GitLab's state set to them.
    def in_case(files)
      kase = read_case(files)
      repo = files.reject { |name, _| [CASE_FILE, EXTERNAL_FILE, OracleContext::FILE].include?(name) || name.start_with?('expected/') || name.match?(Txtar::LOCK_MEMBER) }
                  .to_h { |name, data| [name, data.dup.force_encoding(Encoding::UTF_8)] }
      world = begin
        project = dry_run_project(kase, files.to_h[OracleContext::FILE], repo)
        OracleFake::World.new(repo, kase['entry'], read_external(files), project: project)
      rescue OracleContext::Refused => e
        raise CaseError, "#{OracleContext::FILE}: #{e.message}"
      rescue OracleFake::World::Invalid => e
        raise CaseError, "#{EXTERNAL_FILE}: #{e.message}"
      end

      OracleStubs::STATE.reset!(settings: kase['settings'], feature_flags: kase['feature_flags'])
      self.syntax_errors = []
      Thread.current[:oracle_case_variables] = kase['variables']
      Thread.current[:oracle_world] = world
      BatchLoader::Executor.clear_current

      yield kase, repo, world
    ensure
      Thread.current[:oracle_case_variables] = nil
      Thread.current[:oracle_world] = nil
    end

    def read_external(files)
      raw = files.find { |name, _| name == EXTERNAL_FILE }&.last or return
      YAML.safe_load(raw)
    rescue Psych::Exception => e
      raise CaseError, "#{EXTERNAL_FILE}: #{e.message}"
    end

    # The project in the state context.json says; nil in the other modes, which have no such file.
    def dry_run_project(kase, raw, repo)
      dry_run = kase['mode'] == 'dry_run'
      raise CaseError, "#{OracleContext::FILE}: mode dry_run needs it, and no other mode reads it" if dry_run == raw.nil?
      return unless dry_run
      raise CaseError, "case.yaml: variables: in mode dry_run, #{OracleContext::FILE} gives them" unless kase['variables'].empty?

      OracleDryRun.project(OracleContext.new(raw, instance: OracleDryRun::INSTANCE, files: repo.keys), repo, kase['entry'])
    end

    def read_case(files)
      raw = files.find { |name, _| name == CASE_FILE }&.last or raise CaseError, 'no case.yaml in the archive'
      kase = YAML.safe_load(raw) || {}
      raise CaseError, 'case.yaml must be a mapping' unless kase.is_a?(Hash)

      unknown = kase.keys - CASE_KEYS
      raise CaseError, "case.yaml: unknown keys #{unknown.join(', ')}" unless unknown.empty?

      kase['entry'] ||= '.gitlab-ci.yml'
      kase['mode'] ||= 'pipeline'
      raise CaseError, "case.yaml: mode must be one of #{MODES.join(', ')}" unless MODES.include?(kase['mode'])

      %w[settings feature_flags variables].each do |k|
        kase[k] ||= {}
        raise CaseError, "case.yaml: #{k} must be a mapping" unless kase[k].is_a?(Hash)
      end
      # As internal/compat refuses it: a case is about a configuration it carries.
      unless files.any? { |name, _| name == kase['entry'] }
        raise CaseError, "the entry file #{kase['entry']} is not in the archive"
      end
      kase
    end

    # CI Lint's static check (Gitlab::Ci::Lint#legacy_static_validation): the raw
    # content of the entry file, no wrapper include.
    def lint(project, repo, kase)
      content = repo.fetch(kase['entry']) { raise CaseError, "entry #{kase['entry']} is not in the archive" }
      Gitlab::Ci::YamlProcessor.new(content, project: project, user: nil, sha: OracleFake::SHA).execute
    rescue *ESCAPING_ERRORS => e
      # The CI Lint API answers HTTP 500: no result to record. tools/difffuzz reads this text.
      raise CaseError, "mode lint has no answer where GitLab crashes: #{e.class}: #{e.message}"
    end

    # Pipeline creation: Chain::Config::Content asks Gitlab::Ci::ProjectConfig for the
    # content (the synthetic `include: [{local: <entry>}]` of ProjectSetting), then
    # Chain::Config::Process runs YamlProcessor with it.
    def pipeline(project, world)
      config = Gitlab::Ci::ProjectConfig.new(
        project: project, sha: OracleFake::SHA, pipeline_source: :push, triggered_for_branch: true,
        ref: OracleFake::DEFAULT_BRANCH, source_branch: OracleFake::DEFAULT_BRANCH
      )
      return Gitlab::Ci::YamlProcessor::Result.new(errors: ['Missing CI config file']) unless config.exists?

      ci_pipeline = Ci::Pipeline.new(project: project, sha: OracleFake::SHA, ref: OracleFake::DEFAULT_BRANCH,
        source: 'push', before_sha: world.changes && OracleFake::BEFORE_SHA)
      Gitlab::Ci::YamlProcessor.new(
        config.content,
        project: project, pipeline: ci_pipeline, sha: OracleFake::SHA, source: 'push', user: nil,
        parent_pipeline: nil, pipeline_config: config, inputs: config.inputs_for_pipeline_creation
      ).execute
    rescue *ESCAPING_ERRORS
      # Chain::Config::Process rescues what escapes YamlProcessor, reports it to Sentry and
      # fails the pipeline with this one error.
      Gitlab::Ci::YamlProcessor::Result.new(errors: ["Undefined error (#{CORRELATION_ID})"])
    end

    # Pipeline creation up to the jobs (OracleDryRun): the fields of mode pipeline, and `pipeline`.
    def dry_run(project)
      result, answer = OracleDryRun.run(project)
      # Chain::Config::Process reports these and fails the pipeline, as #pipeline does here.
      OracleStubs::STATE.exceptions.reject! { |e| ESCAPING_ERRORS.any? { |c| c === e } }
      build(result || Gitlab::Ci::YamlProcessor::Result.new(errors: answer['errors'])).merge('pipeline' => answer)
    rescue OracleContext::Refused => e
      raise CaseError, "#{OracleContext::FILE}: #{e.message}"
    end

    def build(result)
      metadata = result.config_metadata || {}
      merged = result.ci_config&.to_hash
      out = {
        'stamp' => nil, # filled in last: it lists every flag and setting read
        'valid' => result.valid?,
        'errors' => result.errors.map { |m| OracleEncode.text(m.to_s) },
        'warnings' => result.warnings.map { |m| OracleEncode.text(m.to_s) },
        'yaml_error' => yaml_error(result),
        'merged' => merged.nil? ? nil : OracleEncode.value(merged.deep_stringify_keys),
        'merged_yaml' => (yaml = metadata[:merged_yaml]&.call) && OracleEncode.text(yaml),
        'stages' => result.valid? ? OracleEncode.value(result.stages) : nil,
        'jobs' => result.valid? ? OracleEncode.value(result.builds) : nil,
        'composed' => composed(result.ci_config),
        'includes' => metadata[:includes].nil? ? nil : OracleEncode.value(api_includes(metadata[:includes]))
      }
      out['stamp'] = stamp
      unexpected = OracleStubs::STATE.exceptions.reject { |e| out['errors'].include?(OracleEncode.text(e.message)) }
      unless unexpected.empty?
        raise CaseError, "GitLab reported an exception: #{unexpected.map(&:inspect).join('; ')}", cause: unexpected.first
      end

      out
    end

    # A component include's metadata also carries `component` (its project object and
    # resolution), which GitLab never exposes: the CI Lint API's Include entity
    # (lib/api/entities/ci/lint/result/include.rb) leaves it out.
    def api_includes(includes)
      includes.map { |i| i.except(:component) }
    end

    # O2: the entry stage's output. Config#stages and Config#jobs exist whenever Config was
    # built and is valid, even if logical validation (stage 7) then fails the result.
    def composed(config)
      return unless config&.valid?

      OracleEncode.value('stages' => config.stages, 'jobs' => config.jobs)
    end

    def yaml_error(result)
      err = syntax_errors.first
      return unless err && !result.valid? && result.errors.any? { |m| m.include?(err.problem.to_s) }

      { 'line' => err.line, 'column' => err.column, 'problem' => err.problem && OracleEncode.text(err.problem),
        'context' => err.context && OracleEncode.text(err.context) }
    end

    def stamp
      {
        'oracle' => ORACLE_ID,
        'gitlab_version' => pin.fetch('version'),
        'gitlab_commit' => pin.fetch('commit'),
        'edition' => pin.fetch('edition'),
        'ruby' => RUBY_VERSION,
        'psych' => Psych::VERSION,
        'libyaml' => Psych::LIBYAML_VERSION,
        'feature_flags' => OracleStubs::STATE.flags_read.sort.to_h,
        'settings' => OracleEncode.value(OracleStubs::STATE.settings_read.sort.to_h),
        'recorded_at' => Time.now.utc.iso8601
      }
    end
  end
end
