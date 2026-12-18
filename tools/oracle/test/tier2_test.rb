# frozen_string_literal: true

# Unit tests of the tier-2 comparison on fake API responses: no Docker, no GitLab, no gems.
#   ruby tools/oracle/test/tier2_test.rb

require 'minitest/autorun'
require_relative '../lib/tier2'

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

  def test_yaml_syntax_compares_line_and_column_not_wording
    rec = { 'valid' => false, 'errors' => ['x'], 'yaml_error' => { 'line' => 2, 'column' => 3 } }
    ok = api('valid' => false, 'errors' => ['(<unknown>): other wording at line 2 column 3'])
    diffs, rules = Tier2.compare(kase(recording: rec), ok)
    assert_empty diffs
    assert_includes rules, 'yaml-syntax-category'
    bad = api('valid' => false, 'errors' => ['(<unknown>): wording at line 2 column 4'])
    assert_equal ['yaml_error'], Tier2.compare(kase(recording: rec), bad).first.map(&:field)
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

  def test_predefined_variables_explain_a_difference_only_when_mentioned
    files = { '.gitlab-ci.yml' => "job:\n  script: echo $CI_COMMIT_SHA\n" }
    diffs, rules = Tier2.compare(kase(files: files), api('merged_yaml' => 'other'))
    assert_empty diffs
    assert_equal ['predefined-variables'], rules
    assert_equal ['merged_yaml'], Tier2.compare(kase, api('merged_yaml' => 'other')).first.map(&:field)
  end

  def test_ruby_version_rule_is_narrow
    # Hash#inspect spacing, only when it is the whole difference.
    k = kase(recording: { 'valid' => false, 'errors' => ['!reference {"b" => "c"} is not valid'] })
    diffs, rules = Tier2.compare(k, api('valid' => false, 'errors' => ['!reference {"b"=>"c"} is not valid']))
    assert_empty diffs
    assert_equal ['ruby-version'], rules
    refute_empty Tier2.compare(k, api('valid' => false, 'errors' => ['!reference {"b"=>"d"} is not valid'])).first
    # Psych 5.2 quotes Y and N in merged_yaml.
    k = kase(recording: { 'merged_yaml' => "---\np: \"Y\"\nq: 'yes'\n" })
    assert_empty Tier2.compare(k, api('merged_yaml' => "---\np: Y\nq: 'yes'\n")).first
    refute_empty Tier2.compare(k, api('merged_yaml' => "---\np: Y\nq: yes\n")).first
    # Psych 5.1 raises on 0x_ : the whole file is invalid; not for any other file.
    files = { '.gitlab-ci.yml' => "p: 0x_\n" }
    k = kase(files: files, recording: { 'valid' => false, 'merged_yaml' => '---', 'errors' => ['jobs p config should implement'] })
    diffs, rules = Tier2.compare(k, api('valid' => false, 'errors' => ['Invalid YAML syntax'], 'merged_yaml' => nil, 'includes' => nil))
    assert_empty diffs
    assert_includes rules, 'ruby-version'
    k = kase(recording: { 'errors' => ['x'] })
    refute_empty Tier2.compare(k, api('valid' => false, 'errors' => ['Invalid YAML syntax'])).first
  end

  def test_decode_turns_symbols_into_strings
    assert_equal [{ 'type' => 'local' }], Tier2.decode([{ 'type' => { '$sym' => 'local' } }])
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
  end

  def test_addresses_and_settings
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
