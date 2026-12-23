# frozen_string_literal: true

require 'prism'
require 'action_controller'
require_relative 'context'
require_relative 'fake_project'

# Mode dry_run, observation point O4 (ADR-0008, amendment of 2026-12-22): which jobs GitLab
# creates for a configuration in a context. GitLab's own Chain::Sequence runs over the steps of
# CreatePipelineService that decide it (STEPS), outside Rails. The models are not loaded: small
# stand-ins hold their columns, from the case's context.json, and their methods that decide
# something are GitLab's own bodies, read from the pinned checkout by OracleBorrow. What a
# stand-in does not hold raises (OracleFake::Unmodelled, NoMethodError), it is never guessed.
module OracleBorrow
  module_function

  # Define GitLab's own methods, as written in one of its files, on a stand-in ("self.x" for a
  # singleton method).
  def defs(klass, file, *names)
    found = nodes(file, Prism::DefNode).to_h { |n| [n.receiver ? :"self.#{n.name}" : n.name, n] }
    names.each { |name| evaluate(klass, file, found.fetch(name) { raise "oracle: no method #{name} in #{file}" }) }
  end

  # The same for `scope :name, -> { ... }`, on a stand-in for a relation (Variables).
  def scopes(klass, file, *names)
    found = nodes(file, Prism::CallNode).select { |n| n.name == :scope }
                                        .to_h { |n| [n.arguments.arguments.first.unescaped.to_sym, n] }
    names.each { |name| evaluate(klass, file, found.fetch(name) { raise "oracle: no scope #{name} in #{file}" }) }
  end

  def nodes(file, type)
    queue = [Prism.parse(OracleStubs.git_file(file)).value]
    queue.each { |node| queue.concat(node.compact_child_nodes) }.grep(type).reverse
  end

  def evaluate(klass, file, node)
    klass.class_eval(node.slice, File.join(OracleBoot.gitlab_dir, file), node.location.start_line)
  end
end

