# frozen_string_literal: true

# Which Ruby errors the recorder takes for a crash of GitLab, and which for a gap of its own;
# and the cause of the tag tier 2 leaves out of merged_yaml.
# Needs the checkout and the installed gems (tools/oracle/setup), once per pinned Ruby:
#   GITLAB_DIR=<checkout> ruby tools/oracle/test/runner_test.rb

require 'json'
require 'minitest/autorun'
require 'open3'
require 'rbconfig'
require 'tmpdir'

class RunnerTest < Minitest::Test
  def test_a_crash_of_release_is_recorded
    ['release: v1', 'release: false', 'release: {tag_name: v1, description: d, ref: 1}'].each do |keyword|
      out, status = run_job(keyword)
      assert status.success?, "#{keyword}: #{out}"
      assert_includes out, "Undefined error (#{'0' * 26})", keyword
    end
  end

  def test_a_crash_on_a_trigger_include_job_is_recorded
    out, status = run_job('trigger: {include: [{job: 1.0}]}', script: false)
    assert status.success?, out
    assert_includes out, "Undefined error (#{'0' * 26})"
  end

  def test_a_crash_on_input_options_or_an_include_is_recorded
    ["x: 1}\ninclude: {local: a.yml, rules: [null]}\nb: {script: echo", 'inputs: {a: {default: 1, options: 1.5}}', "x: 1}\ninclude: [\"\\0.yml\"]\nb: {script: echo"].each do |keyword|
      out, status = run_job(keyword)
      assert status.success?, "#{keyword}: #{out}"
      assert_includes out, "Undefined error (#{'0' * 26})", keyword
    end
  end

  # Only from the query for the scoped variables, and only as the outcome `crash`.
  def test_a_null_byte_in_an_environment_name_is_a_crash
    Dir.mktmpdir do |dir|
      path = File.join(dir, 'case.txtar')
      File.write(path, <<~TXTAR)
        -- case.yaml --
        mode: dry_run
        -- context.json --
        {"schema": "gitlab-ci-tool/context/v1", "pipeline": {"source": "push", "branch": "main"}}
        -- .gitlab-ci.yml --
        variables: {E: "a\\0b"}
        job: {script: echo, environment: $E}
      TXTAR
      out, status = Open3.capture2e(RbConfig.ruby, File.join(__dir__, '../oracle'), 'run', path)
      assert status.success?, out
      assert_includes out, '"outcome": "crash"'
      assert_includes out, '"ArgumentError: string contains null byte"'
    end
  end

  # The CI Lint has no answer there, and record says where GitLab raised.
  def test_a_crash_in_mode_lint_is_refused_with_its_place
    Dir.mktmpdir do |dir|
      File.write(File.join(dir, 'a.txtar'), "-- case.yaml --\nmode: lint\n-- .gitlab-ci.yml --\njob: {script: echo, release: v1}\n")
      out, status = Open3.capture2e(RbConfig.ruby, File.join(__dir__, '../oracle'), 'record', '--this-ruby', dir)
      refute status.success?, out
      assert_match(%r{^error .*a\.txtar \(lib/gitlab/ci/config/entry/release\.rb:\d+\): OracleRunner::CaseError: mode lint has no answer where GitLab crashes: TypeError}, out)
    end
  end

  # The same classes, from the YAML loader.
  def test_the_same_error_from_another_file_is_refused
    { 'x: !!float ~' => 'TypeError', 'x: !!omap [a]' => 'NoMethodError' }.each do |keyword, error|
      out, status = run_job(keyword)
      refute status.success?, "#{keyword}: #{out}"
      assert_includes out, "(#{error})", keyword
      refute_includes out, 'Undefined error', keyword
    end
  end

  # Why a real instance can tag a job named `production` in merged_yaml (tier 2, rule
  # rails-env-key-tag): a Symbol keeps the string it was first made from, its class included,
  # and deep_stringify_keys makes a key of that string (Symbol#name). Rails.env is of such a class.
  def test_a_symbol_made_from_a_subclass_of_string_tags_the_key_of_merged_yaml
    Dir.mktmpdir do |dir|
      path = File.join(dir, 'case.txtar')
      File.write(path, "-- case.yaml --\nmode: lint\n-- .gitlab-ci.yml --\nproduction: {script: echo}\nb: {script: echo, needs: [production], variables: {production: x}}\n")
      preload = File.join(dir, 'preload.rb')
      File.write(preload, "class EnvName < String; end\n$held = EnvName.new('production').to_sym\n")
      plain, tagged = [{}, { 'RUBYOPT' => "-r#{preload}" }].map do |env|
        out, status = Open3.capture2e(env, RbConfig.ruby, File.join(__dir__, '../oracle'), 'run', path)
        assert status.success?, out
        JSON.parse(out).except('stamp')
      end
      assert_includes plain['merged_yaml'], "\nproduction:\n"
      assert_equal plain['merged_yaml'].gsub('production: ', '!ruby/string:EnvName production: ')
                                       .sub("\nproduction:\n", "\n!ruby/string:EnvName production:\n"), tagged['merged_yaml']
      assert_equal plain.except('merged_yaml'), tagged.except('merged_yaml')
    end
  end

  private

  def run_job(keyword, script: true)
    Dir.mktmpdir do |dir|
      path = File.join(dir, 'case.txtar')
      File.write(path, "-- case.yaml --\nmode: pipeline\n-- .gitlab-ci.yml --\njob: {#{'script: echo, ' if script}#{keyword}}\n")
      Open3.capture2e(RbConfig.ruby, File.join(__dir__, '../oracle'), 'run', path)
    end
  end
end
