# frozen_string_literal: true

# Unit tests of the tier-2 comparisons on fake answers: no Docker, no GitLab, no gems. The
# repositories of the pipeline creation cases are real ones, made with git.
#   ruby tools/oracle/test/tier2_test.rb

require 'minitest/autorun'
require_relative '../lib/tier2'
require_relative '../lib/tier2_dry_run'

class Tier2Test < Minitest::Test
  def kase(files: { '.gitlab-ci.yml' => "job:\n  script: x\n" }, mode: 'lint', recording: {}, **extra)
    rec = { 'valid' => true, 'errors' => [], 'warnings' => [], 'yaml_error' => nil,
            'merged_yaml' => "---\njob: {}\n", 'includes' => [] }.merge(recording)
    Tier2::Case.new(name: 'a/b.txtar', files: files, entry: '.gitlab-ci.yml', mode: mode, settings: {},
                    feature_flags: {}, variables: {}, recording: rec, **extra)
  end

  def api(over = {})
    { 'valid' => true, 'errors' => [], 'warnings' => [], 'merged_yaml' => "---\njob: {}\n", 'includes' => [] }.merge(over)
  end

  def test_identical_is_clean
    diffs, rules = Tier2.compare(kase, api)
    assert_empty diffs
    assert_empty rules
  end

  def test_each_compared_field_is_checked
    { 'valid' => false, 'errors' => ['x'], 'warnings' => ['w'], 'merged_yaml' => 'other' }.each do |f, v|
      diffs, = Tier2.compare(kase, api(f => v))
      assert_equal [f], diffs.map(&:field), f
    end
  end

  def test_jobs_are_not_compared
    diffs, = Tier2.compare(kase, api('jobs' => [{ 'name' => 'x' }]))
    assert_empty diffs
  end

  def test_missing_recording_is_unexplained
    k = kase
    k.recording = nil
    assert_equal ['recording'], Tier2.compare(k, api).first.map(&:field)
  end

  STAMP = { 'psych' => '5.1.2', 'libyaml' => '0.2.5' }.freeze

  def syntax_kase
    kase(recording: { 'valid' => false, 'errors' => ['(<unknown>): wording at line 2 column 3'],
                      'yaml_error' => { 'line' => 2, 'column' => 3 }, 'merged_yaml' => nil, 'stamp' => STAMP })
  end

  def syntax_api(error) = api('valid' => false, 'errors' => [error], 'merged_yaml' => nil)

  def test_yaml_syntax_text_is_exact_unless_versions_are_known_to_differ
    [{}, STAMP].each do |instance|
      assert_empty Tier2.compare(syntax_kase, syntax_api('(<unknown>): wording at line 2 column 3'), instance).first
      diffs, rules = Tier2.compare(syntax_kase, syntax_api('(<unknown>): other at line 2 column 3'), instance)
      assert_equal ['errors'], diffs.map(&:field)
      assert_empty rules
    end
  end

  def test_yaml_syntax_compares_line_and_column_under_another_libyaml
    instance = STAMP.merge('libyaml' => '0.2.2')
    diffs, rules = Tier2.compare(syntax_kase, syntax_api('(<unknown>): other at line 2 column 3'), instance)
    assert_empty diffs
    assert_equal ['yaml-syntax-other-version (libyaml: instance 0.2.2, recording 0.2.5)'], rules
    bad = syntax_api('(<unknown>): wording at line 2 column 4')
    assert_equal ['yaml_error'], Tier2.compare(syntax_kase, bad, instance).first.map(&:field)
  end

  def test_instance_versions_are_read_from_the_runner_output
    assert_equal STAMP, Tier2.versions("warning: x\ntoken-ok psych=5.1.2 libyaml=0.2.5\n")
    assert_nil Tier2.versions("token-ok\n")
  end

  def test_warnings_are_capped_at_25
    many = (1..30).map(&:to_s)
    diffs, rules = Tier2.compare(kase(recording: { 'warnings' => many }), api('warnings' => many.first(25)))
    assert_empty diffs
    assert_equal ['warnings-cap'], rules
  end

  def test_include_type_and_instance_identity
    t1 = [{ 'type' => 'project', 'location' => 'a.yml', 'blob' => 'http://localhost/p/-/blob/0123/a.yml',
            'raw' => 'r', 'extra' => {}, 'context_project' => 'gitlab-ci-tool/compat', 'context_sha' => '0123' }]
    t2 = [{ 'type' => 'file', 'location' => 'a.yml', 'blob' => 'http://localhost:8929/root/tier2/-/blob/ff/a.yml',
            'raw' => 'R', 'extra' => {}, 'context_project' => 'root/tier2', 'context_sha' => 'ff' }]
    diffs, rules = Tier2.compare(kase(recording: { 'includes' => t1 }), api('includes' => t2))
    assert_empty diffs
    assert_equal %w[include-type-file include-instance-identity], rules
    t2[0]['location'] = 'b.yml'
    assert_equal ['includes'], Tier2.compare(kase(recording: { 'includes' => t1 }), api('includes' => t2)).first.map(&:field)
    t2[0]['location'] = 'a.yml'
    t2[0]['blob'] = nil
    assert_equal ['includes'], Tier2.compare(kase(recording: { 'includes' => t1 }), api('includes' => t2)).first.map(&:field)
  end

  def test_pipeline_mode_drops_the_wrapper_include
    wrapper = { 'type' => 'local', 'location' => '.gitlab-ci.yml', 'blob' => 'b', 'raw' => 'r', 'extra' => {},
                'context_project' => 'p', 'context_sha' => 's' }
    diffs, rules = Tier2.compare(kase(mode: 'pipeline'), api('includes' => [wrapper]))
    assert_empty diffs
    assert_equal ['pipeline-wrapper-include'], rules
    assert_equal ['includes'], Tier2.compare(kase(mode: 'lint'), api('includes' => [wrapper])).first.map(&:field)
  end

  def test_the_tag_of_the_rails_environment_on_a_string_is_left_out
    plain = "---\nproduction:\n  script: x\n"
    tagged = "---\n!ruby/string:ActiveSupport::EnvironmentInquirer production:\n  script: x\n"
    diffs, rules = Tier2.compare(kase(recording: { 'merged_yaml' => plain }), api('merged_yaml' => tagged))
    assert_empty diffs
    assert_equal ['rails-env-key-tag'], rules
    # the string itself is still compared
    other = tagged.sub('production:', 'staging:')
    assert_equal ['merged_yaml'], Tier2.compare(kase(recording: { 'merged_yaml' => plain }), api('merged_yaml' => other)).first.map(&:field)
  end

  def test_predefined_variables_explain_a_difference_only_when_mentioned
    files = { '.gitlab-ci.yml' => "include: \"$CI_PROJECT_DIR/a.yml\"\njob:\n  script: x\n" }
    diffs, rules = Tier2.compare(kase(files: files), api('merged_yaml' => 'other'))
    assert_empty diffs
    assert_equal ['predefined-variables'], rules
    assert_equal ['merged_yaml'], Tier2.compare(kase, api('merged_yaml' => 'other')).first.map(&:field)
    # without an include, a mention of a predefined variable excuses nothing
    single = { '.gitlab-ci.yml' => "job:\n  script: echo $CI_COMMIT_SHA\n" }
    assert_equal ['merged_yaml'], Tier2.compare(kase(files: single), api('merged_yaml' => 'other')).first.map(&:field)
  end

  def test_decode_turns_symbols_into_strings
    assert_equal [{ 'type' => 'local' }], Tier2.decode([{ 'type' => { '$sym' => 'local' } }])
  end

  # What the API's JSON gives of a !!binary value: include/extra-symbol-binary (among the extra
  # keys), inputs/binary-value (an input), include/reference-in-extra-keys (in a !reference).
  def test_decode_turns_binary_strings_into_text
    { { 'bar' => { '$bytes' => 'w6k=' } } => { 'bar' => 'é' },
      { 'inputs' => { 'x' => { '$bytes' => 'w6k=' } } } => { 'inputs' => { 'x' => 'é' } },
      { 'note' => { 'data' => { 'tag' => '!reference', 'seq' => ['a', { '$bytes' => 'w6k=' }] } } } =>
        { 'note' => { 'data' => { 'tag' => '!reference', 'seq' => %w[a é] } } } }.each do |recorded, answered|
      k = kase(recording: { 'includes' => Tier2.decode([{ 'type' => { '$sym' => 'local' }, 'extra' => recorded }]) })
      assert_empty Tier2.compare(k, api('includes' => [{ 'type' => 'local', 'extra' => answered }])).first
      assert_equal ['includes'], Tier2.compare(k, api('includes' => [{ 'type' => 'local', 'extra' => {} }])).first.map(&:field)
    end
  end

  def test_requests
    assert_equal false, Tier2.request_for(kase).needs_repo
    assert_equal true, Tier2.request_for(kase(files: { '.gitlab-ci.yml' => "include: a.yml\n" })).needs_repo
    r = Tier2.request_for(kase(mode: 'pipeline'))
    assert_equal true, r.needs_repo
    assert_equal({ 'include' => [{ 'local' => '.gitlab-ci.yml' }] }, YAML.safe_load(r.content))
  end

  def test_skip_rules
    assert_nil Tier2.skip_rule(kase)
    assert_equal 'skip-instance-includes',
                 Tier2.skip_rule(kase(files: { '.gitlab-ci.yml' => "include:\n  - remote: https://x/y.yml\n" }))
    assert_equal 'skip-invalid-utf8', Tier2.skip_rule(kase(files: { '.gitlab-ci.yml' => "a: \xff".b }))
    k = kase
    k.variables = { 'A' => 'b' }
    assert_equal 'skip-case-environment', Tier2.skip_rule(k)
    assert_equal 'skip-case-environment', Tier2.skip_rule(kase(external: "changes: [a]\n"))
    assert_equal 'skip-dry-run', Tier2.skip_rule(kase(mode: 'dry_run'))
  end

  # A recorded crash of GitLab is asked of the pipeline simulation, and its id is not compared.
  def test_undefined_error
    rec = { 'valid' => false, 'errors' => ['Undefined error (0000)'], 'merged_yaml' => nil, 'includes' => nil }
    answer = api('valid' => false, 'errors' => ['Undefined error (01MAFT)'], 'merged_yaml' => nil, 'includes' => nil)
    k = kase(mode: 'pipeline', recording: rec)
    assert_nil Tier2.skip_rule(k)
    assert_equal true, Tier2.request_for(k).dry_run
    assert_equal false, Tier2.request_for(kase(mode: 'pipeline')).dry_run
    assert_equal [[], ['undefined-error-id']], Tier2.compare(k, answer)
    ['x', 'Undefined error (01MAFT) more'].each do |other|
      assert_equal ['errors'], Tier2.compare(k, answer.merge('errors' => [other])).first.map(&:field), other
    end
    # GitLab refuses the URL before any request; what the instance lacks keeps a case out.
    k.files = { '.gitlab-ci.yml' => "include:\n  - remote: https://x/a b.yml\n" }
    assert_nil Tier2.skip_rule(k)
    k.variables = { 'A' => 'b' }
    assert_equal 'skip-undefined-error', Tier2.skip_rule(k)
  end

  def test_addresses_and_settings
    list = kase(recording: { 'errors' => ['`[#<A::B:0xXXXXXXXX @data={:tag=>"a"}>]`'] }) # yaml/reference-in-include-local-list
    assert_empty Tier2.compare(list, api('errors' => ['`[#<A::B:0x00007f5306265830 @data={:tag=>"a"}>]`'])).first
    k = kase(recording: { 'errors' => ['x #<foo::bar:0xXXXXXXXX>'], 'valid' => true })
    diffs, = Tier2.compare(k, api('errors' => ['x #<foo::bar:0x00007f5306265830>']))
    assert_empty diffs
    k.mode = 'pipeline'
    k.settings = { 'ci_max_includes' => 2, 'max_yaml_depth' => 4 }
    assert_equal({ 'ci_max_includes' => 3, 'max_yaml_depth' => 4 }, Tier2.settings_for(k))
  end

  def test_escape
    assert_equal 'a%25b%0Ac', Tier2.escape("a%b\nc")
  end
