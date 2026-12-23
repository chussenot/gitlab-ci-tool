# Records what Ruby's Array#join and string interpolation make of the Strings
# GitLab builds messages from: every sequence of one to four parts, with each
# separator the callers of tree.Join pass. TestRecordedJoins replays both
# recordings. Plain Ruby, no GitLab checkout and no gems; run it once per Ruby
# the profile supports (ADR-0011):
#
#   mise exec ruby@3.3.14 -- ruby internal/tree/testdata/probe.rb > internal/tree/testdata/recorded-3.3.14.json
#   mise exec ruby@3.4.13 -- ruby internal/tree/testdata/probe.rb > internal/tree/testdata/recorded-3.4.13.json
#
# A row is [parts, separator, join, interpolation]: each letter of parts is a key
# of "parts"; an answer is "<encoding>:<bytes in hex>", or "!<exception class>".
# The interpolation is a literal "#{a}<separator>#{b}".

require 'json'

PARTS = {
  'a' => 'a',       # ASCII text
  'u' => 'é',       # non-ASCII UTF-8 text
  'b' => 'b'.b,     # ASCII binary
  'n' => 'ø'.b,     # non-ASCII binary
  'e' => '',        # empty
  '0' => nil
}.freeze
SEPARATORS = ['', ', ', ':'].freeze

def answer
  s = yield
  "#{s.encoding.name}:#{s.unpack1('H*')}"
rescue StandardError => e
  "!#{e.class}"
end

rows = (1..4).flat_map { |n| PARTS.keys.repeated_permutation(n).to_a }.flat_map do |keys|
  p = keys.map { |k| PARTS.fetch(k) }
  SEPARATORS.map do |sep|
    literal = '"' + Array.new(p.size) { |i| "\#{p[#{i}]}" }.join(sep) + '"'
    [keys.join, sep, answer { p.join(sep) }, answer { eval(literal) }]
  end
end

puts '{'
puts %("ruby": #{JSON.generate(RUBY_VERSION)},)
puts %("parts": #{JSON.generate(PARTS.transform_values { |v| v && [v.encoding.name, v.unpack1('H*')] })},)
puts %("rows": [), rows.map { |r| JSON.generate(r) }.join(",\n"), ']'
puts '}'
