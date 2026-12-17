# Optional: PSYCH_VERSION=5.2.2 GEM_PATH=<dir with psych-5.2.2>:$(gem env gempath) to load another Psych
gem "psych", ENV["PSYCH_VERSION"] if ENV["PSYCH_VERSION"]
# Loads the REAL GitLab source files for YAML loading / !reference / interpolation
# from the upstream checkout, with minimal stubs for Rails/app dependencies.
# Usage: require_relative 'gitlab_shim'  (env GITLAB_SRC overrides the checkout path)
require "yaml"
$stderr.puts "Psych #{Psych::VERSION} libyaml #{Psych::LIBYAML_VERSION} Ruby #{RUBY_VERSION}"
require 'json'
require 'digest'
require 'active_support'
require 'active_support/all'
require 'shellwords'

GITLAB_SRC = ENV.fetch('GITLAB_SRC') { abort 'set GITLAB_SRC to a gitlab-org/gitlab checkout' }
def gl_require(rel) = require File.join(GITLAB_SRC, rel)

module Gitlab
  module EncodingHelper
    BOM_UTF8 = "\xEF\xBB\xBF"
    module_function
    def strip_bom(message) = message.delete_prefix(BOM_UTF8)
    def valid_utf8?(message) = message.encoding == Encoding::UTF_8 && message.valid_encoding?
  end

  # ApplicationSetting defaults: app/models/application_setting_implementation.rb:168-169
  Settings = Struct.new(:max_yaml_size_bytes, :max_yaml_depth)
  module CurrentSettings
    def self.current_application_settings
      @s ||= Settings.new(Integer(ENV.fetch('MAX_YAML_SIZE_BYTES', 2 * 1024 * 1024)), Integer(ENV.fetch('MAX_YAML_DEPTH', 100)))
    end
    def self.max_yaml_size_bytes = current_application_settings.max_yaml_size_bytes
  end
  module AppJsonLogger
    def self.info(*) = nil
  end
end
module Labkit; module Fields; CLASS_NAME = 'class'; GL_PROJECT_ID = 'project_id'; end; end

def _(s) = s
def s_(s) = s.split('|').last

gl_require 'gems/gitlab-utils/lib/gitlab/utils/strong_memoize'
module Gitlab; module Utils; module Override
  def override(_m) = nil
end; end; end
gl_require 'gems/gitlab-utils/lib/gitlab/utils/deep_size'
gl_require 'lib/gitlab/patch/psych_parser'
Psych::Parser.prepend(Gitlab::Patch::PsychParser) # config/initializers/psych_parser.rb:3
gl_require 'lib/gitlab/config/loader/format_error'
gl_require 'lib/gitlab/config/loader/yaml'
gl_require 'lib/gitlab/config/loader/multi_doc_yaml'
module Gitlab; module Ci; class Config; end; end; end
gl_require 'lib/gitlab/ci/config/yaml/tags'
gl_require 'lib/gitlab/ci/config/yaml/tags/base'
gl_require 'lib/gitlab/ci/config/yaml/tags/reference'
gl_require 'lib/gitlab/ci/config/yaml/tags/resolver'
gl_require 'lib/gitlab/ci/config/yaml/result'

# --- Interpolation (Template level; Header/Inputs need the Entry framework and are not loaded) ---
require 're2'
gl_require 'gems/gitlab-utils/lib/gitlab/untrusted_regexp'
module Gitlab; module Utils
  def self.slugify(str, allow_dots: false) # gems/gitlab-utils/lib/gitlab/utils.rb:65-70 (copied)
    pattern = allow_dots ? /[^a-z0-9.]/ : /[^a-z0-9]/
    str.downcase.gsub(pattern, '-')[0..62].gsub(/(\A[-.]+|[-.]+\z)/, '')
  end
end; end
module Gitlab; module Ci; module Variables
  class Collection # minimal stub: name => {value, masked, file}
    Item = Struct.new(:value, :masked, :file) do
      def masked? = !!masked
      def file? = !!file
    end
    ExpandedSizeLimitError = Class.new(StandardError)
    def self.fabricate(v) = v.is_a?(Collection) ? v : new(v)
    def self.check_expanded_size!(_) = nil
    def initialize(list) = @h = (list || []).to_h { |e| [e[:key], Item.new(e[:value], e[:masked], e[:file])] }
    def [](k) = @h[k]
  end
end; end; end
module Gitlab; module Ci; class Config; module FeatureFlags
  def self.enabled?(*) = true