end

class Tier2DryRunTest < Minitest::Test
  FILES = { '.gitlab-ci.yml' => "test: {script: x}\n", 'src/a é.go' => "package a\n" }.freeze
  JOB = { 'name' => 'test', 'stage' => 'test', 'when' => 'on_success', 'allow_failure' => false, 'failure_reason' => nil,
          'needs' => nil, 'start_in' => nil }.freeze
  NEED = { 'name' => 'lint', 'artifacts' => true, 'optional' => false }.freeze
  CREATED = { 'outcome' => 'created', 'errors' => [], 'jobs' => [JOB, JOB.merge('name' => 'lint')] }.freeze

  def setup
    # The image of oracle-test.yml has no git; oracle-tier2.yml runs this file where there is one.
    skip 'no git' unless ENV['PATH'].split(':').any? { |dir| File.executable?("#{dir}/git") }
  end

  def kase(context = {}, files: FILES, recording: { 'pipeline' => CREATED }, **extra)
    raw = JSON.generate({ schema: OracleContext::SCHEMA, pipeline: { source: 'push', branch: 'main' } }.merge(context))
    Tier2::Case.new(name: 'rules/a_b.txtar', files: files.merge('context.json' => raw), entry: '.gitlab-ci.yml', mode: 'dry_run',
                    settings: {}, feature_flags: {}, variables: {}, recording: recording, **extra)
  end

  # Yields git on a clone of the plan's bundle, as GitLab restores it.
  def with_clone(plan)
    Dir.mktmpdir do |dir|
      File.binwrite("#{dir}/bundle", plan['bundle'].unpack1('m0'))
      system('git', 'clone', '-q', '--mirror', "#{dir}/bundle", "#{dir}/repo", exception: true)
      yield(lambda { |*args| IO.popen(['git', '-C', "#{dir}/repo", '-c', 'core.quotePath=false', *args], &:read).force_encoding('UTF-8').lines.map(&:chomp) })
    end
  end

  def test_the_repository_says_what_the_context_says
    plan = Tier2DryRun.plan(kase({ project: { default_branch: 'trunk' }, changed_paths: ['src/a é.go', 'gone.txt'],
                                   diffs: { 'trunk' => ['docs/i.md'], 'refs/tags/v1' => [], 'nope' => nil } }))
    with_clone(plan) do |git|
      assert_equal %w[refs/heads/main refs/heads/trunk refs/tags/v1], git.call('for-each-ref', '--format=%(refname)')
      assert_equal ['refs/heads/trunk'], git.call('symbolic-ref', 'HEAD')
      assert_equal [plan['head']], git.call('rev-parse', 'main')
      assert_equal FILES.keys, git.call('ls-tree', '-r', '--name-only', 'main')
      assert_equal ['package a'], git.call('show', 'main:src/a é.go')
      changed = { plan['before'] => ['gone.txt', 'src/a é.go'], 'trunk' => ['docs/i.md'], 'v1' => [] }
      changed.each do |ref, paths|
        assert_equal paths, git.call('diff', '--name-only', ref, 'main'), ref
        assert_equal git.call('rev-parse', ref), git.call('merge-base', ref, 'main'), ref
      end
    end
  end

  def test_a_merge_request_changes_something_since_its_target
    mr = { source: 'merge_request_event', merge_request: { iid: 7, source_branch: 'feature', target_branch: 'main' } }
    { {} => [Tier2DryRun::UNSAID], { changed_paths: ['a'] } => ['a'], { changed_paths: [] } => [], { diffs: { main: ['b'] } } => ['b'] }
      .each do |facts, changed|
        plan = Tier2DryRun.plan(kase({ pipeline: mr }.merge(facts)))
        assert_nil plan['before']
        with_clone(plan) { |git| assert_equal changed, git.call('diff', '--name-only', 'main...feature') }
      end
  end

  def test_what_is_protected
    names = ->(pipeline) { Tier2DryRun.plan(kase({ pipeline: pipeline })).values_at('protected_branches', 'protected_tags') }
    assert_equal [['main'], []], names.call(source: 'push', branch: 'main')
    assert_equal [[], []], names.call(source: 'push', branch: 'main', ref_protected: false)
    assert_equal [%w[main release], []], names.call(source: 'push', branch: 'release', ref_protected: true)
    assert_equal [['main'], ['v1']], names.call(source: 'push', tag: 'v1', ref_protected: true)
  end

  def test_an_unchanged_case_keeps_its_project_and_a_changed_one_gets_another
    path = Tier2DryRun.plan(kase)['path']
    assert_match(/\Arules-a-b-\h{8}\z/, path)
    assert_equal path, Tier2DryRun.plan(kase)['path']
    refute_equal path, Tier2DryRun.plan(kase({ inputs: { a: 1 } }))['path']
    refute_equal path, Tier2DryRun.plan(kase(files: FILES.merge('.gitlab-ci.yml' => "test: {script: y}\n")))['path']
  end

  def test_open_merge_requests_of_a_pushed_branch
    path = Tier2DryRun::INSTANCE[:full_path]
    open = { variables: [{ key: 'CI_OPEN_MERGE_REQUESTS', value: "#{path}!9,#{path}!7", origin: 'predefined' }] }
    plan = Tier2DryRun.plan(kase(open))
    # The oldest first, as the project created them.
    assert_equal [7, 9], plan['open_merge_requests'].map { |mr| mr['iid'] }
    assert_equal({ 'iid' => 7, 'source_branch' => 'main', 'target_branch' => 'calibration/open-7' }, plan['open_merge_requests'].first)
    with_clone(plan) { |git| assert_includes git.call('for-each-ref', '--format=%(refname)'), 'refs/heads/calibration/open-9' }
    # The pipeline's own merge request is not opened twice, and a plan without any keeps its digest.
    own = { source: 'merge_request_event', merge_request: { iid: 7, source_branch: 'feature', target_branch: 'main' } }
    mine = Tier2DryRun.plan(kase({ pipeline: own }.merge(open)))
    assert_equal 7, mine['merge_request']['iid']
    assert_equal [9], mine['open_merge_requests'].map { |mr| mr['iid'] }
    only = { variables: [{ key: 'CI_OPEN_MERGE_REQUESTS', value: "#{path}!7", origin: 'predefined' }] }
    refute Tier2DryRun.plan(kase({ pipeline: own }.merge(only))).key?('open_merge_requests')
    refute Tier2DryRun.plan(kase).key?('open_merge_requests')
  end

  def test_what_the_container_cannot_be_put_in
    [kase(external: "remote: {}\n"), kase(files: { '.gitlab-ci.yml' => "test: {script: #{Tier2DryRun::INSTANCE[:sha]}}\n" }),
     kase.tap { |k| k.settings = { 'ci_max_includes' => 1 } }].each { |k| assert_raises(Tier2DryRun::NotBuildable) { Tier2DryRun.plan(k) } }
    # A context the recorder could not have accepted is a failure, not a case to leave out.
    assert_raises(OracleContext::Refused) { Tier2DryRun.plan(kase({ server_fqdn: 'gitlab.example.com' })) }
  end

  def test_every_difference_shows
    fields = lambda do |answer, k = kase|
      Tier2DryRun.compare(k, CREATED.merge(answer)).map(&:field)
    end
    assert_empty fields.call({})
    assert_equal ['outcome', 'errors', 'job test', 'job lint'], fields.call('outcome' => 'config_error', 'errors' => ['x'], 'jobs' => [])
    JOB.except('name').each_key { |f| assert_equal ["job test: #{f}"], fields.call('jobs' => [JOB.merge(f => 'other'), CREATED['jobs'][1]]), f }
    assert_equal ['job more'], fields.call('jobs' => CREATED['jobs'] + [JOB.merge('name' => 'more')])
    assert_equal ['order of the jobs'], fields.call('jobs' => CREATED['jobs'].reverse)
    assert_equal ['order of the jobs'], fields.call('jobs' => CREATED['jobs'] + [JOB]) # twice the same name
    assert_equal ['recording'], fields.call({}, kase(recording: {}))
  end

  def test_a_recorded_crash_is_the_error_the_service_raised
    crash = { 'outcome' => 'crash', 'errors' => ['ArgumentError: string contains null byte'], 'jobs' => [] }
    k = kase(recording: { 'pipeline' => crash })
    assert_equal crash, Tier2DryRun.crash(k, 'ArgumentError: string contains null byte (app/models/concerns/has_environment_scope.rb:47)')
    assert_nil Tier2DryRun.crash(k, 'ArgumentError: other (app/models/concerns/has_environment_scope.rb:47)')
    assert_nil Tier2DryRun.crash(kase, 'ArgumentError: string contains null byte (app/models/concerns/has_environment_scope.rb:47)')
    assert_equal %w[outcome errors], Tier2DryRun.compare(k, crash.merge('outcome' => 'config_error', 'errors' => ['x'])).map(&:field)
  end

  def test_only_the_id_of_the_catch_all_error_is_not_compared
    crash = { 'outcome' => 'config_error', 'errors' => ["Undefined error (#{'0' * 26})"], 'jobs' => [] }
    fields = ->(error) { Tier2DryRun.compare(kase(recording: { 'pipeline' => crash }), crash.merge('errors' => [error])).map(&:field) }
    assert_empty fields.call('Undefined error ()')
    assert_empty fields.call('Undefined error (01JG2Z0V8T5M3N4P6Q7R8S9TAB)')
    assert_equal ['errors'], fields.call('Undefined error (not an id)')
    assert_equal ['errors'], fields.call('x: Undefined error ()')
  end

  def test_each_difference_of_a_need_shows
    recorded = { 'pipeline' => CREATED.merge('jobs' => [JOB.merge('needs' => [NEED, NEED.merge('name' => 'b')])]) }
    fields = ->(needs) { Tier2DryRun.compare(kase(recording: recorded), CREATED.merge('jobs' => [JOB.merge('needs' => needs)])).map(&:field) }
    other = NEED.merge('name' => 'b')
    assert_empty fields.call([NEED, other])
    [nil, [], [NEED], [other, NEED], [NEED, other.merge('optional' => true)], [NEED, other.merge('artifacts' => false)], [NEED, other.except('optional')]]
      .each { |needs| assert_equal ['job test: needs'], fields.call(needs), needs.inspect }
  end

  # Null is an answer; no answer is not, whichever side lacks it.
  def test_a_field_gitlab_does_not_give_is_a_difference
    diffs = lambda do |recorded, answered|
      Tier2DryRun.compare(kase(recording: { 'pipeline' => CREATED.merge('jobs' => [recorded]) }), CREATED.merge('jobs' => [answered]))
                 .map { |d| [d.field, d.tier1, d.tier2] }
    end
    Tier2DryRun::JOB_FIELDS.each do |f|
      assert_equal [["job test: #{f}", JOB[f], '(not given)']], diffs.call(JOB, JOB.except(f))
      assert_equal [["job test: #{f}", '(not given)', JOB[f]]], diffs.call(JOB.except(f), JOB)
      assert_equal [["job test: #{f}", '(not given)', '(not given)']], diffs.call(JOB.except(f), JOB.except(f))
    end
  end

  # The part of the service's file that reads a job, on stand-ins for GitLab's records.
  def test_what_the_service_reads_of_a_job
    service = File.read(File.join(__dir__, '../lib/tier2_dry_run_service.rb'))
    reader = Class.new { class_eval(service[/^def job_answer.*?^end$/m]) }.new
    need = Struct.new(:name, :artifacts, :optional)
    job = Struct.new(:name, :when, :allow_failure, :failure_reason, :needs, :scheduling_type, :temp_job_definition) { def failed? = false }
    answer = lambda do |needs, scheduling_type, config|
      definition = Struct.new(:config).new(config) if config
      made = job.new('test', 'on_success', false, 'unknown_failure', needs, scheduling_type, definition)
      JSON.parse(JSON.generate(reader.job_answer(Struct.new(:name).new('test'), made)))
    end
    assert_equal JOB, answer.call([], 'stage', { options: {} })
    assert_equal JOB.merge('needs' => [], 'start_in' => '1 day'), answer.call([], 'dag', { options: { start_in: '1 day' } })
    assert_equal JOB.merge('needs' => [NEED]), answer.call([need.new('lint', true, false)], 'stage', { options: {} })
    assert_equal JOB.except('needs'), answer.call([], nil, { options: {} })
    [nil, {}].each { |config| assert_equal JOB.except('start_in'), answer.call([], 'stage', config) }
  end
end
