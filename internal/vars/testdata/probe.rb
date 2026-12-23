# Records what GitLab's own ExpandVariables, variable collection and
# MaskSecret make of the strings below, and writes testdata/recorded.json,
# which TestRecorded replays.
#
#   GEM_PATH=/root/oracle/gems/bundle/ruby/3.3.0 ruby internal/vars/testdata/probe.rb \
#     /root/oracle/gitlab > internal/vars/testdata/recorded.json
require 'json'
require 'active_support'
require 'active_support/core_ext'
require 'fast_blank' # String#blank? is this gem's in GitLab (tools/oracle/lib/boot.rb)

g = ARGV.fetch(0)
require "#{g}/gems/gitlab-utils/lib/gitlab/utils/strong_memoize"
require "#{g}/lib/gitlab/ci/variables/collection"
require "#{g}/lib/gitlab/ci/variables/collection/item"
require "#{g}/lib/gitlab/ci/variables/collection/lazy_hash"
require "#{g}/lib/expand_variables"
require "#{g}/lib/gitlab/ci/mask_secret"
require 'active_support/number_helper'
# config/application.rb puts it on the load path: it writes 10 MiB, where Rails writes 10 MB.
I18n.load_path << "#{g}/config/locales/en.yml"
require 'tsort'
require "#{g}/lib/gitlab/ci/variables/collection/sort"
require "#{g}/lib/gitlab/ci/variables/helpers"
require "#{g}/gems/gitlab-utils/lib/gitlab/utils/job"
require "#{g}/gems/gitlab-utils/lib/gitlab/utils"

module Ci
  HasVariable = Module.new
  PipelineVariableItem = Module.new
end

module Gitlab
  AppJsonLogger = Class.new { def self.info(*) = nil }
end

# Each case is a collection, lowest precedence first: [key, value, flags].
SORTS = {
  'chain' => [['A', '$B/x'], ['B', '${C}'], ['C', 'src']],
  'percent_and_dollars' => [['A', '%B%-$$B-%%B-${}-$UNSET-$'], ['B', 'b']],
  'raw' => [['A', '$B/x'], ['B', '$C', :raw], ['C', 'c'], ['D', '$A', :raw]],
  'file' => [['A', '$F'], ['F', 'content of $G', :file], ['G', 'g']],
  'self' => [['A', 'x:$A']],
  'self_over_lower' => [['P', 'low'], ['P', '$P:high']],
  'duplicates' => [['A', '1'], ['R', '$A'], ['A', '2']],
  'cycle' => [['A', '$B'], ['B', '$A']],
  'two_cycles' => [['X', '$Y'], ['A', '$B'], ['B', '$C'], ['C', '$A'], ['Y', '$X'], ['Z', '$A']],
  'cycle_through_duplicate' => [['A', '$B'], ['A', 'plain'], ['B', '$A']],
  'limit' => [['A', 'a' * 4_000_000], ['B', '$A$A'], ['C', '$A']],
}.freeze

NAMES = ['job', 'Feature/Login_Page.v2', '--a--', 'é Ünï', "#{'a' * 62}-b", 'test 1/3', 'test: [linux, amd64]',
  'build 2 3', 'deploy:prod', 'rspec [a] 1/2', 'x\t1 2', ' 1/2', 'group/sub/My.Project',
  'İstanbul', 'ǅ', 'ß-Straße', 'ΟΔΟΣ', "K\u212A", "#{'a' * 62}-#{'b' * 7}", "#{'a' * 61}😀bcdefgh", "#{'a' * 62}İx"].freeze

VARIABLES = [
  { key: 'A', value: '1' }, { key: 'B', value: '$A' }, { key: 'E', value: '' }, { key: 'DIR', value: 'ci' },
  { key: 'A_', value: 'u' }, { key: 'F', value: 'content $A', file: true }, { key: 'D', value: 'old' },
  { key: 'D', value: 'new' }, { key: 'TOKEN', value: 'secret-token-1', masked: true },
  { key: 'SHORT', value: 'abc', masked: true }, { key: 'U', value: 'ünï' }, { key: 'PCT', value: '%A%' },
  { key: 'WS', value: ' ', masked: true },
  { key: 'NBSP', value: "\u00a0", masked: true }, { key: 'NUL', value: "\0", masked: true }
].freeze

STRINGS = [
  '$$A $A', 'x-$A-${A}-%A%-$$A-$UNDEF-end', '${A', '$A_', '$A1', '${A}1', '%A', '%A%%', '%%A%', '$', '%', '${}',
  '$DIR/a.yml', '${DIR}/a.yml', '%DIR%/a.yml', '$NOPE/a.yml', '$B', '$F', '$D', '$E-x', '$1A', '$_', '${_}',
  'a$Ab', '$Aé', 'é$U', '$PCT', 'https://x/$TOKEN/a.yml', '$A$A$A', '$A%A%${A}', '${A }', '${ A}', '$-A', '',
  'no variables here', '$TOKEN', 'project/$SHORT', '%TOKEN%'
].freeze

MASK = [
  'https://gitlab.com/secret-token-1/a.yml', 'abc abcabc', 'secret-token-1secret-token-1', 'nothing', '',
  'a b c', '  ', "a\u00a0b", "\u00a0", "a\0b"
].freeze

collection = Gitlab::Ci::Variables::Collection.new(VARIABLES)
lazy = -> { collection.to_lazy_hash }

def mask_from(collection, string)
  collection.reduce(string.dup) do |str, variable|
    variable[:masked] ? Gitlab::Ci::MaskSecret.mask!(str, variable[:value]) : str
  end
end

puts JSON.pretty_generate(
  'ruby' => RUBY_VERSION,
  'variables' => VARIABLES.map { |v| v.transform_keys(&:to_s) },
  'expand' => STRINGS.map do |s|
    { 'in' => s, 'expand' => ExpandVariables.expand(s, lazy), 'expand_existing' => ExpandVariables.expand_existing(s, lazy) }
  end,
  'sort' => SORTS.to_h do |name, list|
    input = list.map { |k, v, *flags| { key: k, value: v }.merge(flags.to_h { |f| [f, true] }) }
    out = Gitlab::Ci::Variables::Collection.new(input).sort_and_expand_all
    values = out.map { |v| name == 'limit' ? [v.key, v.value.bytesize] : [v.key, v.value] }
    [name, { 'in' => name == 'limit' ? nil : list, 'errors' => out.errors, 'out' => values }]
  end,
  'names' => NAMES.map do |n|
    { 'in' => n, 'slug' => Gitlab::Utils.slugify(n), 'group' => Gitlab::Utils::Job.group_name(n) }
  end,
  'mask' => MASK.map { |s| { 'in' => s, 'out' => mask_from(collection, s) } }
)
