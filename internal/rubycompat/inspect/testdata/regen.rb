# frozen_string_literal: true

# Regenerates cases-<ruby version>.json: Ruby's own #inspect and #to_s of each
# value below. Run it once per Ruby the profile supports (ADR-0011):
#
#   ruby internal/rubycompat/inspect/testdata/regen.rb > internal/rubycompat/inspect/testdata/cases-$RUBY_VERSION.json
#
# Values are written as typed JSON (bytes and floats in hex) so that the Go test
# rebuilds the same value; outputs are hex of the bytes, since invalid UTF-8 is
# not JSON.

require 'json'
Encoding.default_external = Encoding::UTF_8
Encoding.default_internal = nil

def u(s) = s.dup.force_encoding(Encoding::UTF_8)
def bin(s) = s.dup.force_encoding(Encoding::BINARY)

def enc(v)
  case v
  when nil then { t: 'nil' }
  when true, false then { t: 'bool', v: v }
  when Integer then { t: 'int', v: v.to_s }
  when Float then { t: 'float', bits: [v].pack('G').unpack1('H*') }
  when Symbol then { t: 'sym', hex: v.to_s.b.unpack1('H*') }
  when String then { t: v.encoding == Encoding::BINARY ? 'bin' : 'str', hex: v.b.unpack1('H*') }
  when Array then { t: 'seq', items: v.map { enc(_1) } }
  when Hash then { t: 'map', entries: v.map { |k, x| [enc(k), enc(x)] } }
  else raise "unsupported #{v.class}"
  end
end

strings = [
  '', 'a', 'hello world', 'a"b', 'a\\b', "a\tb\nc\rd", "\f\v\b\a", "\x00", "\x01\x02\x1f", "\x7f", "\e", "a\eb",
  '#', '#{x}', '#$x', '#@x', '#@@x', '#a', "\#{", '##{x}', '#$', '#@', 'a#', '#{', '$[[ inputs.x ]]',
  "\u00e9", "\u00a0", "\u200b", "\u2028", "\u2029", "\ufeff", "\u0085", "\u00ad", "\u{1F600}", "\u{10FFFF}",
  "\ue000", "\u0300", "\u3042", "日本語", "\u{1F1EB}\u{1F1F7}", "\u{e0001}", "\u{fffe}", "\u{ffff}", "\u0378",
  "\xff", "a\xffb", "\xc3", "\xc3\x28", "\xe2\x82", "\xf0\x9f\x98", "\xed\xa0\x80", "\xc0\x80", "\xf4\x90\x80\x80",
  "é\xffé", 'multi
line', " leading", "trailing ", "tab\t", 'true', 'nil', '1.0', '-1', 'null',
].map { u(_1) }
binaries = ['', 'abc', "\x00\xff", "\xc3\xa9", "\e#{'{'}", "\#{x}", "\x7f\x80", "a\"b\\c", "\n\t"].map { bin(_1) }
symbols = %i[a abc a_b A Foo foo? foo! foo= []= [] + - * / ** == != <=> === =~ ! !~ -@ +@ ` ~ _ _1 @a @@a $a $1 $~
             a? Foo? nil true] +
          ['a b', '', '9a', 'a-b', 'a?b', '$-w', '@1', "a\n", 'é', "\u00e9t\u00e9", "\u2028", 'a=', 'a?=', 'a!=', '=', '@',
           '$', 'a]', 'Foo=', 'a.b', 'a:b', 'a b c', "\"", "a\\b", "\#{x}", "\e", "\u3042", 'ABC', 'a1', '1'].map(&:to_sym)
ints = [0, 1, -1, 42, -42, 10**18, 2**62, 2**63 - 1, 2**63, -(2**63), -(2**63) - 1, 2**64, 10**30, -(10**30), 2**200, -(2**200)]
floats = [0.0, -0.0, 1.0, -1.0, 0.1, 0.5, 1.5, 3.14, 100.0, 1e15, 1e16, 9_999_999_999_999_998.0, 1.0e16, 1e17, 1.5e300,
          1e100, 1e-4, 1e-5, 0.0001, 0.00001234, 0.001, 123_456_789.123456789, 1.0 / 3, 2.0 / 3, 1e22, 1e23, 5e-324,
          Float::MAX, Float::MIN, Float::EPSILON, Float::INFINITY, -Float::INFINITY, Float::NAN, 0.30000000000000004,
          100_000_000_000_000.0, 123_456_789_012_345_680.0, 12_345_678_901_234_567.0, 1.0e-10, -1.5e-7, 4.35, 2.5e-5, 9.999e15]
scalars = [nil, true, false] + ints + floats + strings + binaries + symbols
arrays = [
  [], [nil], [true, false], [1, 2, 3], [1.0, 1e20, -0.0], ['a', :b], [[]], [[1, [2, [3]]]], [{}], [{ a: 1 }],
  [Float::NAN, Float::INFINITY], [2**70, 'é', "\xff"], [bin("\xc3\xa9")], [nil, nil], ['a b', :'a b'],
  ["\e", "\#{x}", '#$a'], [[], {}, nil], %w[a b c], [1, 'two', :three, 4.0, nil, true],
]
hashes = [
  {}, { a: 1 }, { 'a' => 1 }, { 'a' => 1, b: 2 }, { a: 1, 'b' => 2, 3 => 4, nil => 5, 1.5 => 6, true => 7 },
  { 'a b': 1 }, { '': 1 }, { 'a?': 1, 'b!': 2, 'c=': 3, '+': 4, '[]': 5, '@x': 6, '$y': 7, 'A': 8, '9a': 9 },
  { a: { b: { c: [] } } }, { 'k' => [1, { x: nil }] }, { [1] => 2 }, { {} => 1 }, { { a: 1 } => { 'b' => 2 } },
  { nil => nil }, { 1 => 1.0 }, { 1.0 => 'x' }, { 2**70 => 2**71 }, { u("\xff") => 1 }, { "é": 1 }, { "\u2028": 1 },
  { 'a' => :b, c: 'd' }, { nil: 1, true: 2, false: 3 }, { 'a"b' => 'c\\d' }, { bin("\x80") => bin("\x81") },
  { Float::NAN => 1 }, { -0.0 => 1 }, { 'x' => "\#{y}" }, { a: [1, 2], b: { c: 3 } }, { 'with space': 'v', plain: 'v' },
  { "a-b": 1, "a.b": 2, "a:b": 3 },
]
values = scalars + arrays + hashes
raise "need >= 150 values, have #{values.size}" if values.size < 150

hex = ->(s) { s.b.unpack1('H*') }
puts JSON.pretty_generate({
  ruby: RUBY_VERSION,
  cases: values.map { |v| { value: enc(v), inspect: hex.(v.inspect), to_s: hex.(v.to_s) } }
})
