# frozen_string_literal: true

require 'json'

# A case's context.json, the `--context` file the tool reads (docs/reference/cli.md, "Context
# file"), as the facts the dry_run recorder (lib/dry_run.rb) puts GitLab in. Every field is used
# or refused: a field that names what the recorder's GitLab cannot be in is a Refused, never
# ignored. The JSON types are checked by the Go reader (internal/evalctx), which refuses the case.
class OracleContext
  Refused = Class.new(StandardError)

  FILE = 'context.json'
  SCHEMA = 'gitlab-ci-tool/context/v1'
  FIELDS = {
    FILE => %w[schema server_fqdn project pipeline changed_paths diffs existing_files inputs variables],
    'project' => %w[full_path sha default_branch kubernetes_active],
    'pipeline' => %w[source ref_protected branch tag merge_request],
    'pipeline.merge_request' => %w[iid source_branch target_branch event_type title draft labels],
    'variables' => %w[key value origin protected environment_scope raw masked file]
  }.freeze
  # GitLab creates these without a previous commit (app/services/ci/pipeline_trigger_service.rb and
  # create_web_ide_terminal_service.rb for the last two).
  WITHOUT_DIFF = %w[web api trigger schedule pipeline webide].freeze
  # Predefined variables a job adds: one entry of the context cannot give them for every job.
  OF_A_JOB = /\A(CI_(JOB|NODE|ENVIRONMENT|TRIGGER|RELEASE|TRACE)|CI_PIPELINE_TRIGGERED\z|KUBE)/

  # changed_paths: the paths, nil when GitLab has no diff, :unknown when the file does not say.
  attr_reader :source, :branch, :tag, :merge_request, :ref_protected, :default_branch, :kubernetes_active,
    :changed_paths, :diffs, :inputs, :variables

  # instance: what the recorder's GitLab always is (server_fqdn, full_path, sha); files: the
  # repository files of the case.
  def initialize(raw, instance:, files:)
    doc = fields(FILE, JSON.parse(raw))
    refuse('schema', "want #{SCHEMA}") unless doc['schema'] == SCHEMA
    fixed('server_fqdn', doc['server_fqdn'], instance.fetch(:server_fqdn))
    project = fields('project', doc['project'] || {})
    %w[full_path sha].each { |k| fixed("project.#{k}", project[k], instance.fetch(k.to_sym)) }
    @default_branch = project['default_branch'] || 'main'
    @kubernetes_active = project['kubernetes_active']
    unless doc['existing_files'].nil? || doc['existing_files'].sort == files.sort
      refuse('existing_files', "the repository's files are those of the case: #{files.sort.join(', ')}")
    end
    @inputs = doc['inputs'] || {}
    read_pipeline(fields('pipeline', doc['pipeline'] || refuse('pipeline', 'mode dry_run needs one')))
    read_diffs(doc)
    read_variables(doc['variables'] || [])
  rescue JSON::ParserError => e
    refuse(FILE, e.message)
  end

  # The branch or the tag, a merge request's source branch included.
  def ref = tag || branch || merge_request.fetch('source_branch')

  # What ref_protected says of the pipeline's ref, else as in a new project: the default branch
  # only. A merge request's ref is protected when both of its branches are.
  def protected_branch?(name)
    own = merge_request && ref_protected ? merge_request.values_at('source_branch', 'target_branch') : [ref]
    tag.nil? && !ref_protected.nil? && own.include?(name) ? ref_protected : name == default_branch
  end

  def protected_tag?(name) = name == tag && ref_protected == true

  def variables_of(origin) = variables.select { |v| v['origin'] == origin }

  private

  def refuse(field, why)
    raise Refused, "field #{field.inspect}: #{why}"
  end

  def fields(where, hash)
    unknown = hash.keys - FIELDS.fetch(where)
    refuse(where, "unknown #{unknown.join(', ')}") unless unknown.empty?
    hash
  end

  def fixed(field, given, value)
    refuse(field, "the recorder's GitLab is always #{value}") unless given.nil? || given == value
  end

  def read_pipeline(pipeline)
    @source = pipeline['source']
    @branch, @tag, @ref_protected = pipeline.values_at('branch', 'tag', 'ref_protected')
    @merge_request = pipeline['merge_request']&.then { |mr| fields('pipeline.merge_request', mr) }
    return if merge_request.nil? || merge_request['event_type'] != 'merged_result'

    # GitLab Premium (ee/app/models/gitlab_subscriptions/features.rb:339-350): nothing licensed to calibrate it on.
    refuse('pipeline.merge_request.event_type', 'merged results pipelines need a licence, so they are not recorded')
  end

  def read_diffs(doc)
    @changed_paths = doc.fetch('changed_paths', WITHOUT_DIFF.include?(source) || tag ? nil : :unknown)
    if changed_paths.is_a?(Array) && (tag || WITHOUT_DIFF.include?(source))
      refuse('changed_paths', "GitLab has no diff for a #{tag ? 'tag' : "pipeline of source #{source}"}")
    end
    refuse('changed_paths', 'a merge request always has a diff') if changed_paths.nil? && merge_request
    @diffs = doc['diffs'] || {}
  end

  def read_variables(list)
    seen = {}
    @variables = list.each do |v|
      fields('variables', v)
      key, origin = v.values_at('key', 'origin')
      refuse('variables', "#{key}: a case says the origin") unless origin
      if origin == 'schedule' && source != 'schedule' || origin == 'pipeline' && source == 'schedule'
        refuse('variables', "#{key}: a pipeline of source #{source} has no #{origin} variables")
      end
      # A Premium feature (ee/app/models/gitlab_subscriptions/features.rb:151).
      if origin == 'group' && v.fetch('environment_scope', '*') != '*'
        refuse('variables', "#{key}: the environment_scope of a group variable needs a licence, so it is not recorded")
      end
      if origin == 'predefined' && key.match?(OF_A_JOB)
        refuse('variables', "#{key}: it depends on the job, so the recorder cannot check it")
      end
      row = [key, origin, v.fetch('environment_scope', '*')]
      refuse('variables', "#{key}: GitLab keeps one #{origin} variable of a name and scope") if seen[row]
      seen[row] = true
    end
  end
end
