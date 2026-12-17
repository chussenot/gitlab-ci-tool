# frozen_string_literal: true

# The oracle's own unit tests: no GitLab checkout, no gems.
#   ruby tools/oracle/test/txtar_test.rb

require 'minitest/autorun'
require_relative '../lib/txtar'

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

  def test_a_member_without_final_newline_before_another_is_refused
    archive = Txtar::Archive.new("d\n", [['a', 'x'], ['b', "y\n"]])
    assert_raises(Txtar::Unrepresentable) { Txtar.format(archive) }
    assert_raises(Txtar::Unrepresentable) { Txtar.format(Txtar::Archive.new('d', [['a', "x\n"]])) }
    assert_equal "-- a --\n", Txtar.format(Txtar::Archive.new('', [['a', '']]))
  end
end
