# frozen_string_literal: true

# The context of a dry_run case: what the recorder honours and what it refuses. No GitLab checkout.
#   ruby tools/oracle/test/context_test.rb

require 'minitest/autorun'
require_relative '../lib/context'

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
      'variables' => var.call(origin: nil),
      'variables ' => var.call(origin: 'schedule'),
      'variables  ' => var.call(origin: 'group', environment_scope: 'prod'),
      'variables   ' => var.call(origin: 'predefined', key: 'CI_JOB_NAME'),
      'variables    ' => { variables: var.call[:variables] * 2 },
      'variables     ' => var.call(hidden: true)
    }.each do |field, fields|
      error = assert_raises(OracleContext::Refused, field) { context(**fields) }
      assert_includes error.message, "field #{field.strip.inspect}:"
    end
  end

  def test_accepts_what_the_recorder_is
    c = context(server_fqdn: 'localhost', project: { 'full_path' => 'g/p', 'sha' => 'abc', 'kubernetes_active' => true }, existing_files: ['a', '.gitlab-ci.yml'])
    assert c.kubernetes_active
    assert_equal ['feature', 'main'], [c.ref, c.default_branch]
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
