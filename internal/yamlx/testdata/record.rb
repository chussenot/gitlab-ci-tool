# frozen_string_literal: true

# Records what GitLab's own YAML loader returns for every input of the yamlx
# golden tests (internal/yamlx/golden_test.go).
#
# Usage (from the repository root, with the oracle installed, see
# docs/how-to/record-compatibility-fixtures.md):
#
#   GITLAB_DIR=/path/to/gitlab ruby internal/yamlx/testdata/record.rb
#
# It boots GitLab's CI configuration code exactly as the tier-1 oracle does
# (tools/oracle/lib/boot.rb: Ruby 3.4.13, Psych 5.2.2, libyaml 0.2.5,
# ActiveSupport from GitLab's Gemfile.lock), registers the !reference tag as
# Gitlab::Ci::Config::Yaml::Loader does, and requires
# active_support/ordered_hash, which production Rails loads (its global
# !!omap handler is why GitLab answers `Invalid YAML syntax` for !!omap; see
# spec/lib/gitlab/config/loader/yaml_spec.rb).
#
# Each input is ONE piece, as MultiDocYaml hands it to
# Gitlab::Config::Loader::Yaml: no splitting is done here. For each piece it
# records:
#
#   new    what Yaml.new raised ({"class", "message"}), or null
#   raw    the Psych.safe_load result (@config), tagged JSON (below)
#   blank  @config.blank?
#   memsize  the sum of ObjectSpace.memsize_of over the value, walked as
#            Gitlab::Utils::DeepSize walks it but without its early exit
#            (capped), to calibrate the Go estimate
#   load   what load! raised ({"class", "message"}), or {"value": the
#          deep_symbolize_keys result}
#
# Inputs and outputs:
#
#   internal/yamlx/libyaml/testdata/psych/*.yml  -> testdata/golden/psych.jsonl
#   internal/yamlx/testdata/docs/*.yml           -> testdata/golden/docs.jsonl
#   internal/yamlx/testdata/scalars/*.txt        -> testdata/golden/scalars-<name>.jsonl
#
# A scalar table has one scalar per line (blank lines and lines starting with
# "#=" are skipped); each line is recorded twice, as the value of a key
# ("v: <line>") and as a key ("<line>: v").
#
# A docs input whose first line is `# settings: name=value ...` is recorded
# with those application settings (max_yaml_size_bytes, max_yaml_depth).
#
# Tagged JSON: nil, true and false are themselves; {"int": "<decimal>"},
# {"float": "<IEEE-754 bits in hex>", "s": "<Float#to_s>"}, {"str": "..."},
# {"bytes": "<base64>"} (an ASCII-8BIT string), {"sym": "..."} (or
# {"symbytes": "<base64>"} when its name is not UTF-8),
# {"seq": [...]}, {"map": [[key, value], ...]},
# {"ref": {"scalar": ..., "seq": [...], "map": ...}} (the coder fields of a
# Tags::Reference), {"other": "<class>"}, {"cycle": true} for a container
# met again inside itself, {"huge": true} for a value too large to write.

require 'json'
require 'base64'

ROOT = File.expand_path('../../..', __dir__)
ENV['GITLAB_DIR'] ||= '/root/oracle/gitlab'
require File.join(ROOT, 'tools/oracle/lib/boot')
OracleBoot.load!
require 'active_support/ordered_hash'
require 'objspace'

REFERENCE = Gitlab::Ci::Config::Yaml::Tags::Reference
Psych.add_tag(REFERENCE.tag, REFERENCE)

MAX_NODES = 200_000

module Enc
  module_function

  def value(obj, stack = [], budget = [MAX_NODES])
    budget[0] -= 1
    raise StopIteration if budget[0].negative?

    case obj
    when nil, true, false then obj
    when Integer then { 'int' => obj.to_s }
    when Float then { 'float' => [obj].pack('G').unpack1('H*'), 's' => obj.to_s }
    when Symbol
      s = obj.to_s
      s.dup.force_encoding(Encoding::UTF_8).valid_encoding? ? { 'sym' => s } : { 'symbytes' => Base64.strict_encode64(s) }
    when String
      if obj.encoding == Encoding::BINARY
        { 'bytes' => Base64.strict_encode64(obj) }
      else
        { 'str' => utf8(obj) }
      end
    when Array, Hash
      return { 'cycle' => true } if stack.any? { |o| o.equal?(obj) }

      stack.push(obj)
      out = if obj.is_a?(Array)
              { 'seq' => obj.map { |v| value(v, stack, budget) } }
            else
              { 'map' => obj.map { |k, v| [value(k, stack, budget), value(v, stack, budget)] } }
            end
      stack.pop
      out
    when REFERENCE
      d = obj.data
      out = {}
      out['scalar'] = value(d[:scalar], stack, budget) unless d[:scalar].nil?
      out['seq'] = value(d[:seq], stack, budget) unless d[:seq].nil? || d[:seq].empty?
      out['map'] = value(d[:map], stack, budget) unless d[:map].nil? || d[:map].empty?
      { 'ref' => out }
    else
      { 'other' => obj.class.name }
    end
  end

  def safe(obj)
    value(obj)
  rescue StopIteration, SystemStackError
    { 'huge' => true }
  end
