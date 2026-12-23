# frozen_string_literal: true

# Unit tests of the drift comparisons on made-up trees: ruby tools/oracle/test/drift_test.rb
require 'fileutils'
require 'minitest/autorun'
require 'tmpdir'
require_relative '../lib/drift'

class DriftTest < Minitest::Test
  def setup
    @dir = Dir.mktmpdir
    @old = File.join(@dir, 'old')
    @new = File.join(@dir, 'new')
    FileUtils.mkdir_p([@old, @new])
  end

  def teardown
    FileUtils.rm_rf(@dir)
  end

  def put(tree, name, body)
    path = File.join(tree, name)
    FileUtils.mkdir_p(File.dirname(path))
    File.write(path, body)
  end

  def test_latest_tag_and_pin
    remote = "1 refs/tags/v19.9.0-ee\n2 refs/tags/v19.10.0-ee\n3 refs/tags/v19.10.0-ee^{}\n4 refs/tags/v20.0.0-rc1-ee\n"
    assert_equal 'v19.10.0-ee', Drift.latest_tag(remote)
    assert_equal '3', Drift.tag_commits(remote)['v19.10.0-ee']
    pin = Drift.move_pin("version: \"1.0.0\"\ntag: v1.0.0-ee\ncommit: abc\nedition: ee\n", 'v19.10.0-ee', '3')
    assert_equal "version: \"19.10.0\"\ntag: v19.10.0-ee\ncommit: 3\nedition: ee\n", pin
    assert_raises(ArgumentError) { Drift.move_pin('', 'main', '3') }
  end

  def test_mapped_ruby
    put(@old, 'map.yaml', <<~YAML)
      note: "a: b: c"
          - path: lib/a.rb
          - path: gem:x-1.0/lib/x.rb
          - path: app/b.json
    YAML
    assert_equal ['lib/a.rb'], Drift.mapped_ruby(File.join(@old, 'map.yaml'))
    refute_empty Drift.mapped_ruby(File.expand_path('../../../docs/upstream-map.yaml', __dir__))
  end

  def test_added_files
    put(@old, 'lib/gitlab/ci/a.rb', '')
    put(@new, 'lib/gitlab/ci/a.rb', '')
    put(@new, 'lib/gitlab/ci/b.rb', '')
    put(@new, 'ee/lib/ee/gitlab/ci/c.rb', '')
    put(@new, 'lib/gitlab/ci/templates/T.gitlab-ci.yml', '')
    assert_equal %w[ee/lib/ee/gitlab/ci/c.rb lib/gitlab/ci/b.rb lib/gitlab/ci/templates/T.gitlab-ci.yml],
                 Drift.added_files(@old, @new).sort
  end

  def test_flags
    put(@old, 'lib/gitlab/ci/a.rb', 'Feature.enabled?(:kept, x); ::Feature.disabled?(:gone)')
    put(@new, 'lib/gitlab/ci/a.rb', 'Feature.enabled?(:kept, x); FeatureFlags.enabled?(:fresh)')
    [@old, @new].each { |t| put(t, 'config/feature_flags/ops/gone.yml', "name: gone\ndefault_enabled: false\n") }
    put(@old, 'config/feature_flags/ops/kept.yml', "name: kept\ndefault_enabled: false\n")
    put(@new, 'config/feature_flags/ops/kept.yml', "name: kept\ndefault_enabled: true\n")
    put(@new, 'config/feature_flags/ops/fresh.yml', "name: fresh\ndefault_enabled: false\n")
    got = Drift.flags(@old, @new, [], ['elsewhere'])
    assert_equal ['fresh'], got['newly_consulted']
    assert_equal ['gone'], got['no_longer_consulted']
    assert_equal [{ 'name' => 'fresh', 'base' => nil, 'candidate' => false },
                  { 'name' => 'kept', 'base' => false, 'candidate' => true }], got['changed_defaults']
    assert_equal ['elsewhere'], got['not_in_config']
  end

  def test_messages
    put(@old, 'lib/m.rb', <<~'RUBY')
      error 'config should be a hash'
      "job #{name} has unknown keys"
      KEY = 'script'
      'it goes away entirely'
    RUBY
    put(@new, 'lib/m.rb', <<~'RUBY')
      error 'config should be a mapping hash'
      "job #{name} has unknown keys"
      KEY = 'other'
    RUBY
    got = Drift.messages(@old, @new, ['lib/m.rb', 'lib/absent.rb'])
    assert_equal 1, got.size
    assert_equal [{ 'from' => 'config should be a hash', 'to' => 'config should be a mapping hash' }], got[0]['reworded']
    assert_equal ['it goes away entirely'], got[0]['removed']
    assert_empty got[0]['added']
    assert_equal ['job #{name} has unknown keys'], Drift.literals('"job #{name} has unknown keys"')
    assert_empty Drift.messages(@old, @old, ['lib/m.rb'])
  end

  def archive(tree, name, tag, answers)
    files = answers.map do |ruby, result|
      suffix = ruby == '3.3' ? '' : "+ruby-#{ruby}"
      ["expected/gitlab-src@#{tag}#{suffix}.json", "#{JSON.generate(result)}\n"]
    end
    put(tree, name, Txtar.format(Txtar::Archive.new("c\n", files)))
  end

  def test_cases
    same = { 'valid' => true, 'stamp' => { 'feature_flags' => { 'f' => false } } }
    archive(@old, 'rules/same.txtar', 'v1', '3.3' => same)
    archive(@new, 'rules/same.txtar', 'v2', '3.3' => same.merge('stamp' => { 'feature_flags' => { 'f' => true } }))
    archive(@old, 'rules/changed.txtar', 'v1', '3.3' => { 'valid' => true }, '3.4' => { 'valid' => true })
    archive(@new, 'rules/changed.txtar', 'v2', '3.3' => { 'valid' => true }, '3.4' => { 'valid' => false })
    archive(@old, 'yaml/lost.txtar', 'v1', '3.3' => same)
    archive(@new, 'yaml/lost.txtar', 'v2', {})
    got = Drift.cases(@old, @new, 'v1', 'v2', %w[3.3 3.4])
    assert_equal({ 'cases' => 2, 'changed' => 1, 'not_recorded' => 0 }, got['areas']['rules'])
    assert_equal [{ 'case' => 'rules/changed.txtar', 'fields' => { '3.4' => ['/valid'] } }], got['changed']
    assert_equal ['yaml/lost.txtar'], got['not_recorded']
    assert_equal({ 'f' => [false, true] }, got['stamps']['feature_flags'])
  end
end
