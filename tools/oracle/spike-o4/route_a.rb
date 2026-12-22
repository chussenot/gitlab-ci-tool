#!/usr/bin/env ruby
# frozen_string_literal: true

# Spike gct-djd, route A: GitLab's pipeline creation chain, outside Rails, on cases.yaml.
#
#   GITLAB_DIR=<checkout> ruby route_a.rb [--trace] [<name filter>]  > results-a.json
#
# Runs GitLab's own Chain::Sequence over the steps of CreatePipelineService that decide
# which jobs exist (STEPS), with the tier-1 oracle's boot and stubs. The models are not
# loaded: small stand-ins hold their columns, and their methods that decide something
# (Ci::Pipeline#changed_paths, Project#predefined_variables, ...) are GitLab's own bodies,
# read from the checkout by `borrow`.

require 'yaml'
require_relative '../lib/boot'
OracleBoot.load!
require 'json'
require 'prism'
require 'action_controller'
require_relative '../lib/fake_project'

module SpikeO4
  GITLAB = ENV.fetch('GITLAB_DIR')
  STEPS = %w[Build Validate::Repository Config::Content Config::Process EvaluateWorkflowRules Seed Populate
             PopulateMetadata StopDryRun].freeze

  module_function

  # Define GitLab's own instance methods, as written in one of its files, on a stand-in.
  def borrow(klass, file, *names)
    found = {}
    queue = [Prism.parse(OracleStubs.git_file(file)).value]
    while (node = queue.shift)
      found[node.name] ||= node if node.is_a?(Prism::DefNode)
      queue.concat(node.compact_child_nodes)
    end
    names.each do |name|
      node = found.fetch(name) { raise "spike: no method #{name} in #{file}" }
      klass.class_eval(node.slice, File.join(GITLAB, file), node.location.start_line)
    end
  end

  # An instance of a table's row at its column defaults (db/structure.sql).
  def defaults_of(table)
    sql = OracleStubs.git_file('db/structure.sql')[/^CREATE TABLE #{table} \((.*?)^\);/m, 1]
    OpenStruct.new(sql.scan(/^\s+(\w+) \w+ DEFAULT (\d+)/).to_h { |k, v| [k, v.to_i] })
  end

  def replace(name, value)
    parent = name.include?('::') ? name.rpartition('::').first.constantize : Object
    const = name.demodulize
    parent.send(:remove_const, const) if parent.const_defined?(const, false)
    parent.const_set(const, value)
  end

  # --- what the case declares ----------------------------------------------------------

  Commit = Struct.new(:id, :message) do
    alias_method :sha, :id
    def title = message.lines.first.to_s.chomp
    def full_title = title
    def description = message.lines.drop(1).join.strip
    def timestamp = '2026-01-01T00:00:00+00:00'
    def author_full_text = 'Spike <spike@example.com>'
  end

  # The tier-1 fake repository, plus the refs and the diffs between declared commits.
  class Repository < OracleFake::Repository
    REF_MERGE_REQUEST = 'merge-requests'

    attr_reader :tags

    def initialize(commits, branches:, tags:, pairs:)
      super(commits, refs: branches.merge(tags), default_branch: 'main', full_path: OracleFake::PROJECT_PATH)
      @branches = branches
      @tags = tags
      @pairs = pairs
    end

    def raw_repository = self
    def branch_exists?(name) = @branches.key?(name)
    def tag_exists?(name) = @tags.key?(name)
    def ambiguous_ref?(name) = branch_exists?(name) && tag_exists?(name)

    def expand_ref(ref)
      return ref if ref_exists?(ref)
      return "refs/heads/#{ref}" if branch_exists?(ref)

      "refs/tags/#{ref}" if tag_exists?(ref)
    end

    def ref_exists?(ref)
      kind, name = ref.match(%r{\Arefs/(heads|tags|merge-requests)/(.+)\z})&.captures
      { 'heads' => @branches, 'tags' => @tags, 'merge-requests' => { '1/head' => true } }.fetch(kind, {}).key?(name)
    end

    def commit(ref = nil)
      sha = resolve((ref || root_ref).sub(%r{\Arefs/(heads|tags)/}, '').sub(%r{\Arefs/merge-requests/1/head\z}, 'feature'))
      Commit.new(sha, 'A commit') if sha
    end

    def cached_tag_message(_tag) = ''
    def merge_base(_from, _to) = OracleFake::SHA # every branch leaves main at its tip
    def paths_between(left, right) = @pairs.fetch([left, right]) { raise OracleFake::Unmodelled, "diff #{left}..#{right}" }
    def diff_stats(left, right) = Gitlab::Git::DiffStatsCollection.new(paths_between(left, right).map { |p| ChangedPath.new(p) })

    def find_changed_paths(trees, merge_commit_diff_mode: nil)
      trees.flat_map { |t| paths_between(t.left_tree_id, t.right_tree_id) }.map { |p| ChangedPath.new(p) }
    end
  end

  # project.variables and Ci::GroupVariable: rows with the scope `*`, none protected.
  class SecretVariables < Array
    def unprotected = self
    def for_environment(_environment) = self
    def self.of(hash) = new((hash || {}).map { |k, v| { key: k, value: v.to_s, public: false, masked: false } })
  end

  Namespace = Struct.new(:id, :path, :full_path) { def root_ancestor = self }
  User = Struct.new(:id, :email, :username, :name) do
    def composite_identity_enforced? = false
    def has_composite_identity? = false
  end

  class Project < OracleFake::Project
    include Gitlab::Utils::StrongMemoize

    attr_accessor :variables, :group

    def path = full_path.split('/').last
    def title = path
    def name = path
    def description = nil
    def topic_list = []
    def repository_languages = []
    def visibility_level = Gitlab::VisibilityLevel::PRIVATE
    def external_authorization_classification_label = nil
    def namespace = Namespace.new(2, full_path.split('/').first, full_path.split('/').first)
    def web_url = "#{OracleStubs::INSTANCE_URL}/#{full_path}"
    def default_branch = 'main'
    def pages_enabled? = false
    # project_auto_devops at its column defaults (deploy_strategy continuous) adds nothing.
    def auto_devops = OpenStruct.new(predefined_variables: [])
    def licensed_features = []
    def default_pipeline_lock = :unlocked
    def actual_limits = (@actual_limits ||= SpikeO4.defaults_of('plan_limits'))
    def actual_plan_name = 'default'
    def protect_merge_request_pipelines? = false
    def compliance_pipeline_configuration_full_path = nil
    SpikeO4.borrow(self, 'app/models/project.rb', :predefined_variables, :predefined_project_variables,
      :predefined_ci_server_variables, :pages_variables, :api_variables, :ci_template_variables,
      :container_registry_variables, :dependency_proxy_variables, :auto_devops_variables, :full_path_slug, :protected_for?)
  end

  # Merge request 1, feature -> main, from the project itself.
  class MergeRequest
    Diff = Struct.new(:id, :base_commit_sha, :head_commit_sha)

    attr_reader :title, :label_names, :project, :source_sha, :base_sha

    def initialize(project, spec, source_sha, base_sha)
      @project = project
      @title = spec.fetch('title', 'Feature')
      @label_names = spec.fetch('labels', []).sort
      @source_sha = source_sha
      @base_sha = base_sha
    end

    def id = 1
    def iid = 1
    def source_branch = 'feature'
    def target_branch = 'main'
    def source_project = project
    def target_project = project
    def source_project_id = project.id
    def target_project_id = project.id
    def labels = label_names
    def assignees = []
    def milestone = nil
    def work_in_progress? = title.start_with?('Draft:')
    def description = nil
    def squash_on_merge? = false
    def merge_request_diff_for(*, **) = Diff.new(1, base_sha, source_sha)
    def diff_base_sha = base_sha
    def diff_head_sha = source_sha
    def modified_paths = project.repository.paths_between(base_sha, source_sha)
    def self.merge_request_ref?(ref) = ref&.start_with?('refs/merge-requests/') || false
    SpikeO4.borrow(self, 'app/models/merge_request.rb', :predefined_variables, :source_project_variables, :changed_paths,
      :ref_path, :merge_ref_path, :truncate_mr_description)
  end

  # --- what the chain builds -----------------------------------------------------------

  # Ci::Build and Ci::Bridge as the seed fabricates them: the attributes, and the scoped
  # variables that workflow:rules reads through a stub build.
  class Job
    ATTRIBUTES = %i[name stage_idx when allow_failure options yaml_variables tag_list environment user project pipeline
                    status failure_reason needs protected ref tag scheduling_type runner id].freeze
    ATTRIBUTES.each { |a| define_method(a) { @attributes[a] } }
    attr_reader :attributes

    def self.fabricate(**attributes) = new(attributes)
    def initialize(attributes) = @attributes = { options: {}, yaml_variables: [] }.merge(attributes)
    def project_id = project.id
    def protected? = !!protected
    def stage_name = nil
    def runnable? = true
    def dependency_variables = []
    def expanded_environment_name = nil
    def rules_parse_failure? = failure_reason.to_s == 'rules_parse_failure'
    def job_messages = (@job_messages ||= Class.new(Array) { def build(**attrs) = push(attrs) }.new)
  end

  Stage = Struct.new(:name, :statuses)

  class Pipeline
    # In a module, so that a borrowed method can call `super` for its column.
    module Columns
      attr_accessor :project, :sha, :ref, :before_sha, :source_sha, :target_sha, :tag, :trigger, :user,
        :pipeline_schedule, :merge_request, :external_pull_request, :locked, :protected, :stages, :ci_ref,
        :config_source, :config_metadata, :iid, :id, :created_at, :partition_id, :failure_reason, :status,
        :pipeline_metadata, :variables, :source_pipeline
      attr_reader :source

      def source=(value)
        @source = value.to_s
      end
    end
    Metadata = Struct.new(:project, :name, :auto_cancel_on_new_commit, :auto_cancel_on_job_failure) do
      def assign_attributes(attrs) = attrs.each { |k, v| self[k] = v }
      def valid? = true
      def errors = []
    end

    include Columns
    include ActiveModel::Validations
    include Gitlab::Utils::StrongMemoize
    require File.join(GITLAB, 'app/models/concerns/enums/ci/pipeline.rb')
    require File.join(GITLAB, 'app/models/concerns/ci/has_ref.rb')
    require File.join(GITLAB, 'app/models/concerns/ci/has_completion_reason.rb')
    include Ci::HasRef
    include Ci::HasCompletionReason

    def self.model_name = ActiveModel::Name.new(self, nil, 'pipeline')
    def self.truncate_sha(sha) = sha[0...8]
    def assign_attributes(attrs) = attrs.each { |k, v| public_send(:"#{k}=", v) }
    def error_messages = @error_messages ||= []
    def warning_messages = @warning_messages ||= []
    def add_error_message(content) = error_messages << content
    def add_warning_message(content) = warning_messages << content
    def set_failed(reason) = self.failure_reason = reason.to_s
    def tag? = !!tag
    def readonly? = true
    def persisted? = false
    def project_id = project.id
    def merge_request_id = merge_request&.id
    def external_pull_request_id = nil
    def trigger_id = trigger && 1
    def workload = nil
    def merge_train_pipeline? = false
    def ensure_ci_ref! = nil
    def total_size = 0
    def name = pipeline_metadata&.name
    def build_pipeline_metadata(project:) = self.pipeline_metadata = Metadata.new(project)
    def commit = project.commit(sha)
    def git_author_login = nil
    # The merge request of the context is the only open one. A push to its branch would see it too:
    # shortcut: no context here declares that, a recorder needs it (CI_OPEN_MERGE_REQUESTS).
    def open_merge_requests_refs = merge_request ? ["#{project.full_path}!#{merge_request.iid}"] : []
    # Facts of the instance a case would have to declare; none here.
    def has_kubernetes_active? = false
    def freeze_period? = false
    Enums::Ci::Pipeline.sources.each_key { |s| define_method(:"#{s}?") { source == s.to_s } }
    SpikeO4.borrow(self, 'app/models/ci/pipeline.rb', :before_sha, :short_sha, :protected_ref?, :variables_builder,
      :source_ref, :source_ref_slug, :source_ref_path, :ci_config_ref_uri, :merge_request?, :merge_request_ref?,
      :external_pull_request?, :merge_request_event_type, :detached_merge_request_pipeline?, :merged_result_pipeline?,
      :merge_request_diff, :merge_request_diff_sha, :only_workload_variables?, :push_details, :git_ref, :branch_updated?,
      :changed_paths, :modified_paths, :modified_paths_since, :all_worktree_paths, :top_level_worktree_paths,
      :git_commit_message, :git_commit_title, :git_commit_full_title, :git_commit_description, :git_commit_timestamp,
      :git_author_full_text, :protected_for_merge_request?, :default_branch?)
  end

  def install!
    eval(OracleStubs.git_file('app/helpers/git_helper.rb'), TOPLEVEL_BINDING) # rubocop:disable Security/Eval -- GitLab's file at the pinned commit
    require File.join(GITLAB, 'app/models/concerns/ci/contextable.rb')
    Job.include(Gitlab::Utils::StrongMemoize, Ci::Contextable)
    replace('Ci::Processable', Class.new)
    Ci::Processable.const_set(:ACTIONABLE_WHEN, OracleStubs.git_constant('app/models/ci/processable.rb', 'ACTIONABLE_WHEN'))
    borrow(Job, 'app/models/ci/build.rb', :action?)
    Job.const_set(:ACTIONABLE_WHEN, Ci::Processable::ACTIONABLE_WHEN)
    Job.define_singleton_method(:failure_reasons, &Ci::Build.method(:failure_reasons).unbind.bind(Ci::Build))
    replace('Ci::Build', Job)
    replace('Ci::Bridge', Class.new(Job))
    replace('Ci::Pipeline', Pipeline)
    replace('Ci::Stage', Class.new(Stage) { def initialize(attrs) = super(attrs.fetch(:name)) })
    replace('Ci::BuildNeed', Class.new(OpenStruct) { const_set(:MAX_JOB_NAME_LENGTH, Ci::BuildNeed::MAX_JOB_NAME_LENGTH) })
    replace('Ci::ProjectPipelines', Class.new do
      def initialize(_project) = nil
      def all_pipelines = self
      def jobs_count_in_alive_pipelines = 0
    end)
    replace('MergeRequest', MergeRequest)
    # Gitlab::Auth::Identity asks whether the user acts for another one: no.
    replace('User', User)
    replace('Users::PersonalAgents', Module.new { define_singleton_method(:agent?) { |_user| false } })
    replace('Ci::Workloads', Module.new)
    replace('Ci::Workloads::Workload', Module.new { define_singleton_method(:workload_ref?) { |ref| !!ref&.start_with?('refs/workloads/') } })
    # No agent is authorised for the project: no KUBECONFIG.
    replace('Ci::GenerateKubeconfigService', Class.new do
      def initialize(*, **) = nil
      def execute = Struct.new(:valid?).new(false)
    end)
    replace('Ci::InstanceVariable', Module.new do
      define_singleton_method(:all_cached) { [] }
      define_singleton_method(:unprotected_cached) { [] }
    end)
    replace('Ci::GroupVariable', Module.new { define_singleton_method(:for_groups) { |_ids| SpikeO4.group_rows } })
    protected_ref = ->(names) { Module.new { define_singleton_method(:protected?) { |_project, name| names.include?(name) } } }
    replace('ProtectedBranch', protected_ref.call(%w[main]))
    replace('ProtectedTag', protected_ref.call([]))
    require File.join(GITLAB, 'ee/app/models/security/execution_policy/variables_override.rb')
    # EE: GitLab's policy contexts run; the project has no policy and no scan profile row.
    no_rows = Class.new do
      def initialize(*, **) = nil
      def configs = []
      def all = []
      def eligible? = false
    end
    replace('Gitlab::Security::Orchestration::ProjectPipelineExecutionPolicies', no_rows)
    replace('Gitlab::Security::Orchestration::ProjectPolicyConfigurations', no_rows)
    replace('Security::ScanProfiles', Module.new { const_set(:PipelineEligibilityService, no_rows) })

    config = Struct.new(:gitlab, :gitlab_shell, :registry, :dependency_proxy, :pages)
    gitlab = Struct.new(:server_fqdn, :url, :host, :port, :protocol).new('localhost', 'http://localhost', 'localhost', 80, 'http')
    value = config.new(gitlab, Struct.new(:ssh_host, :ssh_port).new('localhost', 22), Struct.new(:enabled).new(false),
      Struct.new(:enabled).new(true), nil)
    Gitlab.define_singleton_method(:config) { value }
    Gitlab.define_singleton_method(:revision) { 'e550935b139' }
    Gitlab.define_singleton_method(:host_with_port) { 'localhost:80' }
    replace('Gitlab::FIPS', Module.new { define_singleton_method(:enabled?) { false } })
    replace('Settings', Module.new { define_singleton_method(:build_server_fqdn) { 'localhost' } })
    Gitlab::Routing.url_helpers.define_singleton_method(:api_graphql_url) { 'http://localhost/api/graphql' }
    replace('DependencyProxy', Module.new { const_set(:URL_SUFFIX, OracleStubs.git_constant('app/models/dependency_proxy.rb', 'URL_SUFFIX')) })
    replace('API', Module.new do
      const_set(:Helpers, Module.new do
        const_set(:Version, Struct.new(:version) { def root_url = "http://localhost/api/#{version}" })
      end)
    end)
    correlation = Module.new { define_singleton_method(:current_id) { '0' * 26 } }
    replace('Labkit::Correlation', Module.new { const_set(:CorrelationId, correlation) })
    replace('ApplicationController', Class.new { define_singleton_method(:helpers) { ActionController::Base.helpers } })
  end

  class << self
    attr_accessor :group_rows
  end

  # A ci_group_variables row, of group 2.
  GroupRow = Class.new(Hash) { def group_id = 2 }
  Group = Struct.new(:id) do
    def root_ancestor = self
    def use_traversal_ids? = true
    def ancestors(**) = []
  end

  # --- one case ------------------------------------------------------------------------

  def build_project(kase, ctx)
    files = { '.gitlab-ci.yml' => kase.fetch('config'), 'README.md' => "# spike\n" }.merge(kase['files'] || {})
    changed = ctx['changes'] || []
    since_main = ctx.dig('compare_to', 'main') || []
    main = OracleFake::SHA
    side = Digest::SHA1.hexdigest('side')
    on_main = ctx.fetch('ref', 'main') == 'main' || ctx['tag']
    touched = (changed + since_main).to_h { |p| [p, "changed\n"] }
    commits = { main => on_main ? files.merge(touched) : files, side => files.merge(touched) }
    branches = { 'main' => main }
    branches[ctx['ref']] = side unless on_main
    pairs = { [OracleFake::BEFORE_SHA, main] => changed, [main, side] => since_main | changed, [main, main] => [] }
    repo = Repository.new(commits, branches: branches, tags: ctx['tag'] ? { ctx['ref'] => main } : {}, pairs: pairs)
    project = Project.new(repo, entry: '.gitlab-ci.yml')
    project.variables = SecretVariables.of(kase['variables'])
    project.group = Group.new(2)
    self.group_rows = SecretVariables.new((kase['group_variables'] || {}).map { |k, v| GroupRow.new.merge!(key: k, value: v, public: false) })
    project
  end

  def answer(kase, ctx)
    OracleStubs::STATE.reset!
    BatchLoader::Executor.clear_current
    source = ctx.fetch('source', 'push').to_sym
    ref = ctx.fetch('ref', 'main')
    project = build_project(kase, ctx)
    given = (ctx['variables'] || {}).map { |k, v| { key: k, value: v.to_s, public: false } }
    mr = MergeRequest.new(project, ctx['merge_request'] || {}, project.repository.commit(ref).id, OracleFake::SHA) if source == :merge_request_event
    before = OracleFake::BEFORE_SHA if ctx['changes'] && !mr

    command = Gitlab::Ci::Pipeline::Chain::Command.new(
      source: source, project: project, current_user: User.new(1, 'root@example.com', 'root', 'Administrator'),
      origin_ref: mr ? mr.ref_path : ref, before_sha: before, merge_request: mr, dry_run: true, ignore_skip_ci: true, inputs: {},
      trigger: source == :trigger ? Struct.new(:trigger_short_token).new('abcd') : nil,
      schedule: source == :schedule ? Struct.new(:description, :job_variables).new('A schedule', given) : nil
    )
    pipeline = Ci::Pipeline.new
    pipeline.variables = source == :schedule ? [] : given
    steps = STEPS.map { |s| Gitlab::Ci::Pipeline::Chain.const_get(s, false) }
    Gitlab::Ci::Pipeline::Chain::Sequence.new(pipeline, command, steps).build!
    unexpected = OracleStubs::STATE.exceptions
    raise unexpected.first unless unexpected.empty?

    result(pipeline, command)
  end

  def result(pipeline, command)
    created = pipeline.failure_reason.nil? && pipeline.errors.empty?
    workflow = command.workflow_rules_result
    {
      'outcome' => created ? 'created' : pipeline.failure_reason,
      'errors' => pipeline.error_messages,
      'workflow' => workflow && workflow.when,
      'jobs' => (created ? pipeline.stages : []).flat_map do |stage|
        stage.statuses.map do |job|
          { 'name' => job.name, 'stage' => stage.name, 'when' => job.when, 'allow_failure' => !!job.allow_failure,
            'tags' => job.tag_list.to_a, 'failure_reason' => job.failure_reason&.to_s }
        end
      end
    }
  end
end

if $PROGRAM_NAME == __FILE__
  trace = ARGV.delete('--trace')
  SpikeO4.install!
  results = {}
  YAML.safe_load_file(File.join(__dir__, 'cases.yaml')).each do |kase|
    kase.fetch('contexts').each do |name, ctx|
      id = "#{kase['name']}/#{name}"
      next if ARGV.first && !id.include?(ARGV.first)

      started = Process.clock_gettime(Process::CLOCK_MONOTONIC)
      results[id] = SpikeO4.answer(kase, ctx || {})
      warn format('%-38s %4d ms  %s', id, (Process.clock_gettime(Process::CLOCK_MONOTONIC) - started) * 1000, results[id]['outcome'])
    rescue StandardError, NotImplementedError => e
      e = e.cause while e.cause # GitLab's rescue clauses may fail to load on the way
      warn "#{id}: #{e.class}: #{e.message.lines.first(3).join.chomp}\n  #{e.backtrace.first(trace ? 30 : 4).join("\n  ")}"
      results[id] = { 'outcome' => 'route-a-failed', 'errors' => ["#{e.class}: #{e.message.lines.first}"], 'jobs' => [] }
    end
  end
  puts JSON.pretty_generate(results)
end
