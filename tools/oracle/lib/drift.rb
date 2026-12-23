# frozen_string_literal: true

# What a candidate GitLab would change against the pin (testing.md §6). Pure functions over
# two source trees and two sets of recordings; tools/oracle/drift runs them.

require 'json'
require 'ripper'
require 'yaml'
require_relative 'diff'
require_relative 'txtar'

module Drift
  module_function

  # The directories of the configuration code: a new file there is a coverage question.
  CI_DIRS = %w[lib/gitlab/ci lib/gitlab/config].freeze
  # Only the names of files under ee/ are read, never their content.
  EE_CI_DIRS = %w[ee/lib/gitlab/ci ee/lib/ee/gitlab/ci].freeze
  FLAG_CALL = /Feature(?:Flags)?\.(?:enabled|disabled)\?\(\s*:(\w+)/

  # The highest release tag of `git ls-remote --tags` output, and its commit.
  def latest_tag(ls_remote)
    tags = tag_commits(ls_remote).keys.grep(/\Av\d+\.\d+\.\d+-ee\z/)
    tags.max_by { |t| t[1..].delete_suffix('-ee').split('.').map(&:to_i) }
  end

  # tag => commit; an annotated tag's `^{}` line names the commit and wins.
  def tag_commits(ls_remote)
    ls_remote.each_line.with_object({}) do |line, acc|
      sha, ref = line.split
      next unless ref&.start_with?('refs/tags/')

      tag = ref.delete_prefix('refs/tags/')
      if tag.end_with?('^{}')
        acc[tag.delete_suffix('^{}')] = sha
      else
        acc[tag] ||= sha
      end
    end
  end

  # gitlab-pin.yaml with version, tag and commit moved to the candidate.
  def move_pin(yaml, tag, commit)
    version = tag[/\Av(.+)-ee\z/, 1] or raise ArgumentError, "#{tag}: want a release tag vX.Y.Z-ee"
    { 'version' => version, 'tag' => tag, 'commit' => commit }.reduce(yaml) do |out, (key, value)|
      out.sub(/^#{key}:.*$/) { key == 'version' ? %(#{key}: "#{value}") : "#{key}: #{value}" }
    end
  end

  # The mapped upstream .rb files (gem files are not in a checkout; ee/ is never mapped).
  # The map is read line by line: it is its own subset of YAML, which Psych refuses.
  def mapped_ruby(map_file)
    File.readlines(map_file, encoding: 'UTF-8').filter_map { |l| l[/^ +- path: *["']?([^"'# ]+\.rb)\b/, 1] }
        .uniq.grep_v(/\A(gem:|ee\/)/).sort
  end

  def ruby_files(tree, dirs)
    dirs.flat_map { |d| Dir.glob("#{d}/**/*.rb", base: tree) }.sort
  end

  def added_files(base, candidate)
    old, new = [base, candidate].map do |tree|
      ruby_files(tree, CI_DIRS + EE_CI_DIRS) + Dir.glob('lib/gitlab/ci/templates/**/*.yml', base: tree).sort
    end
    new - old
  end

  # --- feature flags ------------------------------------------------------

  def flags_in_code(tree, files)
    files.flat_map do |f|
      path = File.join(tree, f)
      File.file?(path) ? File.read(path, encoding: 'UTF-8').scrub.scan(FLAG_CALL).flatten : []
    end.uniq.sort
  end

  # name => default_enabled, of config/feature_flags (EE flags show in the recordings' stamps).
  def flag_defaults(tree)
    Dir.glob(File.join(tree, 'config/feature_flags/**/*.yml')).each_with_object({}) do |f, acc|
      y = YAML.safe_load_file(f)
      acc[y['name']] = y['default_enabled'] == true if y.is_a?(Hash) && y['name']
    end
  end

  # consulted: flag names known to be read at the pin, besides those the code of `files` reads.
  def flags(base, candidate, files, consulted)
    old_code = flags_in_code(base, ruby_files(base, CI_DIRS) | files)
    new_code = flags_in_code(candidate, ruby_files(candidate, CI_DIRS) | files | added_files(base, candidate).grep(/\Alib\/.*\.rb\z/))
    old = flag_defaults(base)
    new = flag_defaults(candidate)
    names = (consulted | old_code | new_code).sort
    changed = names.reject { |n| old[n] == new[n] }.map { |n| { 'name' => n, 'base' => old[n], 'candidate' => new[n] } }
    { 'newly_consulted' => new_code - old_code, 'no_longer_consulted' => old_code - new_code,
      'changed_defaults' => changed,
      'not_in_config' => names.select { |n| old[n].nil? && new[n].nil? } }
  end

  # --- message catalogue --------------------------------------------------

  # The string literals that hold a space, interpolations as written: GitLab's error and
  # warning templates, and whatever else reads like a sentence.
  def literals(source)
    out = []
    open = []
    Ripper.lex(source).each do |(_, type, token)|
      case type
      when :on_tstring_beg, :on_heredoc_beg then open << +''
      when :on_tstring_end, :on_heredoc_end
        text = open.pop.to_s.gsub(/\s+/, ' ').strip
        open.last << "\#{…}" unless open.empty?
        out << text if text.match?(/\p{L}.* /)
      else
        open.last << token unless open.empty?
      end
    end
    out
  end

  def similarity(one, two)
    a = one.split.uniq
    b = two.split.uniq
    (a & b).size.fdiv((a | b).size)
  end

  # Per file: literals added, removed, and reworded (a removed and an added one that share
  # at least half of their words).
  def messages(base, candidate, files)
    files.filter_map do |f|
      old, new = [base, candidate].map do |tree|
        path = File.join(tree, f)
        File.file?(path) ? literals(File.read(path, encoding: 'UTF-8').scrub) : []
      end
      removed = old.uniq - new
      added = new.uniq - old
      reworded = removed.filter_map do |r|
        best = added.max_by { |a| similarity(r, a) }
        next unless best && similarity(r, best) >= 0.5

        added.delete(best)
        { 'from' => r, 'to' => best }
      end
      removed -= reworded.map { |p| p['from'] }
      next if removed.empty? && added.empty? && reworded.empty?

      { 'file' => f, 'added' => added, 'removed' => removed, 'reworded' => reworded }
    end
  end

  # --- recordings ---------------------------------------------------------

  def members(path)
    Txtar.parse(File.binread(path)).files.to_h
  end

  def recording(members, tag, ruby, default_ruby)
    suffix = ruby == default_ruby ? nil : members["expected/gitlab-src@#{tag}+ruby-#{ruby}.json"]
    data = suffix || members["expected/gitlab-src@#{tag}.json"]
    data && JSON.parse(data.dup.force_encoding('UTF-8'), max_nesting: false)
  end

  # Compares every case of `old_dir` (recorded at old_tag) with the same file of `new_dir`
  # (recorded at new_tag), under each of `rubies` (default first), per area.
  def cases(old_dir, new_dir, old_tag, new_tag, rubies, default_ruby = rubies.first)
    areas = {}
    changed = []
    missing = []
    stamps = { 'feature_flags' => {}, 'settings' => {} }
    Dir.glob('**/*.txtar', base: old_dir).sort.each do |name|
      area = areas[name.split('/').first] ||= { 'cases' => 0, 'changed' => 0, 'not_recorded' => 0 }
      area['cases'] += 1
      old = members(File.join(old_dir, name))
      new_path = File.join(new_dir, name)
      new = File.file?(new_path) ? members(new_path) : {}
      fields = {}
      lost = false
      rubies.each do |ruby|
        was = recording(old, old_tag, ruby, default_ruby)
        now = recording(new, new_tag, ruby, default_ruby)
        next unless was
        next lost = true unless now

        stamps.each do |key, seen|
          a = was.dig('stamp', key) || {}
          b = now.dig('stamp', key) || {}
          (a.keys | b.keys).each { |k| seen[k] = [a[k], b[k]] unless a[k] == b[k] }
        end
        diff = diff_fields(was.except('stamp'), now.except('stamp'))
        fields[ruby] = diff unless diff.empty?
      end
      if lost
        area['not_recorded'] += 1
        missing << name
      end
      next if fields.empty?

      area['changed'] += 1
      changed << { 'case' => name, 'fields' => fields }
    end
    { 'areas' => areas, 'changed' => changed, 'not_recorded' => missing, 'stamps' => stamps }
  end
end
