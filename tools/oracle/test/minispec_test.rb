# frozen_string_literal: true

# MiniSpec and the classifier of mined configurations: no GitLab checkout.
#   ruby tools/oracle/test/minispec_test.rb

require 'minitest/autorun'
require 'tmpdir'
require_relative '../lib/mining'

class MiniSpecTest < Minitest::Test
  SPEC = <<~'RUBY'
    require 'spec_helper'

    RSpec.describe String do
      using RSpec::Parameterized::TableSyntax
      let(:config) { 'outer' }

      shared_examples 'a seen config' do
        it('sees it') { $seen << config }
      end

      it('sees the outer let') { $seen << config }

      context 'with an override' do
        let(:config) { 'inner' }

        it_behaves_like 'a seen config'
      end

      where(:value, :ok) do
        'a' | true
        1   | false
      end

      with_them do
        it('sees the row') { $seen << [value, ok] }
      end

      it('survives a failure') do
        create(:thing) # a method the oracle lacks answers a Null
        raise 'boom'
      end
    end
  RUBY

  def test_runs_lets_shared_examples_and_tables
    $seen = []
    MiniSpec.reset!
    Dir.mktmpdir do |dir|
      path = File.join(dir, 'x_spec.rb')
      File.write(path, SPEC)
      MiniSpec.load_file(path)
      assert_equal 5, MiniSpec.registry.examples.size
      MiniSpec.run_all
    end
    assert_equal ['outer', 'inner', ['a', true], [1, false]], $seen
    assert_equal 'boom', MiniSpec.registry.skipped.last.last[/boom/]
  end

  def test_classification
    v = ->(y) { Mining.classify(y).features }
    assert_equal ['keyword.release'], v.call("job:\n  script: x\n  release: {}\n")
    assert_equal ['header.spec'], v.call("spec:\n  inputs: {}\n---\njob:\n  script: x\n").first(1) # a multi-document file
    assert_equal ['yaml.errors'], v.call("a: [\n")
    assert Mining.classify("include: x\n").skip
    assert Mining.classify(":include:\n- :local: a\n").skip
    ids = v.call("stages: [a]\n.h:\n  script: x\njob:\n  script: x\n  image: y\n")
    assert_includes ids, 'keyword.core.stages'
    assert_includes ids, 'keyword.core.hidden-job'
    assert_includes ids, 'keyword.core.image'
    refute_includes ids, 'keyword.release'
  end

  def test_logic_errors_are_retagged
    assert_equal ['logic.needs'], Mining.logic_features(['job: undefined need: x'])
    assert_empty Mining.logic_features(['jobs:job config should be a hash'])
  end

  def test_only_mined_cases_that_were_not_regenerated_are_stale
    Dir.mktmpdir do |dir|
      write = lambda do |name, source|
        path = File.join(dir, "#{name}.txtar")
        File.write(path, "x\nsource: #{source}\n-- .gitlab-ci.yml --\nsource: spec-mined:in-a-file\n")
        path
      end
      gone = write.call('gone', 'spec-mined:spec/a_spec.rb:1')
      write.call('hand', 'hand-written')
      kept = write.call('kept', 'spec-mined:spec/a_spec.rb:2')

      assert_equal [gone], Mining.stale(dir, [kept])
    end
  end
end
