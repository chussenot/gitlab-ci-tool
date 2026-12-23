# frozen_string_literal: true

# The recorder runs the libraries the pinned GitLab runs: every library it has loaded after
# a case of each mode, and that GitLab's Gemfile.lock pins, is at GitLab's version. A default
# gem that tools/oracle/Gemfile does not list would be loaded at Ruby's own version instead.
# Needs the checkout and the installed gems (tools/oracle/setup), once per pinned Ruby:
#   GITLAB_DIR=<checkout> ruby tools/oracle/test/bundle_test.rb

require 'minitest/autorun'
require 'open3'
require 'rbconfig'
require 'tmpdir'

class BundleTest < Minitest::Test
  ROOT = File.expand_path('../../..', __dir__)
  CASES = {
    'lint' => 'yaml/div-12a-tab-indent.txtar',
    'pipeline' => 'include-forms/remote-fetched.txtar',
    'dry_run' => 'only-except/refs-regexp.txtar'
  }.freeze

  CASES.each do |mode, path|
    define_method("test_#{mode}_loads_the_libraries_gitlab_pins") do
      archive = File.join(ROOT, 'testdata/compat', path)
      assert_match(/^mode: #{mode}$/, File.read(archive))
      loaded = loaded_libraries(archive)
      assert_includes loaded.map(&:first), 'strscan', 'the default gems of this Ruby were not recognised'
      wrong = loaded.reject { |name, version| [nil, version].include?(pins[name]) }
      assert_empty wrong.map { |name, version| "#{name} #{version}: GitLab pins #{pins[name]}" }
    end
  end

  private

  def pins
    # "    name (version[-platform])"; not Bundler's parser: loading Bundler here changes
    # the environment the recorder restarts with.
    @pins ||= File.read(File.join(ENV.fetch('GITLAB_DIR'), 'Gemfile.lock')).scan(/^ {4}(\S+) \((\d[^)-]*)/).to_h
  end

  # [name, version] of every gem a file of which `oracle run` has loaded.
  def loaded_libraries(archive)
    features = Dir.mktmpdir do |dir|
      hook = File.join(dir, 'hook.rb')
      out = File.join(dir, 'features')
      File.write(hook, "at_exit { File.write(#{out.dump}, $LOADED_FEATURES.join(\"\\n\")) }\n")
      # RUBYOPT, not -r: Bundler may restart the process.
      log, status = Open3.capture2e({ 'RUBYOPT' => "-r#{hook}" }, RbConfig.ruby, File.join(ROOT, 'tools/oracle/oracle'), 'run', archive)
      assert status.success?, log
      File.readlines(out, chomp: true)
    end
    features.filter_map { |f| installed_gem(f) || default_gem(f) }.uniq.sort
  end

  def installed_gem(feature)
    name, version = feature.match(%r{.*/(?:gems|extensions/[^/]+/[^/]+)/([^/]+?)-(\d[^/-]*)[^/]*/})&.captures
    [name, version] if name
  end

  # Ruby's own copy: a file of its library directory that a default gemspec lists.
  def default_gem(feature)
    @default_files ||= Dir[File.join(Gem.default_specifications_dir, '*.gemspec')].flat_map do |path|
      spec = Gem::Specification.load(path)
      spec.files.map { |f| [f.delete_prefix('lib/'), [spec.name, spec.version.to_s]] }
    end.to_h
    dir = RbConfig::CONFIG.values_at('rubyarchdir', 'rubylibdir').find { |d| feature.start_with?("#{d}/") }
    dir && @default_files[feature.delete_prefix("#{dir}/")]
  end
end
