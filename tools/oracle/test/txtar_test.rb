# frozen_string_literal: true

# The oracle's own unit tests: no GitLab checkout, no gems.
#   ruby tools/oracle/test/txtar_test.rb

require 'minitest/autorun'
require_relative '../lib/txtar'
require_relative '../lib/encode'

class TxtarTest < Minitest::Test
  def test_content_is_kept_as_written
    data = "desc\n-- a --\nx\n-- b --\n\ny".b
    archive = Txtar.parse(data)
    assert_equal "desc\n", archive.comment
    assert_equal [['a', "x\n"], ['b', "\ny"]], archive.files
    assert_equal data, Txtar.format(archive)
  end

  def test_append_keeps_a_file_without_final_newline_last
    files = [['case.yaml', "mode: lint\n"], ['.gitlab-ci.yml', "a: 1\n---"]]
    out = Txtar.append(files, ['expected/x.json', "{}\n"])
    assert_equal %w[case.yaml expected/x.json .gitlab-ci.yml], out.map(&:first)

    files = [['case.yaml', "mode: lint\n"], ['.gitlab-ci.yml', "a: 1\n"]]
    assert_equal %w[case.yaml .gitlab-ci.yml expected/x.json], Txtar.append(files, ['expected/x.json', "{}\n"]).map(&:first)

    data = Txtar.format(Txtar::Archive.new("d\n", out))
    assert_equal "a: 1\n---", Txtar.parse(data).files.last.last
  end

  def test_a_duplicate_member_name_is_refused
    assert_raises(Txtar::Malformed) { Txtar.parse("d\n-- a --\nx\n-- b --\n-- a --\ny\n") }
  end

  def test_a_member_without_final_newline_before_another_is_refused
    archive = Txtar::Archive.new("d\n", [['a', 'x'], ['b', "y\n"]])
    assert_raises(Txtar::Unrepresentable) { Txtar.format(archive) }
    assert_raises(Txtar::Unrepresentable) { Txtar.format(Txtar::Archive.new('d', [['a', "x\n"]])) }
    assert_equal "-- a --\n", Txtar.format(Txtar::Archive.new('', [['a', '']]))
  end
end

class EncodeTest < Minitest::Test
  def test_object_addresses_are_normalised
    assert_equal 'jobs #<gitlab::ci::config::yaml::tags::reference:0xXXXXXXXX> config',
      OracleEncode.text('jobs #<gitlab::ci::config::yaml::tags::reference:0x00007f66d6274a68> config')
    assert_equal({ '#<A::B:0xXXXXXXXX>' => 'v' }, OracleEncode.value({ '#<A::B:0x00007f0000000001>' => 'v' }))
    assert_equal '0x00007f66d6274a68 #<x', OracleEncode.text('0x00007f66d6274a68 #<x')
  end

  def test_binary_strings_are_not_the_text_with_the_same_bytes
    assert_equal ['é', { '$bytes' => 'w6k=' }, 'a', { '$bytes' => '/w==' }], OracleEncode.value(['é', 'é'.b, 'a'.b, "\xff".b])
    assert_equal [{ '$sym' => 'é' }, { '$sym' => '$bytes:w6k=' }], OracleEncode.value([:é, 'é'.b.to_sym])
    assert_equal({ '$bytes:w6k=' => 1, 'é' => 2 }, OracleEncode.value({ 'é'.b => 1, 'é' => 2 }))
  end

  def test_keys_that_normalise_to_the_same_text_are_refused
    assert_raises(OracleEncode::Unsupported) do
      OracleEncode.value({ '#<A:0x1>' => 1, '#<A:0x2>' => 2 })
    end
  end
end

class LockMemberTest < Minitest::Test
  def test_only_the_lockfile_and_its_store_are_lock_members
    assert_match Txtar::LOCK_MEMBER, '.gitlab-ci-tool.lock'
    assert_match Txtar::LOCK_MEMBER, '.gitlab-ci-tool/store/sha256/ab12'
    refute_match Txtar::LOCK_MEMBER, '.gitlab-ci.yml'
    refute_match Txtar::LOCK_MEMBER, 'sub/.gitlab-ci-tool.lock'
  end
end
