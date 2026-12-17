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
stats = Hash.new(0); t0 = Process.clock_gettime(Process::CLOCK_MONOTONIC)
ARGV.each do |path|
  begin
    r = Gitlab::Ci::YamlProcessor.new(File.read(path), logger: Stubs::NullLogger.new).execute
    key = r.valid? ? 'valid' : 'invalid'
    stats[key] += 1
    puts "INVALID #{path.sub(UPSTREAM + '/', '')}: #{r.errors.first(2).join(' | ')[0, 200]}" unless r.valid?
  rescue Exception => e
    stats['crash'] += 1
    puts "CRASH #{path.sub(UPSTREAM + '/', '')}: #{e.class}: #{e.message[0, 200]}"
  end
end
warn "#{stats} in #{(Process.clock_gettime(Process::CLOCK_MONOTONIC) - t0).round(2)}s"
