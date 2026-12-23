# frozen_string_literal: true

require 'json'

# A case's context.json, the `--context` file the tool reads (docs/reference/cli.md, "Context
# file"), as the facts the dry_run recorder (lib/dry_run.rb) puts GitLab in. Every field is used
# or refused: a field that names what the recorder's GitLab cannot be in is a Refused, never
# ignored. It refuses what the tool's own reader refuses (internal/evalctx): both are tested on one
# table, internal/evalctx/testdata/contexts.json.
class OracleContext
  Refused = Class.new(StandardError)


  # A JSON string, a comment or a mark: all that says where a name is.
  TOKEN = %r{"(?:[^"\\]++|\\.)*+"|//[^\n]*|/\*.*?\*/|[{}\[\],:]}m
  # A string JSON allows: the older default json gems also take any other escape.
  STRING = %r{\A"(?:[^"\\]++|\\["\\/bfnrt]|\\u\h{4})*+"\z}n
  # A \u escape of a surrogate pair, an escaped backslash, or (captured) a surrogate alone.
  SURROGATE = /\\\\|\\u[dD][89abAB]\h\h\\u[dD][c-fC-F]\h\h|(\\u[dD][89a-fA-F]\h\h)/
  FILE = 'context.json'
  SCHEMA = 'gitlab-ci-tool/context/v1'
  BOOLEAN = ->(v) { [true, false].include?(v) }
  STRINGS = ->(v) { v.is_a?(Array) && v.all?(String) }
  FIELDS = {
    FILE => { 'schema' => String, 'server_fqdn' => String, 'project' => Hash, 'pipeline' => Hash, 'changed_paths' => STRINGS,
              'diffs' => ->(v) { v.is_a?(Hash) && v.values.compact.all?(STRINGS) }, 'existing_files' => STRINGS, 'inputs' => Hash, 'not_known' => STRINGS,
              'variables' => ->(v) { v.is_a?(Array) && v.all?(Hash) } },
    'project' => { 'full_path' => String, 'sha' => String, 'default_branch' => String, 'kubernetes_active' => BOOLEAN },
    'pipeline' => { 'source' => String, 'ref_protected' => BOOLEAN, 'branch' => String, 'tag' => String, 'merge_request' => Hash },
    'pipeline.merge_request' => { 'iid' => Integer, 'source_branch' => String, 'target_branch' => String, 'event_type' => String,
                                  'title' => String, 'draft' => BOOLEAN, 'labels' => STRINGS },
    'variables' => { 'key' => String, 'value' => String, 'origin' => String, 'protected' => BOOLEAN, 'environment_scope' => String,
                     'raw' => BOOLEAN, 'masked' => BOOLEAN, 'file' => BOOLEAN }
  }.freeze
  # Where null says something: elsewhere it is a field left out.
  NULLABLE = %w[changed_paths value].freeze
  SOURCES = %w[push web trigger schedule api pipeline merge_request_event].freeze
  # GitLab creates these without a previous commit: no caller of CreatePipelineService but a push gives it one
  # (app/models/ci/bridge.rb, cross_project_params, for `pipeline`).
  WITHOUT_DIFF = %w[web api trigger schedule pipeline].freeze
  ORIGINS = %w[predefined instance group project pipeline schedule].freeze
  # The variables Ci::PipelineTriggerService adds, and the sources of the pipelines it creates.
  GENERATED = %w[TRIGGER_PAYLOAD TRIGGER_REQUEST_BODY].freeze
  TRIGGER_API = %w[trigger pipeline].freeze
  # Ci::Maskable::REGEX, and MASK_AND_RAW_REGEX for a raw variable (app/models/concerns/ci/maskable.rb:14, 19, 23-24).
  MASKABLE = %r{\A[a-zA-Z0-9_+=/@:.~-]{8,}\z}
  MASKABLE_RAW = %r{\A\S{8,}\z}
  # Predefined variables a job adds: one entry of the context cannot give them for every job.
  OF_A_JOB = /\A(CI_(JOB|NODE|ENVIRONMENT|TRIGGER|RELEASE|TRACE)|CI_PIPELINE_TRIGGERED\z|KUBE)/

  # changed_paths: the paths, nil when GitLab has no diff, :unknown when the file does not say.
  # not_set: the variables of the trigger API the file says the pipeline does not have.
  # open_merge_requests: the iids CI_OPEN_MERGE_REQUESTS names, the latest first.
  attr_reader :source, :branch, :tag, :merge_request, :ref_protected, :default_branch, :kubernetes_active,
    :changed_paths, :diffs, :inputs, :variables, :not_set, :open_merge_requests

  # instance: what the recorder's GitLab always is (server_fqdn, full_path, sha); files: the
  # repository files of the case.
  def initialize(raw, instance:, files:)
    # As the tool's encoding/json reads them: U+FFFD for a byte that is not UTF-8 and for a lone
    # surrogate, which the json gems keep or refuse.
    raw = raw.scrub { |bytes| "\uFFFD" * bytes.bytesize }.gsub(SURROGATE) { Regexp.last_match(1) ? '\ufffd' : Regexp.last_match(0) }
    doc = JSON.parse(raw)
    once(raw)
    refuse(FILE, 'want an object') unless doc.is_a?(Hash)
    doc = fields(FILE, doc)
    refuse('schema', "want #{SCHEMA}") unless doc['schema'] == SCHEMA
    fixed('server_fqdn', doc['server_fqdn'], instance.fetch(:server_fqdn))
    project = fields('project', doc['project'] || {})
    %w[full_path sha].each { |k| fixed("project.#{k}", project[k], instance.fetch(k.to_sym)) }
    @full_path = instance.fetch(:full_path)
    @open_merge_requests = []
    @default_branch = project['default_branch'] || 'main'
    @kubernetes_active = project['kubernetes_active']
    unless doc['existing_files'].nil? || doc['existing_files'].sort == files.sort
      refuse('existing_files', "the repository's files are those of the case: #{files.sort.join(', ')}")
    end
    refuse('not_known[0]', "#{doc['not_known'].first}: a recording needs every fact") if doc['not_known']&.any?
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

  # The project's description, which only its predefined variable gives.
  def project_description = variables_of('predefined').reverse.find { |v| v['key'] == 'CI_PROJECT_DESCRIPTION' }&.fetch('value')

  # The variables the creation service is given: the file's, and, in a pipeline of the trigger API,
  # the one Ci::PipelineTriggerService#payload_variable adds. Its value is the recorder's own: the
  # file does not hold the request.
  def pipeline_variables
    given = variables_of('pipeline')
    return given if !TRIGGER_API.include?(source) || [*not_set, *given.map { |v| v['key'] }].include?(GENERATED.first)

    request = { id: '1', ref: ref, variables: given.to_h { |v| v.values_at('key', 'value') } }
    given + [{ 'key' => GENERATED.first, 'value' => JSON.generate(request), 'origin' => 'pipeline', 'file' => true, 'raw' => true }]
  end

  private

  def refuse(field, why)
    # The tool's %q writes a letter as it is; inspect escapes it when the locale is not UTF-8.
    name = field.inspect.gsub(/\\\\|\\u(\h{4})|\\u\{(\h+)\}/) do |escape|
      char = (Regexp.last_match(1) || Regexp.last_match(2))&.hex&.chr(Encoding::UTF_8)
      char&.match?(/[\p{L}\p{M}\p{N}\p{P}\p{S}]/) ? char : escape
    end
    raise Refused, "field #{name}: #{why}"
  end

  # Refuses a comment and an escape JSON does not have, which JSON.parse takes, then a name given
  # twice in one object, at any depth, the first in the file's order. The text is read, which
  # JSON.parse has accepted: the parsed Hash keeps only the last of a name, and
  # the recorder's json gem builds it before any object_class hook sees the members.
  def once(raw)
    tokens = raw.b.scan(TOKEN)
    refuse(FILE, 'a comment is not JSON') if tokens.any? { |t| t.start_with?('/') }
    refuse(FILE, 'a string holds an escape JSON does not have') if tokens.any? { |t| t.start_with?('"') && !STRING.match?(t) }
    open = [] # one [path, names seen or last index, path of the value being read] a level
    tokens.each_with_index do |token, i|
      at, seen, child = open.last
      case token
      when '{' then open << [child, {}, nil]
      when '[' then open << [child, 0, "#{child}[0]"]
      when '}', ']' then open.pop
      when ',' then open.last[1..] = [seen + 1, "#{at}[#{seen + 1}]"] if seen.is_a?(Integer)
      else
        next unless tokens[i + 1] == ':'

        name = JSON.parse(token.force_encoding(Encoding::UTF_8))
        field = [at, name].compact.join('.')
        refuse(field, 'repeated: a field name is written once') if seen.key?(name)
        seen[name] = true
        open.last[2] = field
      end
    end
  end

  def fields(where, hash, at = where)
    types = FIELDS.fetch(where)
    unknown = hash.keys - types.keys
    refuse(at, "unknown #{unknown.join(', ')}") unless unknown.empty?
    hash.each { |k, v| refuse(where == FILE ? k : "#{at}.#{k}", "#{v.inspect} is not of its type") unless v.nil? || types[k] === v }
    hash.reject { |k, v| v.nil? && !NULLABLE.include?(k) }
  end

  def fixed(field, given, value)
    refuse(field, "the recorder's GitLab is always #{value}") unless given.nil? || given == value
  end

  def read_pipeline(pipeline)
    @source = pipeline['source']
    refuse('pipeline.source', 'GitLab builds a Web IDE pipeline from its own terminal configuration, not from .gitlab-ci.yml') if source == 'webide'
    refuse('pipeline.source', "want one of #{SOURCES.join(', ')}") unless SOURCES.include?(source)
    refs = pipeline.keys & %w[branch tag merge_request]
    refuse('pipeline', "want exactly one of branch, tag and merge_request, got #{refs.join(' and ')}") unless refs.size == 1
    if pipeline.key?('merge_request') != (source == 'merge_request_event')
      refuse('pipeline.merge_request', 'it is given exactly when the source is merge_request_event')
    end
    @branch, @tag, @ref_protected = pipeline.values_at('branch', 'tag', 'ref_protected')
    refuse("pipeline.#{refs.first}", 'want a non-empty string') if [branch, tag].include?('')
    @merge_request = pipeline['merge_request']&.then { |mr| read_merge_request(fields('pipeline.merge_request', mr)) }
  end

  def read_merge_request(facts)
    unless facts['iid'] && %w[source_branch target_branch].none? { |k| facts[k].to_s.empty? }
      refuse('pipeline.merge_request', 'want iid, source_branch and target_branch')
    end
    case facts['event_type']
    when nil, 'detached' then facts
    # GitLab Premium (ee/app/models/gitlab_subscriptions/features.rb:339-350): nothing licensed to calibrate it on.
    when 'merged_result' then refuse('pipeline.merge_request.event_type', 'merged results pipelines need a licence, so they are not recorded')
    else refuse('pipeline.merge_request.event_type', 'want detached or merged_result')
    end
  end

  def read_diffs(doc)
    diffless = tag || WITHOUT_DIFF.include?(source)
    @changed_paths = doc.fetch('changed_paths', diffless ? nil : :unknown)
    refuse('changed_paths', "GitLab has no diff for a #{tag ? 'tag' : "pipeline of source #{source}"}") if diffless && changed_paths
    refuse('changed_paths', 'a merge request always has a diff') if changed_paths.nil? && merge_request
    @diffs = doc['diffs'] || {}
  end

  def read_variables(list)
    entries = list.each_with_index.map { |v, i| read_variable("variables[#{i}]", fields('variables', v, "variables[#{i}]")) }
    unset, @variables = entries.partition { |v| v['value'].nil? && v['origin'] == 'pipeline' }
    @not_set = unset.map { |v| v['key'] }
    # A pipeline's own variables are the exception: GitLab refuses the pipeline (Build::Associations).
    twice = variables.reject { |v| v['origin'] == 'pipeline' }
                     .group_by { |v| [v['key'], v['origin'], v.fetch('environment_scope', '*')] }.find { |_, rows| rows.size > 1 }
    refuse('variables', "#{twice.first.first}: GitLab keeps one #{twice.first[1]} variable of a name and scope") if twice
  end

  def read_variable(at, entry)
    refuse(at, "#{entry['key']}: its value is not given, and a recording needs it") if entry.keys == ['key']
    refuse(at, 'want a string key and value') unless entry['key'] && entry.key?('value')
    key, value, origin = entry.values_at('key', 'value', 'origin')
    no = ->(why) { refuse(at, "#{key}: #{why}") }
    no.call('a case says the origin') unless origin
    no.call("origin: want one of #{ORIGINS.join(', ')}") unless ORIGINS.include?(origin)
    if origin == 'schedule' && source != 'schedule' || origin == 'pipeline' && source == 'schedule'
      no.call("origin: a pipeline of source #{source} has no #{origin} variables")
    end
    no.call("protected is not accepted for the origin #{origin}") if entry.key?('protected') && !%w[instance group project].include?(origin)
    no.call("environment_scope is not accepted for the origin #{origin}") if entry.key?('environment_scope') && !%w[group project].include?(origin)
    # A Premium feature (ee/app/models/gitlab_subscriptions/features.rb:151).
    if origin == 'group' && entry.fetch('environment_scope', '*') != '*'
      no.call('the environment_scope of a group variable needs a licence, so it is not recorded')
    end
    read_null(key, origin, no) if value.nil?
    no.call('the masked value is not one GitLab masks') if entry['masked'] && !value.to_s.match?(entry['raw'] ? MASKABLE_RAW : MASKABLE)
    no.call("GitLab does not mask a #{origin} variable") if entry['masked'] && %w[pipeline schedule].include?(origin)
    return entry unless origin == 'predefined'

    # No agent is authorised in the recorder's GitLab, so no job has a KUBECONFIG.
    no.call('it depends on the job, so the recorder cannot check it') if key.match?(OF_A_JOB) && [key, value] != ['KUBECONFIG', nil]
    no.call('raw, masked and file are what GitLab makes them') if entry.values_at('raw', 'masked', 'file').any?
    @open_merge_requests = read_open_merge_requests(value, no) if key == 'CI_OPEN_MERGE_REQUESTS' && value
    entry
  end

  # The merge requests the recorder opens from the pipeline's branch, so that GitLab gives the variable
  # this value: Ci::Pipeline#open_merge_requests_refs (app/models/ci/pipeline.rb:1425-1437).
  def read_open_merge_requests(refs, no)
    no.call("it names merge requests from a branch, and the recorder's repository has no branch of the tag's name") if tag
    iids = refs.split(',', -1).map { |ref| ref[/\A#{Regexp.escape(@full_path)}!([1-9]\d*)\z/, 1]&.to_i }
    if iids.empty? || iids.include?(nil)
      no.call("want #{@full_path}!<iid>, joined with commas: the recorder's merge requests are of its one project")
    end
    no.call('GitLab names at most 4 merge requests, each once, the latest first') unless iids.size <= 4 && iids == iids.uniq.sort.reverse
    iids
  end

  def read_null(key, origin, no)
    return if origin == 'predefined'

    unless origin == 'pipeline' && TRIGGER_API.include?(source) && GENERATED.include?(key)
      no.call('only a predefined variable may have the value null')
    end
    no.call('the trigger API sets it, so it is not null') if source == 'trigger' && key == GENERATED.first
  end
end
