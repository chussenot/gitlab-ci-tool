# frozen_string_literal: true
# Spike v2: drive the *real* Gitlab::Ci::YamlProcessor (same entry point CI Lint's static check uses)
# with a fake ::Ci::Pipeline, no project (=> no include:local/project/component; include:template/remote untested).
UPSTREAM = File.expand_path(ARGV.shift)
require_relative 'boot'

module Ci
  class Pipeline
    FakeBuilder = Struct.new(:x) { def config_variables = Gitlab::Ci::Variables::Collection.new }
    def initialize(**) = nil
    def variables_builder = FakeBuilder.new
    def source_ref_path = nil
    def project = nil
  end
end

ARGV.each do |path|
  r = Gitlab::Ci::YamlProcessor.new(File.read(path), logger: Stubs::NullLogger.new).execute
  out = { file: path, valid: r.valid?, errors: r.errors, warnings: r.warnings,
          merged_yaml: r.config_metadata[:merged_yaml]&.call }
  if r.valid?
    out[:stages] = r.stages
    out[:builds] = r.builds
    out[:workflow_rules] = r.workflow_rules
    out[:root_variables] = r.root_variables
  end
  puts JSON.pretty_generate(out)
end