end

# The sum of memsize_of over obj, walked as DeepSize walks it (keys and
# values, every alias occurrence again), stopping at cap.
def memsize(obj, cap, stack = [])
  size = ObjectSpace.memsize_of(obj)
  return size if size >= cap

  if obj.is_a?(Array) || obj.is_a?(Hash)
    return cap if stack.any? { |o| o.equal?(obj) }

    stack.push(obj)
    (obj.is_a?(Array) ? obj : obj.flat_map { |k, v| [k, v] }).each do |o|
      size += memsize(o, cap - size, stack)
      break if size >= cap
    end
    stack.pop
  end
  [size, cap].min
end

def err(e) = { 'class' => e.class.name, 'message' => utf8(e.message) }

def utf8(str)
  s = str.dup.force_encoding(Encoding::UTF_8)
  s.valid_encoding? ? s : s.scrub
end

def record(text, settings = {})
  OracleStubs::STATE.reset!(settings: settings)
  out = { 'new' => nil }
  begin
    y = Gitlab::Config::Loader::Yaml.new(text, additional_permitted_classes: [REFERENCE])
  rescue StandardError => e
    out['new'] = err(e)
    return out
  end
  raw = y.instance_variable_get(:@config)
  out['raw'] = Enc.safe(raw)
  out['blank'] = y.blank?
  out['memsize'] = memsize(raw, 64 * 1024 * 1024)
  begin
    out['load'] = { 'value' => Enc.safe(y.load!) }
  rescue StandardError, SystemStackError => e
    out['load'] = err(e)
  end
  out
end

def settings_of(text)
  line = text.each_line.first.to_s
  return {} unless line.start_with?('# settings:')

  line.sub('# settings:', '').split.to_h { |kv| k, v = kv.split('=', 2); [k, Integer(v)] }
end

def write(path, lines)
  File.write(path, lines.map { |l| JSON.generate(l, max_nesting: false) }.join("\n") + "\n")
end

stamp = { 'stamp' => { 'ruby' => RUBY_VERSION, 'psych' => Psych::VERSION, 'libyaml' => Psych::LIBYAML_VERSION } }
golden = File.join(__dir__, 'golden')
Dir.mkdir(golden) unless Dir.exist?(golden)

{ 'psych' => File.join(ROOT, 'internal/yamlx/libyaml/testdata/psych'), 'docs' => File.join(__dir__, 'docs') }.each do |name, dir|
  lines = [stamp]
  Dir.glob(File.join(dir, '*.yml')).sort.each do |path|
    text = File.binread(path).force_encoding(Encoding::UTF_8)
    lines << { 'name' => File.basename(path, '.yml') }.merge(record(text, settings_of(text)))
  end
  write(File.join(golden, "#{name}.jsonl"), lines)
end

Dir.glob(File.join(__dir__, 'scalars', '*.txt')).sort.each do |path|
  lines = [stamp]
  File.read(path, encoding: 'UTF-8').each_line(chomp: true) do |line|
    next if line.strip.empty? || line.start_with?('#=')

    lines << { 'in' => line, 'value' => record("v: #{line}\n"), 'key' => record("#{line}: v\n") }
  end
  write(File.join(golden, "scalars-#{File.basename(path, '.txt')}.jsonl"), lines)
end

# Ruby primitives the constructor reimplements, on the JSON strings of
# testdata/rubynum.txt: Float() (with its ArgumentError), String#to_f,
# String#to_i, and String#unpack1('m') (base64, returned as base64 again).
lines = [stamp]
File.read(File.join(__dir__, 'rubynum.txt'), encoding: 'UTF-8').each_line(chomp: true) do |line|
  s = JSON.parse(line)
  f = begin
    [Float(s)].pack('G').unpack1('H*')
  rescue ArgumentError
    nil
  end
  lines << { 'in' => s, 'Float' => f, 'to_f' => [s.to_f].pack('G').unpack1('H*'), 'to_i' => s.to_i.to_s,
             'unpack_m' => Base64.strict_encode64(s.unpack1('m')) }
end
write(File.join(golden, 'rubynum.jsonl'), lines)