end; end; end; end
gl_require 'lib/expand_variables'
%w[size_tracker config context access block functions/base functions/default functions/truncate
   functions/slugify functions/expand_vars functions/split functions/posix_escape functions_stack template
   matrix_interpolator].each { |f| gl_require "lib/gitlab/ci/config/interpolation/#{f}" }

CI_TAGS = [Gitlab::Ci::Config::Yaml::Tags::Reference].freeze
CI_TAGS.each { |k| Psych.add_tag(k.tag, k) } # lib/gitlab/ci/config/yaml/loader.rb:60-66

# Mirrors Gitlab::Ci::Config::Yaml::Loader#load_yaml! (lib/gitlab/ci/config/yaml/loader.rb:47-58)
def gitlab_load_yaml!(content, filename: nil)
  ::Gitlab::Config::Loader::MultiDocYaml.new(
    content, max_documents: 2, additional_permitted_classes: CI_TAGS,
    allowed_leading_directives: ['%YAML 1.1'], reject_empty: true, filename: filename
  ).load!
end

# Mirrors Loader#load_uninterpolated_yaml + Result#content (no header => first doc)
def gitlab_load_content(content, filename: nil)
  r = Gitlab::Ci::Config::Yaml::Result.new(config: gitlab_load_yaml!(content, filename: filename), error: nil)
  { ok: true, docs: r.instance_variable_get(:@config).size, header: r.has_header?, content: r.content }
rescue ::Gitlab::Config::Loader::FormatError => e
  { ok: false, error_class: e.class.name, error: e.message }
end

# Exactly how lib/gitlab/config/loader/yaml.rb:30-35 calls Psych (no symbolization)
def gitlab_psych_raw(content, filename: nil)
  { ok: true, value: YAML.safe_load(content, permitted_classes: [Symbol, *CI_TAGS], permitted_symbols: [], aliases: true, filename: filename) }
rescue Psych::Exception, ArgumentError, Psych::SyntaxError => e
  { ok: false, error_class: e.class.name, error: e.message }
end

# ---------------- canonical printer (shared format with the Go side) ----------------
def canon_str(s)
  s = s.dup
  enc_note = s.encoding == Encoding::UTF_8 ? '' : "<#{s.encoding}>"
  s = s.dup.force_encoding(Encoding::UTF_8)
  s = s.scrub('?') unless s.valid_encoding?
  if s.bytesize > 60
    head = s.byteslice(0, 24).scrub('')
    "#{enc_note}#{JSON.generate(head)}...(bytes=#{s.bytesize},sha=#{Digest::SHA256.hexdigest(s)[0, 8]})"
  else
    "#{enc_note}#{JSON.generate(s)}"
  end
end

def canon_float(f)
  return 'NaN' if f.nan?
  return (f > 0 ? '+Inf' : '-Inf') if f.infinite?
  format('%.17g', f)
end

# Expanded (tree) node count, memoized by object identity so alias-heavy graphs stay cheap.
def expanded_count(v, memo = {}.compare_by_identity)
  return memo[v] if memo.key?(v)
  memo[v] = 1 # cycle guard
  n = case v
      when Array then 1 + v.sum { |e| expanded_count(e, memo) }
      when Hash then 1 + v.sum { |k, e| expanded_count(k, memo) + expanded_count(e, memo) }
      else 1
      end
  memo[v] = n
end

CANON_BUDGET = 3000
$canon_sorted = false
def canon_top(v, sorted: false)
  n = expanded_count(v)
  return "<expanded tree too large: #{n} nodes>" if n > CANON_BUDGET
  $canon_sorted = sorted
  canon(v)
ensure
  $canon_sorted = false
end

def canon(v, depth = 0)
  return '…' if depth > 40
  case v
  when nil then 'null'
  when true then 'true'
  when false then 'false'
  when Integer then "int:#{v}"
  when Float then "float:#{canon_float(v)}"
  when Symbol then "sym:#{v}"
  when String then canon_str(v)
  when Array then "[#{v.map { |e| canon(e, depth + 1) }.join(', ')}]"
  when Hash
    pairs = v.map { |k, e| [canon(k, depth + 1), canon(e, depth + 1)] }
    pairs = pairs.sort_by(&:first) if $canon_sorted
    "{#{pairs.map { |k, e| "#{k}: #{e}" }.join(', ')}}"
  when Gitlab::Ci::Config::Yaml::Tags::Reference
    d = v.data
    "!reference(seq=#{canon(d[:seq], depth + 1)}#{d[:scalar].nil? ? '' : ", scalar=#{canon(d[:scalar])}"}#{d[:map].blank? ? '' : ", map=#{canon(d[:map], depth + 1)}"})"
  else "<#{v.class}:#{v.inspect[0, 40]}>"
  end
end
