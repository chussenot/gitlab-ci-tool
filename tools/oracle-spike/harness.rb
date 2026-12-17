# frozen_string_literal: true
#
# Spike: load GitLab's CI config pipeline (YAML load -> Extendable -> Tags::Resolver ->
# Entry::Root compose/validate -> Normalizer) WITHOUT Rails, from a read-only GitLab checkout.
#
# Usage: ruby -I. harness.rb <gitlab_checkout> <file.yml> [more.yml ...]
#
UPSTREAM = File.expand_path(ARGV.shift || abort('usage: ruby harness.rb <gitlab-checkout> <file.yml>...'))

require 'json'
require 'yaml'
require 'set'
require 'active_support'
require 'active_support/all'
require 'active_model'
require 'zeitwerk'

$LOAD_PATH.unshift File.join(UPSTREAM, 'gems/gitlab-utils/lib')
require 'gitlab/utils/all'

require_relative 'stubs'

loader = Zeitwerk::Loader.new
loader.inflector.inflect('api' => 'API', 'http' => 'HTTP', 'cli' => 'CLI', 'json_formatter' => 'JSONFormatter')
loader.push_dir(File.join(UPSTREAM, 'lib'))
loader.push_dir(File.join(UPSTREAM, 'gems/gitlab-ci-config/lib'))
# Files that Zeitwerk must not touch (non-conforming or not wanted)
%w[lib/support lib/tasks lib/generators lib/gitlab/utils lib/gitlab/utils.rb lib/gitlab_ci_config.rb
   gems/gitlab-ci-config/lib/gitlab_ci_config.rb gems/gitlab-ci-config/lib/gitlab_ci_config lib/api lib/container_registry
   lib/gitlab/ci/templates].each do |p|
  full = File.join(UPSTREAM, p)
  loader.ignore(full) if File.exist?(full)
end
loader.setup

module Oracle
  module_function

  def run(content)
    out = { 'errors' => [], 'warnings' => [] }
    begin
      Gitlab::Ci::Config::FeatureFlags.with_actor(nil) do
        loaded = Gitlab::Ci::Config::Yaml::Loader.new(content, context: Gitlab::Ci::Config::Yaml::Context.new(variables: []))
                                                 .load
        raise Gitlab::Ci::Config::ConfigError, loaded.error unless loaded.valid?

        cfg = loaded.content
        # no includes in this spike: External::Processor would need Project/Gitaly
        cfg = Gitlab::Ci::Config::Extendable.new(cfg).to_hash
        cfg = Gitlab::Ci::Config::Yaml::Tags::Resolver.new(cfg).to_hash
        cfg = Gitlab::Ci::Config::Stages.new(cfg).inject_edge_stages!
        out['merged_yaml'] = cfg.deep_stringify_keys.to_yaml

        root = Gitlab::Ci::Config::Entry::Root.new(cfg, project: nil, user: nil, logger: Stubs::NullLogger.new,
          ci_config_skip_unneeded_composed_validation: true)
        root.compose!
        out['valid'] = root.valid?
        out['errors'] = root.errors
        out['warnings'] = root.warnings
        if root.valid?
          out['stages'] = root.stages_value
          jobs = Gitlab::Ci::Config::Normalizer.new(root.jobs_value).normalize_jobs
          out['jobs'] = jobs.transform_keys(&:to_s)
        end
      end
    rescue Gitlab::Ci::Config::ConfigError, Gitlab::Config::Loader::FormatError,
           Gitlab::Ci::Config::Extendable::ExtensionError, Gitlab::Ci::Config::Yaml::Tags::TagError => e
      out['valid'] = false
      out['errors'] = [e.message]
      out['exception'] = e.class.name
    end
    out
  end
end

ARGV.each do |path|
  res = Oracle.run(File.read(path))
  puts JSON.pretty_generate({ 'file' => path }.merge(res))
end
