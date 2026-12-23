# frozen_string_literal: true

require 'json'
require 'yaml'
require_relative 'encode'
require_relative 'txtar'

# Tier-2 calibration (ADR-0008): the pure part. Loads a compatibility case, builds the
# request a real GitLab's CI Lint API gets for it, and compares the API's answer with the
# tier-1 recording. No network, no Docker: tools/oracle/test/tier2_test.rb runs it on fake
# responses. The I/O (container, project, HTTP) is tools/oracle/tier2.
#
# Every explained difference is a named rule below, and is listed in
# docs/how-to/record-compatibility-fixtures.md. Anything else is unexplained and fails.
module Tier2
  FIELDS = %w[valid errors warnings merged_yaml includes].freeze
  RAILS_ENV_TAG = '!ruby/string:ActiveSupport::EnvironmentInquirer '
  WARNINGS_MAX = 25 # Gitlab::Ci::Warnings::MAX_LIMIT: the API cuts warnings to this
  INSTANCE_URL_KEYS = %w[blob raw context_project context_sha].freeze

  # What a case needs from the instance, as the API call sees it.
  Case = Struct.new(:name, :files, :entry, :mode, :settings, :feature_flags, :variables, :external, :recording,
                    keyword_init: true)
  Request = Struct.new(:content, :needs_repo, :dry_run, keyword_init: true)
  Diff = Struct.new(:case_name, :field, :tier1, :tier2, keyword_init: true)

  module_function

  def load_case(path, root)
    archive = Txtar.parse(File.binread(path))
    files = archive.files.to_h
    kase = YAML.safe_load(files.fetch('case.yaml', '')) || {}
    rec_name = files.keys.find { |n| n.start_with?('expected/gitlab-src@') && !n.include?('+ruby-') } # the default Ruby's
    Case.new(
      name: path.delete_prefix("#{root}/"),
      files: files.reject { |n, _| %w[case.yaml external.yaml].include?(n) || n.start_with?('expected/') || n.match?(Txtar::LOCK_MEMBER) },
      external: files['external.yaml'],
      entry: kase['entry'] || '.gitlab-ci.yml', mode: kase['mode'] || 'pipeline',
      settings: kase['settings'] || {}, feature_flags: kase['feature_flags'] || {},
      variables: kase['variables'] || {},
      recording: rec_name && decode(JSON.parse(files[rec_name], max_nesting: false))
    )
  end

  # Tier-1 tags ({"$sym": "local"}, {"$bytes": "w6k="}) become the plain value the REST API
  # gives: a Symbol and a binary string are both text in its JSON.
  def decode(value)
    case value
    when Array then value.map { |v| decode(v) }
    when Hash
      case value.keys
      when ['$sym'] then value['$sym']
      when ['$bytes'] then value['$bytes'].unpack1('m').force_encoding('UTF-8')
      else value.transform_values { |v| decode(v) }
      end
    else value
    end
  end

  # Rule not-expressible: cases the CI Lint API cannot express, or that need more than the
  # scratch instance has. Skipped and counted; never compared. Returns a rule name or nil.
  def skip_rule(kase)
    text = kase.files.values.map { |v| v.dup.force_encoding('UTF-8') }.join("\n")
    return 'skip-invalid-utf8' unless text.valid_encoding? # JSON carries UTF-8 only
    return 'skip-dry-run' if kase.mode == 'dry_run' # the CI Lint API has no such answer
    unless kase.feature_flags.empty? && kase.variables.empty? && kase.external.nil?
      return crash?(kase) ? 'skip-undefined-error' : 'skip-case-environment'
    end
    return if crash?(kase) # also with a `remote:`: GitLab crashes on its URL before any request
    # include:remote/project/component need the network or other projects: tier 1 fakes them.
    return 'skip-instance-includes' if text.match?(/^\s*(-\s*)?(remote|component):/) ||
                                       text.match?(/^\s*(-\s*)?project:\s*\S+\s*$/) && text.include?('file:')

    nil
  end

  # Pipeline creation's catch-all error, its correlation id different on every request: the
  # static lint answers HTTP 500 there, the lint's pipeline simulation (dry_run) this error.
  UNDEFINED_ERROR = /\AUndefined error \(\w*\)\z/

  def crash?(kase) = !!kase.recording&.fetch('errors', nil)&.any?(UNDEFINED_ERROR)

  # The CI Lint call for a case. Lint mode sends the entry file as `content`, the static
  # check the REST API and web page run. Pipeline mode sends what GitLab's ProjectSetting
  # source builds for a project whose CI file is in the repository: an
  # `include: [{local: <entry>}]` wrapper (static, not dry_run, save for a crash?: tier 1 does
  # not model the pipeline chain either). Rule pipeline-wrapper.
  def request_for(kase)
    entry = kase.files.fetch(kase.entry).dup.force_encoding('UTF-8')
    if kase.mode == 'pipeline'
      Request.new(content: { 'include' => [{ 'local' => kase.entry }] }.to_yaml, needs_repo: true, dry_run: crash?(kase))
    else
      others = kase.files.keys != [kase.entry]
      Request.new(content: entry, needs_repo: others || entry.match?(/include|exists|component/), dry_run: false)
    end
  end

  # The line `tier2 up` has the instance print with its token; nil when it is not there.
  def versions(out)
    m = out.match(/^token-ok psych=(\S+) libyaml=(\S+)$/) and { 'psych' => m[1], 'libyaml' => m[2] }
  end

  # Returns [diffs, explained_rule_names]. `api` is the parsed JSON body of the response,
  # `instance` what `versions` read, empty when unknown.
  def compare(kase, api, instance = {})
    rec = kase.recording
    return [[Diff.new(case_name: kase.name, field: 'recording', tier1: 'none', tier2: '')], []] unless rec

    diffs = []
    rules = []
    a = rec.slice(*FIELDS)
    b = normalize_addresses(api.slice(*FIELDS))
    text = kase.files.values.join("\n")
    # A predefined variable can only change a lint result through an include (its path or
    # `include:rules`); a single-file case needs no tolerance (1,421 of them ran without one).
    predefined = text.match?(/[$]\{?(CI|GITLAB)_/) && text.match?(/include/)

    # Rule yaml-syntax-other-version: the text of a syntax error is libyaml's and Psych's, so
    # it is compared like any error unless the instance is known to run other versions than the
    # recording's. Then only one error at the recorded line and column is required.
    other = instance.reject { |k, v| rec.dig('stamp', k) == v }
    if rec['yaml_error'] && !other.empty?
      why = other.map { |k, v| "#{k}: instance #{v}, recording #{rec.dig('stamp', k)}" }.join('; ')
      rules << "yaml-syntax-other-version (#{why})"
      e = Array(b['errors'])
      m = e.first.to_s.match(/line (\d+) column (\d+)/)
      ok = e.size == 1 && m && m[1].to_i == rec['yaml_error']['line'] && m[2].to_i == rec['yaml_error']['column']
      a['errors'] = b['errors'] = nil
      diffs << Diff.new(case_name: kase.name, field: 'yaml_error', tier1: rec['yaml_error'].slice('line', 'column'),
                        tier2: e.first(1)) unless ok
    end

    # Rule undefined-error-id: only the id of the catch-all error is not compared.
    if crash?(kase)
      rules << 'undefined-error-id'
      [a, b].each { |r| r['errors'] = Array(r['errors']).map { |e| e.sub(UNDEFINED_ERROR, 'Undefined error') } }
    end

    # Rule warnings-cap: the API (legacy_static_validation) takes the first 25 warnings.
    if a['warnings'].is_a?(Array) && a['warnings'].size > WARNINGS_MAX
      rules << 'warnings-cap'
      a['warnings'] = a['warnings'].first(WARNINGS_MAX)
    end

    # Rule pipeline-wrapper-include: in pipeline mode we send the wrapper
    # `include: [{local: <entry>}]`. Pipeline creation passes pipeline_config, so GitLab
    # (Config::External::Context#internal_include_prepended?) leaves the wrapper's own include
    # out of `includes`; the static lint has no pipeline_config and lists it first.
    if kase.mode == 'pipeline' && b['includes'].is_a?(Array) && b['includes'].first&.values_at('type', 'location') == ['local', kase.entry]
      rules << 'pipeline-wrapper-include'
      b['includes'] = b['includes'].drop(1)
    end

    # ... and the limit's message names the raised limit; put the case's own back.
    if (n = kase.settings['ci_max_includes']).is_a?(Integer) && kase.mode == 'pipeline' && b['errors'].is_a?(Array)
      fixed = b['errors'].map { |e| e.sub("Maximum of #{n + 1} nested includes", "Maximum of #{n} nested includes") }
      rules << 'pipeline-wrapper-include' if fixed != b['errors']
      b['errors'] = fixed
    end

    # Rules include-type-file and include-instance-identity: the API shows an include of
    # type `project` as `file`; and blob/raw/context_* hold the instance's URL, project and
    # sha, which differ from tier 1's fixed ones, so only their presence is compared.
    if a['includes'].is_a?(Array) && b['includes'].is_a?(Array)
      masked = [a['includes'], b['includes']].map do |list|
        list.map { |i| i.merge('type' => i['type'] == 'project' ? 'file' : i['type']) }
      end
      rules << 'include-type-file' if a['includes'] != masked[0]
      rules << 'include-instance-identity' if masked[0].zip(masked[1]).any? { |x, y| INSTANCE_URL_KEYS.any? { |k| x&.[](k) != y&.[](k) } }
      a['includes'], b['includes'] = masked.map do |list|
        list.map { |i| i.merge(INSTANCE_URL_KEYS.to_h { |k| [k, i[k].nil? ? nil : true] }) }
      end
    end

    # Rule rails-env-key-tag: in some GitLab processes the symbol :production was made from
    # Rails.env and keeps that string, class included; the dump of merged_yaml then tags each
    # key `production` (runner_test.rb shows it; docs/explanation/research/yaml-and-interpolation.md,
    # A10). Tier 1 has no Rails.env. Only the tag is left out, the string is compared.
    if b['merged_yaml'].is_a?(String) && b['merged_yaml'].include?(RAILS_ENV_TAG)
      rules << 'rails-env-key-tag'
      b['merged_yaml'] = b['merged_yaml'].gsub(RAILS_ENV_TAG, '')
    end

    FIELDS.each do |f|
      next if a[f] == b[f] || (a[f].nil? && b[f].nil?)
      # Rule predefined-variables: tier 1 has no predefined CI_* variables; a case with an
      # include that mentions one can legitimately differ.
      if predefined
        rules << 'predefined-variables'
        next
      end
      diffs << Diff.new(case_name: kase.name, field: f, tier1: a[f], tier2: b[f])
    end
    [diffs, rules.uniq]
  end

  # fixture-format.md: `#<Name:0x...` is compared as `#<Name:0xXXXXXXXX`. Tier 1 recorded
  # that way already; the live answer gets it here. Rule ruby-object-address.
  def normalize_addresses(value)
    case value
    when String then OracleEncode.text(value)
    when Array then value.map { |v| normalize_addresses(v) }
    when Hash then value.transform_values { |v| normalize_addresses(v) }
    else value
    end
  end

  # Rule pipeline-wrapper-include, second half: the wrapper include counts towards
  # ci_max_includes in a static lint (no pipeline_config), so the limit gets one more.
  def settings_for(kase)
    s = kase.settings.dup
    s['ci_max_includes'] += 1 if kase.mode == 'pipeline' && s['ci_max_includes'].is_a?(Integer)
    s
  end

  def short(value, max = 200)
    s = value.is_a?(String) ? value : JSON.generate(value)
    s.length > max ? "#{s[0, max]}…" : s
  end

  # GitHub workflow-command escaping for a message.
  def escape(msg)
    msg.to_s.gsub('%', '%25').gsub("\r", '%0D').gsub("\n", '%0A')
  end
end