module OracleDryRun
  STEPS = %w[Build Validate::Repository Build::Associations Config::Content Config::Process EvaluateWorkflowRules Seed Populate
             PopulateMetadata StopDryRun].freeze
  # The outcomes GitLab gives a pipeline; another failure reason is one no case should meet. The
  # recording has one more, `crash`: what OracleRunner::SEED_CRASH accepts, and no pipeline.
  OUTCOMES = %w[created filtered_by_workflow_rules filtered_by_rules config_error].freeze
  INSTANCE = { server_fqdn: URI(OracleStubs::INSTANCE_URL).host, full_path: OracleFake::PROJECT_PATH, sha: OracleFake::SHA }.freeze

  # --- the repository ------------------------------------------------------------------

  Commit = Struct.new(:id, :message) do
    alias_method :sha, :id
    def title = message
    def full_title = message
    def description = ''
    def timestamp = '2026-01-01T00:00:00+00:00'
    def author_full_text = 'Administrator <admin@example.com>'
  end

  # The case's files at the pipeline's commit, SHA. Every other ref the context names is an
  # ancestor of it at its own commit, with the changes the context gives between the two.
  class Repository < OracleFake::Repository
    def initialize(files, context)
      @context = context
      mr = context.merge_request
      @mr_ref = "refs/merge-requests/#{mr['iid']}/head" if mr
      others = [context.default_branch, mr&.fetch('target_branch'), *context.diffs.compact.keys.map { |r| short(r) }]
      @tags = [context.tag].compact.to_h { |t| [t, OracleFake::SHA] }
      @branches = (others.compact - [context.ref]).to_h { |b| [b, Digest::SHA1.hexdigest("ref #{b}")] }
      @branches[context.ref] = OracleFake::SHA unless context.tag
      refs = @branches.merge(@tags)
      super(refs.values.to_h { |sha| [sha, files] }, refs: refs, default_branch: context.default_branch,
        full_path: OracleFake::PROJECT_PATH)
      @changed = { OracleFake::SHA => [] }
      context.diffs.each { |ref, paths| changed("diffs: #{ref}", ref == @mr_ref ? OracleFake::SHA : @refs[short(ref)], paths) }
      changed('changed_paths', mr ? @refs[mr['target_branch']] : OracleFake::BEFORE_SHA, context.changed_paths) if context.changed_paths.is_a?(Array)
    end

    attr_reader :tags

    def raw_repository = self
    def branch_names = @branches.keys
    def branch_exists?(name) = @branches.key?(name)
    def tag_exists?(name) = @tags.key?(name)
    def ambiguous_ref?(name) = branch_exists?(name) && tag_exists?(name)

    def expand_ref(ref)
      return ref if ref_exists?(ref)
      return "refs/heads/#{ref}" if branch_exists?(ref)

      "refs/tags/#{ref}" if tag_exists?(ref)
    end

    def ref_exists?(ref)
      kind, name = ref.match(%r{\Arefs/(heads|tags)/(.+)\z})&.captures
      ref == @mr_ref || (kind == 'heads' ? @branches : @tags).key?(name)
    end

    def commit(ref = nil)
      ref ||= root_ref
      return unless Gitlab::Git::Commit.valid?(ref)

      sha = ref == @mr_ref ? OracleFake::SHA : resolve(short(ref))
      return Commit.new(sha, 'A commit') if sha
      return if @context.diffs.keys.any? { |r| short(r) == short(ref) } # null: it does not resolve

      raise OracleFake::Unmodelled, "oracle: the case reads the ref #{ref}: say in `diffs` what changed since it, or null"
    end

    def cached_tag_message(_tag) = ''
    def merge_base(*refs) = refs.map { |r| commit(r).id }.find { |sha| sha != OracleFake::SHA } || OracleFake::SHA
    # Bytes, as in OracleFake::Repository.
    def diff_stats(left, _right) = Gitlab::Git::DiffStatsCollection.new(paths_since(left).map { |p| ChangedPath.new(p.b) })

    def find_changed_paths(trees, merge_commit_diff_mode: nil)
      trees.flat_map { |t| paths_since(t.left_tree_id) }.map { |p| ChangedPath.new(p) }
    end

    private

    def short(ref) = ref == 'HEAD' ? @context.default_branch : ref.sub(%r{\Arefs/(heads|tags)/}, '')

    def changed(field, sha, paths)
      return if paths.nil? && sha.nil?
      raise OracleContext::Refused, "field #{field}: the repository has this ref" if paths.nil?
      return if (@changed[sha] ||= paths).sort == paths.sort

      raise OracleContext::Refused, "field #{field}: the case gives other changes since the same commit"
    end

    def paths_since(sha)
      @changed.fetch(sha) do
        ref = @refs.key(sha)
        raise OracleFake::Unmodelled, "oracle: the case reads what changed since #{ref || 'the previous commit'}: give #{ref ? "diffs: #{ref}" : 'changed_paths'}"
      end
    end
  end

  # --- variables -----------------------------------------------------------------------

  # A row of a variables table: the hash GitLab makes of it (Ci::HasVariable#to_hash_variable),
  # and the columns its scopes read.
  class Row < Hash
    attr_reader :protected, :environment_scope, :group_id
    alias_method :protected?, :protected

    def initialize(entry)
      super()
      merge!(key: entry['key'], value: entry['value'], public: false,
        file: !!entry['file'], raw: !!entry['raw'], masked: !!entry['masked'])
      @protected = !!entry['protected']
      @environment_scope = entry.fetch('environment_scope', '*')
      @group_id = GROUP_ID
    end
  end
  GROUP_ID = 2

  # A relation over rows. The scopes are GitLab's; what they ask of PostgreSQL is answered here,
  # and only the queries below are, so that a new pin with another query cannot pass unseen.
  class Variables < Array
    Arel = Module.new { define_singleton_method(:sql) { |sql| sql } }
    MATCHING = <<~SQL
      environment_scope IN (:wildcard, :environment_name) OR :environment_name LIKE
      REPLACE(REPLACE(REPLACE(environment_scope, '%', '\\%'), '_', '\\_'), '*', '%')
    SQL
    RELEVANCE = 'CASE environment_scope WHEN :wildcard THEN 0 WHEN :environment_name THEN 2 ELSE 1 END ASC'

    def self.scope(name, body)
      define_method(name) { |*args, **options| instance_exec(*args, **options, &body) }
    end

    def where(query, values = nil)
      rows = if query.is_a?(Hash)
               select do |row|
                 query.all? { |column, wanted| [*wanted].map { |w| w.is_a?(Group) ? w.id : w }.include?(row.public_send(column)) }
               end
             else
               known!(query, MATCHING)
               select { |row| glob(row.environment_scope).match?(values.fetch(:environment_name)) }
             end
      Variables.new(rows)
    end

    def order((query, values))
      known!(query, RELEVANCE)
      rank = ->(row) { { values[:environment_name] => 2, values[:wildcard] => 0 }.fetch(row.environment_scope, 1) }
      ranked = sort_by.with_index { |row, i| [rank.call(row), i] }
      tie = ranked.select { |row| rank.call(row) == 1 }.group_by { |row| row[:key] }.find { |_, rows| rows.size > 1 }
      raise OracleFake::Unmodelled, "oracle: GitLab does not order the scopes of #{tie.first} that match one environment" if tie

      Variables.new(ranked)
    end

    # The values are bound in Ruby (ActiveRecord::Sanitization), each through PG::Connection#escape,
    # which raises this on a String with a null byte: before any row is read.
    def sanitize_sql_array((query, values))
      raise ArgumentError, 'string contains null byte' if values.each_value.any? { |v| v.is_a?(String) && v.include?("\0") }

      [query, values]
    end

    private

    def known!(query, wanted)
      raise OracleFake::Unmodelled, "oracle: a query of another pin: #{query}" unless query.gsub(/\s/, '') == wanted.gsub(/\s/, '')
    end

    def glob(scope) = Regexp.new("\\A#{scope.split('*', -1).map { |s| Regexp.escape(s) }.join('.*')}\\z", Regexp::MULTILINE)
  end

  # --- the project and the merge request -----------------------------------------------

  Namespace = Struct.new(:id, :full_path) do
    alias_method :path, :full_path
    def root_ancestor = self
    OracleBorrow.defs(self, 'app/models/namespace.rb', :certificate_based_clusters_enabled?,
      :cluster_enabled_granted?, :certificate_based_clusters_enabled_ff?)
  end
  Group = Struct.new(:id) do
    def root_ancestor = self
    def use_traversal_ids? = true
    def ancestors(**) = []
  end
  User = Struct.new(:id, :email, :username, :name) do
    def composite_identity_enforced? = false
    def has_composite_identity? = false
  end
  # The active cluster of kubernetes_active: what it adds to a job with an environment is not known.
  Cluster = Struct.new(:active?) do
    def predefined_variables(**) = raise(OracleFake::Unmodelled, 'oracle: the variables of an active cluster are not modelled')
  end

  class Project < OracleFake::Project
    include Gitlab::Utils::StrongMemoize

    attr_reader :context, :variables

    def initialize(context, repository, entry)
      super(repository, entry: entry)
      @context = context
      @variables = Variables.new(context.variables_of('project').map { |v| Row.new(v) })
    end

    def path = full_path.split('/').last
    def title = path
    def name = path
    def description = context.project_description
    def topic_list = []
    def repository_languages = []
    def visibility_level = Gitlab::VisibilityLevel::PRIVATE
    def external_authorization_classification_label = nil
    def namespace = Namespace.new(GROUP_ID, full_path.split('/').first)
    def group = Group.new(GROUP_ID)
    def web_url = "#{OracleStubs::INSTANCE_URL}/#{full_path}"
    def default_branch = context.default_branch
    def pages_enabled? = false
    # project_auto_devops at its column defaults (deploy_strategy continuous) adds nothing.
    def auto_devops = OpenStruct.new(predefined_variables: [])
    def licensed_features = []
    def default_pipeline_lock = :unlocked
    def actual_plan_name = 'default'
    def compliance_pipeline_configuration_full_path = nil
    # project_ci_cd_settings at its column default.
    def protect_merge_request_pipelines? = true
    def freeze_periods = []
    # No deployment happened yet.
    def batch_loaded_environment_by_name(_name) = nil
    def find_deployment_platform(_environment) = (Cluster.new(true) if context.kubernetes_active)

    # The default plan: the integer column defaults of plan_limits (db/structure.sql).
    def actual_limits
      @actual_limits ||= begin
        table = OracleStubs.git_file('db/structure.sql')[/^CREATE TABLE plan_limits \((.*?)^\);/m, 1]
        OpenStruct.new(table.scan(/^\s+(\w+) \w+ DEFAULT (\d+)/).to_h { |k, v| [k, v.to_i] })
      end
    end
    OracleBorrow.defs(self, 'app/models/project.rb', :predefined_variables, :predefined_project_variables,
      :predefined_ci_server_variables, :pages_variables, :api_variables, :ci_template_variables,
      :container_registry_variables, :dependency_proxy_variables, :auto_devops_variables, :full_path_slug,
      :protected_for?, :deployment_variables, :to_reference_base)
    OracleBorrow.defs(self, 'app/models/concerns/deployment_platform.rb', :deployment_platform)
  end

  # A relation over open merge requests, the latest first: one project numbers them as it creates them.
  class OpenMergeRequests < Array
    def opened = self
    def limit(count) = self.class.new(first(count))
    def order(id:) = id == :desc ? self : raise(OracleFake::Unmodelled, "oracle: a query of another pin: order id #{id}")
    def preload(*) = self
  end

  # A merge request of the project itself.
  class MergeRequest
    Diff = Struct.new(:id, :base_commit_sha, :head_commit_sha)
    DRAFT_REGEX = OracleStubs.git_constant('app/models/merge_request.rb', 'DRAFT_REGEX')

    attr_reader :project, :iid, :title, :source_branch, :target_branch, :label_names
    alias_method :source_project, :project
    alias_method :target_project, :project
    alias_method :labels, :label_names

    def initialize(project, facts)
      @project = project
      @iid, @source_branch, @target_branch = facts.values_at('iid', 'source_branch', 'target_branch')
      @title = facts['title'] || (facts['draft'] ? 'Draft: A change' : 'A change')
      # Issuable#label_names reads them ordered by title.
      # shortcut: in byte order, use lower-case ASCII labels: PostgreSQL's collation may order others differently.
      @label_names = (facts['labels'] || []).sort
      return if facts['draft'].nil? || facts['draft'] == draft?

      raise OracleContext::Refused, "field pipeline.merge_request.draft: GitLab reads it from the title, #{title.inspect}"
    end

    def id = 1
    def source_project_id = project.id
    def target_project_id = project.id
    def assignees = []
    def milestone = nil
    def description = nil
    def squash_on_merge? = false
    # GitLab looks among the diffs that are not empty (MergeRequestDiff.viewable).
    # shortcut: changes the case does not give are taken for some; give changed_paths to say there are none.
    def merge_request_diff_for(*, **) = (Diff.new(1, diff_base_sha, diff_head_sha) unless project.context.changed_paths == [])
    def diff_base_sha = project.commit(target_branch).id
    def diff_head_sha = OracleFake::SHA
    # merge_request_diff.modified_paths: the diff's files, which are text in the database.
    def modified_paths(**) = project.repository.diff_stats(diff_base_sha, diff_head_sha).paths.map { |p| p.force_encoding('UTF-8') }
    # Those open from a branch: the pipeline's own and the ones CI_OPEN_MERGE_REQUESTS names. The context
    # does not say their target branches, and nothing here reads them.
    def self.where(source_project_id:, source_branch:)
      project = OracleFake::World.current.project
      context = project.context
      unless [source_project_id, source_branch] == [project.id, context.ref]
        raise OracleFake::Unmodelled, "oracle: the merge requests of #{source_branch} are not modelled"
      end

      iids = context.open_merge_requests | [context.merge_request&.fetch('iid')].compact
      OpenMergeRequests.new(iids.sort.reverse.map { |iid| new(project, { 'iid' => iid, 'source_branch' => source_branch }) })
    end
    def self.merge_request_ref?(ref) = ref&.start_with?('refs/merge-requests/') || false
    OracleBorrow.defs(self, 'app/models/merge_request.rb', :'self.draft?', :draft?, :'self.reference_prefix', :to_reference, :predefined_variables,
      :source_project_variables, :changed_paths, :ref_path, :merge_ref_path, :truncate_mr_description)
    alias_method :work_in_progress?, :draft?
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
    # Delegated to `has_one :trigger, through: :pipeline`, which is nil for a build that is not saved:
    # workflow:rules, the only reader here, see no token (calibrated).
    def trigger_short_token = nil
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
        :pipeline_metadata, :pipeline_artifacts_pipeline_variables, :source_pipeline
      attr_reader :source

      def source=(value)
        @source = value.to_s
      end
    end
    # The file GitLab keeps a pipeline's variables in.
    Artifact = Struct.new(:file)
    Metadata = Struct.new(:project, :name, :auto_cancel_on_new_commit, :auto_cancel_on_job_failure) do
      def assign_attributes(attrs) = attrs.each { |k, v| self[k] = v }
      def valid? = true
      def errors = []
    end

    include Columns
    include ActiveModel::Validations
    include Gitlab::Utils::StrongMemoize
    %w[enums/ci/pipeline ci/has_ref ci/has_completion_reason].each do |concern|
      require File.join(OracleBoot.gitlab_dir, "app/models/concerns/#{concern}.rb")
    end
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
    def project_full_path = project.full_path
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
    def variables = @variables ||= read_variables_from_pipeline_artifact || []

    def build_pipeline_artifacts_pipeline_variables(file:, **)
      stored = file.fetch('tempfile')
      stored.define_singleton_method(:stored_file_missing?) { false }
      self.pipeline_artifacts_pipeline_variables = Artifact.new(stored)
    end
    def git_author_login = nil
    # What open_merge_requests_refs names: the context's own merge request, and those its entry
    # CI_OPEN_MERGE_REQUESTS gives (MergeRequest.where).
    MAX_OPEN_MERGE_REQUESTS_REFS = OracleStubs.git_constant('app/models/ci/pipeline.rb', 'MAX_OPEN_MERGE_REQUESTS_REFS')
    Enums::Ci::Pipeline.sources.each_key { |s| define_method(:"#{s}?") { source == s.to_s } }
    OracleBorrow.defs(self, 'app/models/ci/pipeline.rb', :before_sha, :short_sha, :protected_ref?, :variables_builder,
      :source_ref, :source_ref_slug, :source_ref_path, :ci_config_ref_uri, :merge_request?, :merge_request_ref?,
      :external_pull_request?, :merge_request_event_type, :detached_merge_request_pipeline?, :merged_result_pipeline?,
      :merge_request_diff, :merge_request_diff_sha, :only_workload_variables?, :push_details, :git_ref, :branch_updated?,
      :changed_paths, :modified_paths, :modified_paths_since, :all_worktree_paths, :top_level_worktree_paths,
      :git_commit_message, :git_commit_title, :git_commit_full_title, :git_commit_description, :git_commit_timestamp,
      :git_author_full_text, :read_variables_from_pipeline_artifact, :protected_for_merge_request?, :default_branch?, :has_kubernetes_active?, :freeze_period?,
      :related_merge_requests, :open_merge_requests_refs)
  end

  # --- GitLab's constants, once ----------------------------------------------------------

  module_function

  def replace(name, value)
    parent = name.include?('::') ? name.rpartition('::').first.constantize : Object
    OracleStubs.replace_autoloaded_constant(parent, name.demodulize.to_sym)
    parent.const_set(name.demodulize, value)
  end

  # The stand-ins of the constants no other mode reads. Ci::Pipeline is the exception: the other
  # modes have a stand-in of their own (OracleFake::Pipeline), so #run puts this one in its place.
  def install!
    eval(OracleStubs.git_file('app/helpers/git_helper.rb'), TOPLEVEL_BINDING) # rubocop:disable Security/Eval -- GitLab's file at the pinned commit
    require File.join(OracleBoot.gitlab_dir, 'app/models/concerns/ci/contextable.rb')
    install_jobs
    install_variables
    install_accounts
    install_instance
  end

  def install_jobs
    Job.include(Gitlab::Utils::StrongMemoize, Ci::Contextable)
    replace('Ci::Processable', Class.new)
    Ci::Processable.const_set(:ACTIONABLE_WHEN, OracleStubs.git_constant('app/models/ci/processable.rb', 'ACTIONABLE_WHEN'))
    OracleBorrow.defs(Job, 'app/models/ci/build.rb', :action?)
    Job.const_set(:ACTIONABLE_WHEN, Ci::Processable::ACTIONABLE_WHEN)
    reasons = Ci::Build.failure_reasons
    Job.define_singleton_method(:failure_reasons) { reasons }
    replace('Ci::Build', Job)
    replace('Ci::Bridge', Class.new(Job))
    # PopulateMetadata cuts the name of the pipeline there.
    Ci::PipelineMetadata.const_set(:NAME_MAX_LENGTH, OracleStubs.git_constant('app/models/ci/pipeline_metadata.rb', 'NAME_MAX_LENGTH'))
    replace('Ci::Stage', Class.new(Stage) { def initialize(attrs) = super(attrs.fetch(:name)) })
    replace('Ci::BuildNeed', Class.new(OpenStruct) { const_set(:MAX_JOB_NAME_LENGTH, Ci::BuildNeed::MAX_JOB_NAME_LENGTH) })
    replace('Ci::ProjectPipelines', Class.new do
      def initialize(_project) = nil
      def all_pipelines = self
      def jobs_count_in_alive_pipelines = 0
    end)
  end

  def install_variables
    Gitlab::SQL::Glob.define_singleton_method(:q) { |string| "'#{string}'" }
    OracleBorrow.scopes(Variables, 'app/models/concerns/has_environment_scope.rb', :on_environment, :for_environment)
    OracleBorrow.scopes(Variables, 'app/models/ci/group_variable.rb', :unprotected, :for_groups)
    rows = ->(origin) { Variables.new(OracleFake::World.current.project.context.variables_of(origin).map { |v| Row.new(v) }) }
    replace('Ci::GroupVariable', Module.new { define_singleton_method(:for_groups) { |ids| rows.call('group').for_groups(ids) } })
    replace('Ci::InstanceVariable', Class.new do
      define_singleton_method(:unscoped) { OpenStruct.new(all: rows.call('instance')) }
      define_singleton_method(:fetch_memory_cache) { |_key, &block| block.call }
    end)
    replace('Ci::PipelineArtifact', Module.new do
      const_set(:DEFAULT_FILE_NAMES, { pipeline_variables: 'pipeline_variables.json' })
      const_set(:FILE_SIZE_LIMIT, OracleStubs.git_constant('app/models/ci/pipeline_artifact.rb', 'FILE_SIZE_LIMIT'))
    end)
    require File.join(OracleBoot.gitlab_dir, 'app/models/concerns/enums/ci/variable.rb')
    # GitLab's own model of a pipeline variable: its columns are in a file, not in a table.
    Object.const_set(:GlobalID, Module.new { const_set(:Identification, Module.new) }) unless defined?(::GlobalID)
    OracleStubs.replace_autoloaded_constant(Ci, :PipelineVariableItem)
    require File.join(OracleBoot.gitlab_dir, 'app/models/ci/pipeline_variable_item.rb')
    trigger = 'app/services/ci/pipeline_trigger_service.rb'
    replace('Ci::PipelineTriggerService', Class.new do
      %w[PAYLOAD_VARIABLE_KEY REQUEST_BODY_VARIABLE_KEY].each { |name| const_set(name, OracleStubs.git_constant(trigger, name)) }
      OracleBorrow.defs(self, trigger, :'self.generated_variable_keys', :'self.request_body_variable_enabled?')
    end)
    OracleBorrow.defs(Ci::InstanceVariable.singleton_class, 'app/models/ci/instance_variable.rb', :all_cached,
      :unprotected_cached, :cached_data)
  end

  # Who runs the pipeline, what is protected, and EE's policies: none.
  def install_accounts
    replace('MergeRequest', MergeRequest)
    replace('Repository', Module.new do
      const_set(:REF_MERGE_REQUEST, OracleStubs.git_constant('app/models/repository.rb', 'REF_MERGE_REQUEST'))
      const_set(:AmbiguousRefError, Class.new(StandardError))
    end)
    replace('User', User)
    replace('Users::PersonalAgents', Module.new { define_singleton_method(:agent?) { |_user| false } })
    replace('Gitlab::UserAccess', Class.new do # the user may push to every branch
      def initialize(*, **) = nil
      def can_update_branch?(_name) = true
    end)
    replace('ProtectedBranch', Module.new { define_singleton_method(:protected?) { |project, name| project.context.protected_branch?(name) } })
    replace('ProtectedTag', Module.new { define_singleton_method(:protected?) { |project, name| project.context.protected_tag?(name) } })
    replace('Ci::Workloads', Module.new)
    replace('Ci::Workloads::Workload', Module.new { define_singleton_method(:workload_ref?) { |ref| !!ref&.start_with?('refs/workloads/') } })
    # No agent is authorised for the project: no KUBECONFIG.
    replace('Ci::GenerateKubeconfigService', Class.new do
      def initialize(*, **) = nil
      def execute = Struct.new(:valid?).new(false)
    end)
    require File.join(OracleBoot.gitlab_dir, 'ee/app/models/security/execution_policy/variables_override.rb')
    # GitLab's policy contexts run; the project has no policy and no scan profile row.
    no_rows = Class.new do
      def initialize(*, **) = nil
      def configs = []
      def all = []
      def eligible? = false
    end
    replace('Gitlab::Security::Orchestration::ProjectPipelineExecutionPolicies', no_rows)
    replace('Gitlab::Security::Orchestration::ProjectPolicyConfigurations', no_rows)
    replace('Security::ScanProfiles', Module.new { const_set(:PipelineEligibilityService, no_rows) })
  end

  # What the CI_SERVER_* and CI_API_* variables read: config/gitlab.yml.example at http://localhost.
  def install_instance
    url = URI(OracleStubs::INSTANCE_URL)
    gitlab = OpenStruct.new(server_fqdn: url.host, url: url.to_s, host: url.host, port: url.port, protocol: url.scheme)
    config = OpenStruct.new(gitlab: gitlab, gitlab_shell: OpenStruct.new(ssh_host: url.host, ssh_port: 22),
      registry: OpenStruct.new(enabled: false), dependency_proxy: OpenStruct.new(enabled: true), pages: nil)
    Gitlab.define_singleton_method(:config) { config }
    Gitlab.define_singleton_method(:revision) { OracleRunner.pin.fetch('commit')[0, 11] }
    Gitlab.define_singleton_method(:host_with_port) { "#{url.host}:#{url.port}" }
    replace('Gitlab::FIPS', Module.new { define_singleton_method(:enabled?) { false } })
    replace('Settings', Module.new { define_singleton_method(:build_server_fqdn) { url.host } })
    Gitlab::Routing.url_helpers.define_singleton_method(:api_graphql_url) { "#{url}/api/graphql" }
    replace('DependencyProxy', Module.new { const_set(:URL_SUFFIX, OracleStubs.git_constant('app/models/dependency_proxy.rb', 'URL_SUFFIX')) })
    replace('API', Module.new do
      const_set(:Helpers, Module.new do
        const_set(:Version, Struct.new(:version) { define_method(:root_url) { "#{url}/api/#{version}" } })
      end)
    end)
    replace('Labkit::Correlation', Module.new do
      const_set(:CorrelationId, Module.new { define_singleton_method(:current_id) { OracleRunner::CORRELATION_ID } })
    end)
    # Usage metrics, in Redis.
    replace('Gitlab::UsageDataCounters::HLLRedisCounter', Module.new { define_singleton_method(:track_event) { |*, **| nil } })
    replace('ApplicationController', Class.new { define_singleton_method(:helpers) { ActionController::Base.helpers } })
  end

  # --- one case ------------------------------------------------------------------------

  # The project the context describes, for OracleFake::World.
  def project(context, files, entry) = Project.new(context, Repository.new(files, context), entry)

  # Returns YamlProcessor's result (nil when it raised)
  # and the recording's `pipeline`.
  def run(project)
    command, pipeline, crash = create(project)
    answer = crash ? { 'outcome' => 'crash', 'errors' => ["#{crash.class}: #{crash.message}"], 'jobs' => [] } : answer(pipeline)
    [command.yaml_processor_result, answer]
  end

  # The variables GitLab gives a job of the case's pipeline that adds none of its own, as the job's
  # environment has them: Ci::Build#scoped_variables, expanded, with "" for null and a path for a
  # file. Not those that need a saved job (its id, its token), nor the runner's.
  def job_environment(project)
    _, pipeline = create(project)
    pipeline.iid = 1 # numbered by then
    with_pipeline_model do
      job = Job.new(name: 'record-context', stage: '.pre', options: {}, yaml_variables: [], tag_list: [], user: pipeline.user,
        project: project, pipeline: pipeline, protected: pipeline.protected_ref?)
      job.define_singleton_method(:runner) { nil }
      job.scoped_variables(environment: nil).sort_and_expand_all(keep_undefined: true, expand_file_refs: false, expand_raw_refs: false)
         .to_runner_variables.to_h do |v|
        [v[:key], v[:file] ? "/builds/#{OracleFake::PROJECT_PATH}.tmp/#{v[:key]}" : v[:value].to_s]
      end
    end
  end

  # Runs the chain on the world's project: the command, the pipeline it built and, when GitLab
  # crashes while it seeds the jobs, the error.
  def create(project)
    context = project.context
    # Without this flag of the instance, no cluster is ever active.
    OracleStubs::STATE.flag_overrides['certificate_based_clusters'] = true if context.kubernetes_active
    pipeline = Pipeline.new
    command = command(project, context)
    crash = nil
    with_pipeline_model do
      steps = STEPS.map { |s| Gitlab::Ci::Pipeline::Chain.const_get(s, false) }
      Gitlab::Ci::Pipeline::Chain::Sequence.new(pipeline, command, steps).build!
      check_predefined(context, project, pipeline)
    rescue OracleRunner::SEED_CRASH => crash
      nil
    end
    [command, pipeline, crash]
  end

  def command(project, context)
    mr = MergeRequest.new(project, context.merge_request) if context.merge_request
    variables = context.pipeline_variables
    check_generated(context, project, variables)
    scheduled = context.variables_of('schedule').map { |v| Row.new(v) }
    Gitlab::Ci::Pipeline::Chain::Command.new(
      source: context.source.to_sym, project: project,
      current_user: User.new(1, 'admin@example.com', 'root', 'Administrator'),
      origin_ref: mr ? mr.ref_path : context.ref, merge_request: mr,
      # :unknown gets one too: reading the changes then raises.
      before_sha: (OracleFake::BEFORE_SHA unless mr || context.changed_paths.nil?),
      dry_run: true, ignore_skip_ci: true, inputs: context.inputs,
      variables_attributes: variables.map do |v|
        { key: v['key'], value: v['value'], variable_type: v['file'] ? 'file' : 'env_var', raw: !!v['raw'] }
      end,
      trigger: (Struct.new(:trigger_short_token).new('abcd') if context.source == 'trigger'),
      schedule: (Struct.new(:description, :job_variables).new('A schedule', scheduled) if context.source == 'schedule')
    )
  end

  def with_pipeline_model
    other = Ci::Pipeline
    replace('Ci::Pipeline', Pipeline)
    yield
  ensure
    replace('Ci::Pipeline', other)
  end

  # A variable the trigger API may add, which only the request decides.
  def check_generated(context, project, variables)
    return unless OracleContext::TRIGGER_API.include?(context.source)

    missing = Ci::PipelineTriggerService.generated_variable_keys(project) - context.not_set - variables.map { |v| v['key'] }
    return if missing.empty?

    raise OracleContext::Refused, "field variables: the trigger API may set #{missing.join(', ')}: give it, or null, with the origin pipeline"
  end

  # The files that set the predefined variables: a name none of them holds is not one.
  PREDEFINED = %w[app/models/project.rb app/models/merge_request.rb app/models/project_auto_devops.rb app/models/ci/external_pull_request.rb
                  lib/gitlab/ci/variables/builder.rb lib/gitlab/ci/variables/builder/pipeline.rb].freeze

  # GitLab computes the predefined variables, so an entry that says otherwise is not a context
  # this pipeline is in.
  def check_predefined(context, project, pipeline)
    builder = pipeline.variables_builder
    actual = project.predefined_variables
                    .concat(builder.send(:pipeline_variables_builder).predefined_variables)
                    .concat(builder.user_variables(pipeline.user))
    context.variables_of('predefined').each do |entry|
      if PREDEFINED.none? { |file| OracleStubs.git_file(file).include?("'#{entry['key']}'") }
        raise OracleContext::Refused, "field variables: #{entry['key']} is not a predefined variable"
      end
      value = actual[entry['key']]&.value
      next if value == entry['value']

      raise OracleContext::Refused, "field variables: #{entry['key']} is #{value.inspect} in the recorder's GitLab, not #{entry['value'].inspect}"
    end
  end

  def answer(pipeline)
    outcome = pipeline.failure_reason || 'created'
    unless OUTCOMES.include?(outcome) && (outcome == 'created') == pipeline.errors.empty?
      raise OracleFake::Unmodelled, "oracle: the pipeline failed with #{pipeline.failure_reason.inspect}: #{pipeline.error_messages.join('; ')}"
    end

    {
      'outcome' => outcome,
      # String.new: they are SafeBuffers, which JSON does not write as strings.
      'errors' => pipeline.error_messages.map { |m| OracleEncode.text(String.new(m)) },
      'jobs' => (outcome == 'created' ? pipeline.stages : []).flat_map do |stage|
        stage.statuses.map do |job|
          { 'name' => OracleEncode.key(job.name), 'stage' => OracleEncode.key(stage.name), 'when' => job.when,
            'allow_failure' => !!job.allow_failure, 'failure_reason' => job.failure_reason&.to_s,
            'needs' => needs(job), 'start_in' => OracleEncode.value(job.options[:start_in]) }
        end
      end
    }
  end

  # The need records the seed built, in its order. A job without one is ordered by its stage (nil)
  # or, with `needs: []`, waits for nothing ([]): GitLab keeps the two apart in scheduling_type only.
  def needs(job)
    return { stage: nil, dag: [] }.fetch(job.scheduling_type) if job.needs.empty?

    job.needs.map do |need|
      name, artifacts, optional = need.to_h.fetch_values(:name, :artifacts, :optional)
      { 'name' => OracleEncode.key(name), 'artifacts' => artifacts, 'optional' => optional }
    end
  end
end
