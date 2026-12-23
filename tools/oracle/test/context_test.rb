# frozen_string_literal: true

# The context of a dry_run case: what the recorder honours and what it refuses. No GitLab checkout.
#   ruby tools/oracle/test/context_test.rb

require 'minitest/autorun'
require 'open3'
require 'tmpdir'
require_relative '../lib/context'

# Which json ran: Ruby's default gem, or (oracle-recheck.yml, with -I) the one GitLab locks.
puts "json #{JSON::VERSION}"

class ContextTest < Minitest::Test
  PUSH = { 'source' => 'push', 'branch' => 'feature' }.freeze
  MR = { 'source' => 'merge_request_event', 'merge_request' => { 'iid' => 1, 'source_branch' => 'a', 'target_branch' => 'b' } }.freeze

  def context(**fields)
    doc = { 'schema' => OracleContext::SCHEMA, 'pipeline' => PUSH }.merge(fields.transform_keys(&:to_s))
    OracleContext.new(JSON.generate(doc), instance: { server_fqdn: 'localhost', full_path: 'g/p', sha: 'abc' },
      files: ['.gitlab-ci.yml', 'a'])
  end

  def test_refuses_what_the_recorder_cannot_be_in
    var = ->(**v) { { variables: [{ 'key' => 'A', 'value' => '1', 'origin' => 'project' }.merge(v.transform_keys(&:to_s))] } }
    {
      'schema' => { schema: 'v2' },
      'context.json' => { bogus: 1 },
      'server_fqdn' => { server_fqdn: 'gitlab.com' },
      'project' => { project: { 'id' => 1 } },
      'project.full_path' => { project: { 'full_path' => 'g/other' } },
      'project.sha' => { project: { 'sha' => 'def' } },
      'existing_files' => { existing_files: ['a'] },
      'pipeline' => { pipeline: nil },
      'pipeline.merge_request.event_type' => { pipeline: { **MR, 'merge_request' => { **MR['merge_request'], 'event_type' => 'merged_result' } } },
      'changed_paths' => { pipeline: { 'source' => 'push', 'tag' => 'v1' }, changed_paths: ['a'] },
      'changed_paths ' => { pipeline: { 'source' => 'schedule', 'branch' => 'main' }, changed_paths: ['a'] },
      # null: no diff, which a merge request always has.
      'changed_paths  ' => { pipeline: MR, changed_paths: nil },
      'variables[0]' => var.call(origin: nil),
      'variables[0] ' => var.call(origin: 'schedule'),
      'variables[0]  ' => var.call(origin: 'group', environment_scope: 'prod'),
      'variables[0]   ' => var.call(origin: 'predefined', key: 'CI_JOB_NAME'),
      'variables[0]     ' => var.call(origin: 'predefined', key: 'KUBECONFIG'),
      'variables    ' => { variables: var.call[:variables] * 2 },
      'variables[0]    ' => var.call(hidden: true)
    }.each do |field, fields|
      error = assert_raises(OracleContext::Refused, field) { context(**fields) }
      assert_includes error.message, "field #{field.strip.inspect}:"
    end
  end

  # The rows the tool's reader is tested on too (TestSharedContexts, internal/evalctx).
  ROWS = JSON.parse(File.read(File.join(__dir__, '../../../internal/evalctx/testdata/contexts.json'), encoding: 'UTF-8'))
  INSTANCE = { server_fqdn: 'localhost', full_path: 'gitlab-ci-tool/compat', sha: '0123456789abcdef0123456789abcdef01234567' }.freeze

  def test_shared_contexts
    ROWS.each do |row|
      error = begin
        OracleContext.new(row['raw'] || JSON.generate(row['context']), instance: INSTANCE, files: ['.gitlab-ci.yml'])
        nil
      rescue OracleContext::Refused => e
        e
      end
      refused = row['recorder'] == 'refuses' || row['syntax'] || row['refused'] && row['recorder'] != 'later'
      assert_equal !!refused, !error.nil?, "#{row['name']}: #{error&.message}"
      assert_includes error.message, row['refused'], row['name'] if error && row['refused']
    end
  end

  # The table is UTF-8 text, so it cannot hold these bytes: one U+FFFD each, as the tool reads them.
  def test_bytes_that_are_not_utf8
    raw = JSON.generate('schema' => OracleContext::SCHEMA, 'pipeline' => PUSH, 'inputs' => { 'a' => 'x?y' }).sub('?', "\xE2\x82".b.force_encoding('UTF-8'))
    c = OracleContext.new(raw, instance: INSTANCE, files: [])
    assert_equal "x\uFFFD\uFFFDy", c.inputs['a']
  end

  # What only GitLab's code can tell the recorder: with a checkout, its command refuses the case.
  def test_refused_once_gitlab_answered
    skip 'needs GITLAB_DIR, and the oracle\'s gems' unless ENV['GITLAB_DIR']
    late = ROWS.select { |row| row['recorder'] == 'later' }
    refute_empty late
    Dir.mktmpdir do |dir|
      late.each do |row|
        path = File.join(dir, 'case.txtar')
        File.write(path, "-- case.yaml --\nmode: dry_run\n-- context.json --\n#{JSON.generate(row['context'])}\n" \
                         "-- .gitlab-ci.yml --\ntest: {script: x}\n")
        out, status = Open3.capture2e(File.join(__dir__, '../oracle'), 'run', path)
        refute status.success?, row['name']
        assert_includes out, row['late'] || row['refused'], row['name']
      end
    end
  end

  def test_accepts_what_the_recorder_is
    c = context(server_fqdn: 'localhost', project: { 'full_path' => 'g/p', 'sha' => 'abc', 'kubernetes_active' => true }, existing_files: ['a', '.gitlab-ci.yml'])
    assert c.kubernetes_active
    assert_equal ['feature', 'main'], [c.ref, c.default_branch]
  end

  def test_trigger_payload
    trigger = { 'source' => 'trigger', 'branch' => 'main' }
    entry = ->(key, value) { { 'key' => key, 'value' => value, 'origin' => 'pipeline' } }
    keys = ->(source, *entries) { context(pipeline: { **trigger, 'source' => source }, variables: entries).pipeline_variables.map { |v| v['key'] } }
    assert_equal ['A', 'TRIGGER_PAYLOAD'], keys.call('trigger', entry.call('A', '1'))
    assert_equal ['TRIGGER_PAYLOAD'], keys.call('trigger', entry.call('TRIGGER_PAYLOAD', '{}'))
    assert_equal ['TRIGGER_PAYLOAD'], keys.call('pipeline')
    assert_empty keys.call('pipeline', entry.call('TRIGGER_PAYLOAD', nil))
    assert_empty keys.call('web')
    payload = context(pipeline: trigger, variables: [entry.call('A', '1')]).pipeline_variables.last
    assert_equal [{ 'id' => '1', 'ref' => 'main', 'variables' => { 'A' => '1' } }, true, true],
      [JSON.parse(payload['value']), *payload.values_at('file', 'raw')]
  end

  def test_what_changed
    assert_equal :unknown, context.changed_paths
    assert_equal ['a'], context(changed_paths: ['a']).changed_paths
    assert_nil context(pipeline: { 'source' => 'api', 'branch' => 'main' }).changed_paths
    assert_nil context(pipeline: { 'source' => 'push', 'tag' => 'v1' }).changed_paths
    assert_equal :unknown, context(pipeline: MR).changed_paths
  end

  def test_protection
    default = context
    assert_equal [false, true], %w[feature main].map { |b| default.protected_branch?(b) }
    assert context(pipeline: { **PUSH, 'ref_protected' => true }).protected_branch?('feature')
    refute context(pipeline: { **PUSH, 'branch' => 'main', 'ref_protected' => false }).protected_branch?('main')
    mr = context(pipeline: { **MR, 'ref_protected' => true })
    assert_equal [true, true, false], %w[a b c].map { |b| mr.protected_branch?(b) }
    tag = context(pipeline: { 'source' => 'push', 'tag' => 'v1', 'ref_protected' => true })
    assert_equal [true, false, false], [tag.protected_tag?('v1'), tag.protected_tag?('v2'), tag.protected_branch?('v1')]
    refute context(pipeline: { 'source' => 'push', 'tag' => 'v1' }).protected_tag?('v1')
  end
end
