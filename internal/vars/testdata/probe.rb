# Records what GitLab's own ExpandVariables, variable collection and
# MaskSecret make of the strings below, and writes testdata/recorded.json,
# which TestRecorded replays.
#
#   GEM_PATH=/root/oracle/gems/bundle/ruby/3.3.0 ruby internal/vars/testdata/probe.rb \
#     /root/oracle/gitlab > internal/vars/testdata/recorded.json
require 'json'
require 'active_support'
require 'active_support/core_ext'

g = ARGV.fetch(0)
require "#{g}/gems/gitlab-utils/lib/gitlab/utils/strong_memoize"
require "#{g}/lib/gitlab/ci/variables/collection"
require "#{g}/lib/gitlab/ci/variables/collection/item"
require "#{g}/lib/gitlab/ci/variables/collection/lazy_hash"
require "#{g}/lib/expand_variables"
require "#{g}/lib/gitlab/ci/mask_secret"

VARIABLES = [
  { key: 'A', value: '1' }, { key: 'B', value: '$A' }, { key: 'E', value: '' }, { key: 'DIR', value: 'ci' },
  { key: 'A_', value: 'u' }, { key: 'F', value: 'content $A', file: true }, { key: 'D', value: 'old' },
  { key: 'D', value: 'new' }, { key: 'TOKEN', value: 'secret-token-1', masked: true },
  { key: 'SHORT', value: 'abc', masked: true }, { key: 'U', value: 'ünï' }, { key: 'PCT', value: '%A%' },
  { key: 'WS', value: ' ', masked: true }
].freeze

STRINGS = [
  '$$A $A', 'x-$A-${A}-%A%-$$A-$UNDEF-end', '${A', '$A_', '$A1', '${A}1', '%A', '%A%%', '%%A%', '$', '%', '${}',
  '$DIR/a.yml', '${DIR}/a.yml', '%DIR%/a.yml', '$NOPE/a.yml', '$B', '$F', '$D', '$E-x', '$1A', '$_', '${_}',
  'a$Ab', '$Aé', 'é$U', '$PCT', 'https://x/$TOKEN/a.yml', '$A$A$A', '$A%A%${A}', '${A }', '${ A}', '$-A', '',
  'no variables here', '$TOKEN', 'project/$SHORT', '%TOKEN%'
].freeze

MASK = [
  'https://gitlab.com/secret-token-1/a.yml', 'abc abcabc', 'secret-token-1secret-token-1', 'nothing', '',
  'a b c', '  '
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
  'mask' => MASK.map { |s| { 'in' => s, 'out' => mask_from(collection, s) } }
)
