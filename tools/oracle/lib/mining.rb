# frozen_string_literal: true

require 'date'
require 'digest'
require 'yaml'
require 'json'
require_relative 'minispec'
require_relative 'mining_seeds'
require_relative 'txtar'

# Mines compatibility cases out of GitLab's own specs: a recorder is prepended to the
# constructors that take configuration (Entry::Node, YamlProcessor, Config), the specs
# are executed by MiniSpec, and every configuration they construct becomes a candidate
# case. Entry-level inputs (an `image:` value, a `cache:` hash) are wrapped into the
# smallest whole configuration that uses them. Expected results are never taken from
# the specs: `oracle record` asks GitLab's code, as for every case.
module Mining
  ENTRY = 'Gitlab::Ci::Config::Entry::'
  CORE_PREFIX = 'keyword.core'

  # Job keywords of slice 3 and later (docs/explanation/implementation-plan.md): a case
  # that uses one is tagged with its own keyword id (LATER_JOB_FEATURE), so it does not count
  # against slice 2.
  LATER_JOB_FEATURE = {
    'release' => 'keyword.release', 'pages' => 'keyword.pages', 'publish' => 'keyword.pages',
    'id_tokens' => 'keyword.id-tokens', 'hooks' => 'keyword.hooks', 'secrets' => 'keyword.secrets',
    'coverage' => 'keyword.coverage', 'dependencies' => 'logic.needs', 'trigger' => 'keyword.trigger',
    'parallel' => 'keyword.parallel', 'matrix' => 'keyword.parallel',
    'manual_confirmation' => 'keyword.manual-confirmation', 'run' => 'keyword.schema',
    'inputs' => 'keyword.inputs', 'resource_group' => 'keyword.core.job', 'start_in' => 'keyword.core.when',
    'identity' => 'keyword.identity', 'dast_configuration' => 'keyword.dast-configuration',
    'kubernetes' => 'keyword.core.environment'
  }.freeze
  LATER_JOB_KEYS = LATER_JOB_FEATURE.keys - %w[matrix]

  # Keyword -> core feature id suffix (one id per planned entry).
  JOB_FEATURE = {
    'script' => 'script', 'before_script' => 'script', 'after_script' => 'script',
    'stage' => 'stage', 'image' => 'image', 'services' => 'services', 'variables' => 'variables',
    'cache' => 'cache', 'artifacts' => 'artifacts', 'environment' => 'environment', 'tags' => 'tags',
    'timeout' => 'timeout', 'retry' => 'retry', 'interruptible' => 'interruptible', 'when' => 'when',
    'allow_failure' => 'allow-failure', 'needs' => 'needs', 'rules' => 'rules',
    'only' => 'only-except', 'except' => 'only-except'
  }.freeze
  ROOT_FEATURE = { 'stages' => 'stages', 'workflow' => 'workflow', 'variables' => 'variables' }.freeze
  # Root keys that are job defaults (global keywords, deprecated or not).
  ROOT_DEFAULTS = %w[image services before_script after_script cache].freeze
  RESERVED_ROOT = %w[default include inherit stages variables workflow spec].freeze

  # `source:` of a case of the seed table, and of any case `mine` generates: it rewrites
  # those and deletes the stale ones. Every other case of the directory is somebody's own.
  SEED_SOURCE = 'corpus:tools/oracle/lib/mining_seeds.rb'
  GENERATED = /^source: (spec-mined:|#{Regexp.escape(SEED_SOURCE)}$)/

  Candidate = Struct.new(:yaml, :features, :description, :source, :target, keyword_init: true)

  # ---- recording ------------------------------------------------------------------

  class Store
    attr_reader :entries, :configs, :unusable

    def initialize
      @entries = [] # [class_name, normalized config, example]
      @configs = [] # [String content, example]
      @unusable = Hash.new(0)
    end
  end

  class << self
    attr_accessor :store, :gitlab_dir

    def internal?(path)
      path.start_with?("#{gitlab_dir}/lib/", "#{gitlab_dir}/ee/lib/", "#{gitlab_dir}/gems/")
    end

    # True when the nearest caller outside this file is a spec (or MiniSpec), not GitLab's
    # own code building a nested entry or running a processor.
    def from_spec?
      loc = caller_locations(2, 12).find { |l| l.path != __FILE__ && l.label != 'new' && !l.path.end_with?('/class.rb') }
      loc && !internal?(loc.path)
    end

    # A plain Ruby value: String keys, no Symbols, nothing but Hash/Array/scalars. nil
    # when the value holds something a YAML file cannot carry (a double, a Proc, ...).
    def plain(value)
      case value
      when Hash
        h = {}
        value.each do |k, v|
          return nil unless k.is_a?(String) || k.is_a?(Symbol) || k.is_a?(Integer)

          pv = plain(v)
          return nil if pv == :unusable

          h[k.to_s] = pv
        end
        h
      when Array
        a = value.map { |v| plain(v) }
        a.include?(:unusable) ? :unusable : a
      when Symbol then value.to_s
      when String then value.valid_encoding? ? value.dup : :unusable
      when Integer, Float, true, false, nil then value
      else :unusable
      end
    end

    def capture_entry(klass, config)
      return unless klass.name&.start_with?(ENTRY)

      p = plain(config)
      return store.unusable[:entry] += 1 if p == :unusable

      store.entries << [klass.name.delete_prefix(ENTRY), p, MiniSpec.current_example]
    end

    def capture_config(content)
      return store.unusable[:config] += 1 unless content.is_a?(String) && content.valid_encoding?

      store.configs << [content.dup, MiniSpec.current_example]
    end
  end

  module NodeRecorder
    def initialize(config, **metadata, &block)
      Mining.capture_entry(self.class, config) if Mining.from_spec?
      super
    end
  end

  # Entries with strategies (Retry, Policy, Need, Service, ...) are delegators that build
  # their real entry inside GitLab's code, so the spec's own call is the one to record.
  module SimplifiableRecorder
    def initialize(config, **metadata, &block)
      Mining.capture_entry(self.class, config) if Mining.from_spec?
      super
    end
  end

  module ProcessorRecorder
    def initialize(config_content, *rest, **kw)
      Mining.capture_config(config_content) if Mining.from_spec?
      super
    end
  end

  def self.install!(gitlab_dir)
    self.gitlab_dir = gitlab_dir
    self.store = Store.new
    Gitlab::Config::Entry::Node.prepend(NodeRecorder)
    Gitlab::Config::Entry::Simplifiable.prepend(SimplifiableRecorder)
    Gitlab::Ci::YamlProcessor.prepend(ProcessorRecorder)
    Gitlab::Ci::Config.prepend(ProcessorRecorder)
  end

  # ---- wrapping an entry-level input into a whole configuration ----------------------

  S = 'echo' # the script every wrapped job carries
  def self.job(key, c) = { 'job' => { 'script' => S, key => c } }
  def self.root(key, c) = { key => c, 'job' => { 'script' => S } }

  # Entry class (below Gitlab::Ci::Config::Entry::) -> [core id suffix or nil (later), wrappers].
  WRAP = {
    'Root' => ['root', [->(c) { c }]],
    'Jobs' => ['job', [->(c) { c }]],
    'Job' => ['job', [->(c) { { 'job' => c } }]],
    'Processable' => ['job', [->(c) { { 'job' => c } }]],
    'Hidden' => ['hidden-job', [->(c) { { '.hidden' => c } }]],
    'Default' => ['default', [->(c) { { 'default' => c, 'job' => { 'script' => S } } }]],
    'Stages' => ['stages', [->(c) { root('stages', c) }]],
    'Stage' => ['stage', [->(c) { job('stage', c) }]],
    'Workflow' => ['workflow', [->(c) { root('workflow', c) }]],
    'Workflow::Rules' => ['workflow', [->(c) { root('workflow', { 'rules' => c }) }]],
    'AutoCancel' => ['workflow', [->(c) { root('workflow', { 'auto_cancel' => c }) }]],
    'Variables' => ['variables', [->(c) { root('variables', c) }, ->(c) { job('variables', c) }]],
    'Variable' => ['variables', [->(c) { root('variables', { 'VAR' => c }) }, ->(c) { job('variables', { 'VAR' => c }) }]],
    'Inherit' => ['inherit', [->(c) { job('inherit', c) }]],
    'Inherit::Default' => ['inherit', [->(c) { job('inherit', { 'default' => c }) }]],
    'Inherit::Variables' => ['inherit', [->(c) { job('inherit', { 'variables' => c }) }]],
    'Image' => ['image', [->(c) { job('image', c) }, ->(c) { root('image', c) }]],
    'PullPolicy' => ['image', [->(c) { job('image', { 'name' => 'img', 'pull_policy' => c }) }]],
    'Port' => ['image', [->(c) { job('image', { 'name' => 'img', 'ports' => [c] }) }]],
    'Ports' => ['image', [->(c) { job('image', { 'name' => 'img', 'ports' => c }) }]],
    'Services' => ['services', [->(c) { job('services', c) }, ->(c) { root('services', c) }]],
    'Service' => ['services', [->(c) { job('services', [c]) }]],
    'Cache' => ['cache', [->(c) { job('cache', c) }, ->(c) { root('cache', c) }]],
    'Caches' => ['cache', [->(c) { job('cache', c) }]],
    'Key' => ['cache', [->(c) { job('cache', { 'key' => c, 'paths' => ['p'] }) }]],
    'Prefix' => ['cache', [->(c) { job('cache', { 'key' => { 'prefix' => c, 'files' => ['f'] }, 'paths' => ['p'] }) }]],
    'Files' => ['cache', [->(c) { job('cache', { 'key' => { 'files' => c }, 'paths' => ['p'] }) }]],
    'Artifacts' => ['artifacts', [->(c) { job('artifacts', c) }]],
    'Paths' => ['artifacts', [->(c) { job('artifacts', { 'paths' => c }) }]],
    'Reports' => ['artifacts', [->(c) { job('artifacts', { 'reports' => c }) }]],
    'Reports::CoverageReport' => ['artifacts', [->(c) { job('artifacts', { 'reports' => { 'coverage_report' => c } }) }]],
    'Environment' => ['environment', [->(c) { job('environment', c) }]],
    'Commands' => ['script', [->(c) { { 'job' => { 'script' => c } } }]],
    'Tags' => ['tags', [->(c) { job('tags', c) }]],
    'Timeout' => ['timeout', [->(c) { job('timeout', c) }]],
    'Retry' => ['retry', [->(c) { job('retry', c) }]],
    'Interruptible' => ['interruptible', [->(c) { job('interruptible', c) }]],
    'When' => ['when', [->(c) { job('when', c) }]],
    'AllowFailure' => ['allow-failure', [->(c) { job('allow_failure', c) }]],
    'Needs' => ['needs', [->(c) { job('needs', c) }]],
    'Need' => ['needs', [->(c) { job('needs', [c]) }]],
    'Rules' => ['rules', [->(c) { job('rules', c) }]],
    'Rules::Rule' => ['rules', [->(c) { job('rules', [c]) }]],
    'Policy' => ['only-except', [->(c) { job('only', c) }, ->(c) { job('except', c) }]],
    # Slice 3 and later: recorded, tagged with the keyword's own id (LATER_JOB_FEATURE).
    'Bridge' => [nil, [->(c) { { 'bridge' => c } }]],
    'Release' => [nil, [->(c) { job('release', c) }]],
    'Pages' => [nil, [->(c) { job('pages', c) }]],
    'Publish' => [nil, [->(c) { job('publish', c) }]],
    'Hooks' => [nil, [->(c) { job('hooks', c) }]],
    'Coverage' => [nil, [->(c) { job('coverage', c) }]],
    'IdTokens' => [nil, [->(c) { job('id_tokens', c) }]],
    'Trigger' => [nil, [->(c) { { 'bridge' => { 'trigger' => c } } }]],
    'Kubernetes' => [nil, [->(c) { job('kubernetes', c) }]],
    'Product::Parallel' => [nil, [->(c) { job('parallel', c) }]],
    'Product::Matrix' => [nil, [->(c) { job('parallel', { 'matrix' => c }) }]]
  }.freeze

  # ---- classification of a whole configuration ----------------------------------------

  Verdict = Struct.new(:features, :skip, keyword_init: true)

  def self.job_hashes(doc)
    doc.each_with_object({}) { |(k, v), h| h[k] = v if v.is_a?(Hash) && !RESERVED_ROOT.include?(k.to_s) && !ROOT_DEFAULTS.include?(k.to_s) }
  end

  # Feature ids of the later-slice keywords a node uses.
  def self.later_features(node)
    case node
    when Hash
      node.flat_map { |k, v| (v.nil? ? [] : [LATER_JOB_FEATURE[k]].compact) + later_features(v) }.uniq
    when Array then node.flat_map { |v| later_features(v) }.uniq
    else []
    end
  end

  def self.unsymbolize(node)
    case node
    when Hash then node.to_h { |k, v| [k.is_a?(String) || k.is_a?(Symbol) ? k.to_s.delete_prefix(':') : k, unsymbolize(v)] }
    when Array then node.map { |v| unsymbolize(v) }
    else node
    end
  end

  # Features of a whole configuration, from the keywords it uses. nil when the case is not
  # for a core feature at all (a slice 3+ keyword, interpolation, YAML syntax).
  def self.classify(yaml)
    doc = begin
      YAML.safe_load(yaml, aliases: true, permitted_classes: [Symbol, Date, Time])
    rescue Psych::Exception, ArgumentError
      return Verdict.new(features: ['yaml.errors'])
    end
    return Verdict.new(features: ["#{CORE_PREFIX}.root"]) unless doc.is_a?(Hash)

    doc = unsymbolize(doc) # a spec's `{ rspec: {...} }` dumps as `:rspec:`; GitLab reads it as `rspec`
    return Verdict.new(skip: 'include') if doc.key?('include')
    return Verdict.new(features: ['header.spec']) if doc.key?('spec')
    return Verdict.new(features: ['interp.blocks']) if yaml.include?('$[[')

    jobs = job_hashes(doc)
    later = jobs.values.flat_map { |j| later_features(j) } + later_features(doc['default'])
    doc.each { |k, v| later << LATER_JOB_FEATURE[k] if LATER_JOB_FEATURE[k] && !ROOT_DEFAULTS.include?(k) && !RESERVED_ROOT.include?(k) && !v.is_a?(Hash) }
    return Verdict.new(features: later.uniq.sort) unless later.empty?

    ids = []
    ids << 'root'
    doc.each_key do |k|
      ids << (ROOT_FEATURE[k] || JOB_FEATURE[k]) if ROOT_FEATURE.key?(k) || ROOT_DEFAULTS.include?(k)
    end
    ids << 'default' if doc.key?('default')
    ids << 'inherit' if jobs.values.any? { |j| j.key?('inherit') } || doc['default'].is_a?(Hash) && doc['default'].key?('inherit')
    jobs.each do |name, job|
      ids << (name.to_s.start_with?('.') ? 'hidden-job' : 'job')
      job.each_key { |k| ids << JOB_FEATURE[k] if JOB_FEATURE.key?(k) }
    end
    if doc['default'].is_a?(Hash)
      doc['default'].each_key { |k| ids << JOB_FEATURE[k] if JOB_FEATURE.key?(k) }
    end
    ids = ids.compact.uniq.map { |i| "#{CORE_PREFIX}.#{i}" }
    ids << CORE_PREFIX
    ids << 'default.inheritance' if doc.key?('default')
    ids << 'inherit' if ids.delete('keyword.core.inherit')
    Verdict.new(features: ids.uniq)
  end

  # ---- candidates --------------------------------------------------------------------

  def self.dump(obj)
    YAML.dump(obj).delete_prefix("---\n").delete_prefix('--- ')
  end

  def self.describe(example)
    text = example.description.gsub(/\s+/, ' ').strip
    text = "#{text[0, 157]}..." if text.size > 160
    text.empty? ? 'Mined from a GitLab spec.' : "Mined from the GitLab spec example: #{text}"
  end

  def self.source_of(example)
    rel = example.file.delete_prefix("#{gitlab_dir}/")
    "spec-mined:#{rel}:#{example.line}"
  end

  # The seed cases, then every candidate of the recorded store, de-duplicated by content
  # (first wins; two seeds may share a configuration).
  def self.candidates
    out = seed_candidates
    seen = out.to_h { |c| [c.yaml, true] }
    add = lambda do |yaml, features, example, target|
      next if yaml.nil? || yaml.lines.any? { |l| l.match?(/\A-- .+ --\s*\z/) }

      key = yaml
      next if seen[key]

      seen[key] = true
      out << Candidate.new(yaml: yaml, features: features, description: describe(example), source: source_of(example), target: target)
    end
    skipped = Hash.new(0)

    store.entries.each do |klass, config, example|
      suffix, wrappers = WRAP[klass]
      unless wrappers
        skipped["entry #{klass}"] += 1
        next
      end
      wrappers.each do |w|
        yaml = dump(w.call(config))
        verdict = classify(yaml)
        if verdict.skip
          skipped[verdict.skip] += 1
          next
        end
        features =
          if %w[Root Jobs].include?(klass) then verdict.features
          elsif suffix.nil? || later_features(YAML.safe_load(yaml, aliases: true, permitted_classes: [Symbol, Date, Time])).any? then verdict.features
          else entry_features(suffix)
          end
        add.call(yaml, features, example, klass)
      end
    end

    store.configs.each do |content, example|
      verdict = classify(content)
      if verdict.skip
        skipped[verdict.skip] += 1
        next
      end
      add.call(content.end_with?("\n") || content.empty? ? content : "#{content}\n", verdict.features, example, 'YamlProcessor')
    end
    [out, skipped]
  end

  def self.seed_candidates
    MiningSeeds::ALL.map do |ids, description, yaml|
      features = ids.map { |i| %w[inherit default.inheritance].include?(i) ? i : "#{CORE_PREFIX}.#{i}" } + [CORE_PREFIX]
      Candidate.new(yaml: yaml, features: features, description: description, source: SEED_SOURCE, target: 'seed')
    end
  end

  # Errors that come from the logical validations (stage 8) or normalisation, not from the
  # entry tree: a case that records one belongs to a slice 3 feature, whatever keyword
  # produced the input.
  LOGIC = [
    [/does not exist; available stages are/, 'logic.stages'],
    [/needs duplicated|undefined (need|dependency):|need `.*` name is too long|is not defined in current or prior stages/, 'logic.needs'],
    [/on_stop job|use either .*:publish/, 'logic.environment'],
    [/circular dependencies/, 'logic.dag']
  ].freeze

  def self.logic_features(errors)
    LOGIC.filter_map { |re, id| id if errors.any? { |e| e.match?(re) } }
  end

  # Re-tags the newly recorded archives whose errors are logical ones; returns {path => ids}.
  def self.retag!(paths)
    moved = {}
    paths.each do |path|
      archive = Txtar.parse(File.binread(path))
      json = archive.files.find { |n, _| n.start_with?('expected/') && !n.include?('+ruby-') }&.last or next
      ids = logic_features(JSON.parse(json, max_nesting: false).fetch('errors'))
      next if ids.empty?

      archive.comment = archive.comment.sub(/^features: \[.*\]$/) { "features: [#{ids.join(', ')}]" }
      File.binwrite(path, Txtar.format(archive))
      moved[path] = ids
    end
    moved
  end

  # {feature id => [valid, invalid]} over recorded archives.
  def self.coverage(paths)
    cov = Hash.new { |h, k| h[k] = [0, 0] }
    paths.each do |path|
      archive = Txtar.parse(File.binread(path))
      json = archive.files.find { |n, _| n.start_with?('expected/') && !n.include?('+ruby-') }&.last or next
      valid = JSON.parse(json, max_nesting: false).fetch('valid')
      ids = archive.comment[/^features: \[(.*)\]$/, 1].split(', ')
      ids.each { |i| cov[i][valid ? 0 : 1] += 1 }
    end
    cov
  end

  # The ids of a case about one entry; the global `inherit` and `default.inheritance` ids
  # predate the keyword.core ones.
  def self.entry_features(suffix)
    case suffix
    when 'inherit' then ['inherit', CORE_PREFIX]
    when 'default' then ["#{CORE_PREFIX}.default", 'default.inheritance', CORE_PREFIX]
    else ["#{CORE_PREFIX}.#{suffix}", CORE_PREFIX]
    end
  end

  # The cases of dir that a run which wrote `keep` deletes: generated ones it did not
  # regenerate. The directory also holds hand-written cases, which are never stale.
  def self.stale(dir, keep)
    (Dir.glob(File.join(dir, '*.txtar')) - keep).select do |path|
      Txtar.parse(File.binread(path)).comment.match?(GENERATED)
    end
  end

  # Writes a candidate into dir and returns its path. A configuration that already has a
  # case keeps that case's file name, `features:` line and recordings: the ids are curated
  # once the case exists (`expr`, `normalize.*`: what the engine was blocked on), and
  # `oracle record` leaves recorded_at alone when GitLab's answer did not change.
  def self.write(dir, candidate)
    path = path_in(dir, candidate)
    text = archive(candidate)
    if File.exist?(path)
      old = Txtar.parse(File.binread(path))
      fresh = Txtar.parse(text)
      comment = fresh.comment.sub(/^features: .*$/) { old.comment[/^features: .*$/] }
      expected = old.files.select { |n, _| n.start_with?('expected/') }
      text = Txtar.format(Txtar::Archive.new(comment, expected.reduce(fresh.files) { |fs, m| Txtar.append(fs, m) }))
    end
    File.binwrite(path, text)
    path
  end

  # The file of a candidate: the generated case with the same content hash, whatever
  # feature id its name was made from, else a new name. A seed's name is always its own:
  # seeds of different features share a configuration.
  def self.path_in(dir, candidate)
    path = File.join(dir, "#{slug(candidate)}.txtar")
    return path if File.exist?(path) || candidate.source == SEED_SOURCE

    same = Dir.glob(File.join(dir, "*-#{content_hash(candidate.yaml)}.txtar")).sort
    same.find { |p| Txtar.parse(File.binread(p)).comment.match?(GENERATED) } || path
  end

  def self.content_hash(yaml) = Digest::SHA256.hexdigest(yaml)[0, 8]

  def self.slug(candidate)
    primary = candidate.features.find { |f| f.start_with?("#{CORE_PREFIX}.") }&.delete_prefix("#{CORE_PREFIX}.") || candidate.features.first
    "#{primary.tr('.', '-')}-#{content_hash(candidate.yaml)}"
  end

  def self.archive(candidate)
    <<~TXT.chomp + "\n-- .gitlab-ci.yml --\n#{candidate.yaml}"
      #{candidate.description}
      area: keywords
      features: [#{candidate.features.join(', ')}]
      source: #{candidate.source}
      -- case.yaml --
      mode: lint
    TXT
  end
end
