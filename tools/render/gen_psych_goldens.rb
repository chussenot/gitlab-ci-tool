# frozen_string_literal: true

# Generates testdata/render/psych.json: values and the exact text Ruby's
# `to_yaml` (Psych, libyaml) produces for them. Run with each Ruby of the pin
# (ADR-0011), Ruby 3.4.13 (Psych 5.2.2) and Ruby 3.3.14 (Psych 5.1.2):
#   ruby -ryaml -rjson -rbase64 tools/render/gen_psych_goldens.rb > testdata/render/psych.json
#   ruby -ryaml -rjson -rbase64 tools/render/gen_psych_goldens.rb > testdata/render/psych-ruby-3.3.14.json
# The Go tests read the committed file and need no Ruby.
require 'yaml'
require 'json'
require 'base64'

srand(20261217)

def enc(v)
  case v
  when Hash then v.each_with_object({}) { |(k, x), h| h[k] = enc(x) }
  when Array then v.map { |x| enc(x) }
  when Symbol then { '$sym' => v.to_s }
  when Float
    return { '$float' => 'nan' } if v.nan?
    return { '$float' => v.positive? ? 'inf' : '-inf' } if v.infinite?
    v
  when Integer then v.bit_length > 62 ? { '$bigint' => v.to_s } : v
  when String
    v.encoding == Encoding::BINARY && !v.ascii_only? ? { '$bytes' => Base64.strict_encode64(v) } : v
  else v
  end
end

cases = []
add = lambda do |name, v|
  yaml = v.to_yaml
  cases << { 'name' => name, 'value' => enc(v), 'yaml' => yaml }
rescue StandardError => e
  warn "skip #{name}: #{e.class}"
end

hard = [
  'on', 'off', 'yes', 'no', 'true', 'false', 'True', 'NO', 'y', 'Y', 'n', 'N', 'null', 'Null', '~', '', ' ', '  ',
  '1.0', '1', '010', '08', '0x1F', '0b11', '1_000', '1,000', '+1', '-1', '.5', '1.', '.inf', '-.inf', '.nan', '1e3', '1.5e+3',
  '12:30', '1:20:30', '1:20:30.5', '2001-01-01', '2001-02-30', '2001-13-01', '2001-1-1', '2001-01-01 12:00:00',
  '2001-01-01 12:00:00.', '2001-01-01T12:00:00Z', '2001-01-01 12:00:00 +05:30', '2001-01-01 24:00:00', '2001-01-01 25:00:00',
  '2001-01-01 12:00:00 +99:00', '2001-02-31 12:00:00', ':sym', ':', '::x', ':"quoted"', '<<', '<< ', '- a', '-a', '-', '--', '---', '...',
  '? a', '?a', ': a', 'a: b', 'a:b', 'a #b', 'a#b', '#a', 'a:', ' a', 'a ', "a\tb", "\ta", 'a, b', '[a]', '{a}', '*a', '&a', '!a', '|a', '>a',
  "'a'", '"a"', "it's", 'say "hi"', '%a', '@a', '`a', '/bin/sh', './x', '.pre', '.post', '$VAR', '${X}', '=', '~x', '=~', 'é', '日本語', '😀',
  "a\u0085b", "a\u2028b", "a\u00a0b", "\u00a0a", "a\u0001b", "a\u007fb", "\uFEFFa", "a\r\nb", "a\rb",
  "a\nb", "a\nb\n", "a\n", "\n", "\n\n", "a\n\n", "a\n\n\n", "a\nb\n\n", "\na", " a\nb", "a\n b", "a \nb", "a\n\nb", "a\n  b\nc",
  "line1\nline2\nline3\n", "echo a\necho b", "a: b\nc: d", "a\nb\tc", "a\n\tb", "trailing \n", "a\n\n b",
  'x' * 70, 'x' * 200, ('word ' * 30).strip, ('word ' * 30), "#{'a' * 75} b c d", "#{'a' * 79} b", "#{'a' * 80} b",
  ('a b ' * 40).strip, "#{'a ' * 40}  b", "'#{'word ' * 30}'", "\"#{'word ' * 30}\"", "#{'word ' * 30} \"x\"", ('word: ' * 30).strip,
  "#{'w ' * 50}\u00e9\u00e9", "#{'é ' * 50}", "#{'w ' * 50}\t", "#{'word ' * 30}\n", "#{'word ' * 30}\nmore",
  "- #{'word ' * 30}", "'#{'word  ' * 30}", "#{'x' * 130}", "#{'x y ' * 40}\n  z\n",
  '0', '-0', '0.0', 'a' * 129, 'é' * 129
]
hard.each_with_index do |s, i|
  add.call("string #{i}", { 'k' => s })
  add.call("seq #{i}", [s])
  add.call("key #{i}", { s => 1 })
  add.call("nested #{i}", { 'a' => { 'b' => [s, { 'c' => s }] }, 'd' => [[s]] })
  add.call("root #{i}", s)
end

misc = {
  'empty map' => {}, 'empty seq' => [], 'nil' => nil, 'nil value' => { 'a' => nil, 'b' => [nil, 1] },
  'bool' => { 'a' => true, 'b' => false }, 'ints' => { 'a' => 0, 'b' => -5, 'c' => 2**62, 'd' => 2**70, 'e' => -2**70 },
  'floats' => { 'a' => 1.0, 'b' => 1.5, 'c' => -0.0, 'd' => 1e20, 'e' => 1e-5, 'f' => 0.0001, 'g' => 1e15, 'h' => 1e16, 'i' => 123456789.123456789,
                'j' => Float::INFINITY, 'k' => -Float::INFINITY, 'l' => Float::NAN, 'm' => 100.0, 'n' => 5e-324, 'o' => 1.7976931348623157e308,
                'p' => 0.1, 'q' => 1234567890123456.0, 'r' => 12345678901234567.0,
                's' => 1234567890123456.8, 't' => -1234567890123456.8, 'u' => 1000000000000000.1 },
  'symbols' => { 'a' => :foo, 'b' => :'foo bar', 'c' => :'', 'd' => :'1', 'e' => [:x, :y], 'f' => :'a:b' },
  'empty nested' => { 'a' => {}, 'b' => [], 'c' => [[], {}], 'd' => [{}, []] },
  'seq of seqs' => [[1, 2], [3, [4, 5]], []],
  'seq of maps' => [{ 'a' => 1, 'b' => 2 }, { 'c' => [1, 2] }, {}],
  'map of seqs' => { 'a' => [1, 2], 'b' => [[1], [2]], 'c' => [{ 'd' => 1 }] },
  'deep' => { 'a' => { 'b' => { 'c' => { 'd' => [{ 'e' => [1, { 'f' => 2 }] }] } } } },
  'bytes' => { 'a' => "\xff\xfe\x00".b, 'b' => "abc".b, 'c' => "caf\xC3\xA9".b },
  'script' => { 'job' => { 'script' => ['echo "a"', "echo 'b'", 'if [ -z "$X" ]; then exit 1; fi', 'a: b', '- c', "multi\nline"], 'image' => 'ruby:3.4' } },
  'long key' => { ('k' * 130) => 1, ('k k ' * 40) => 2, "multi\nkey" => 3, '' => 4, ' ' => 5 },
  'keys needing quotes' => { 'on' => 1, 'yes' => 2, 'null' => 3, '1' => 4, '1.5' => 5, '.pre' => 6, 'a b' => 7, 'a: b' => 8, '<<' => 9, '~' => 10, 'y' => 11, 'n' => 12 },
  'literal in seq' => ["a\nb\n", "c\nd"], 'literal in nested' => { 'a' => [{ 'b' => "x\ny\n" }] },
  'keep chomp' => { 'a' => "x\ny\n\n", 'b' => 'z' }, 'keep at end' => { 'a' => "x\ny\n\n" }, 'keep root' => "x\ny\n\n",
  'leading space block' => { 'a' => " x\ny\n" }, 'leading break block' => { 'a' => "\nx\ny" },
  'document-like' => { 'a' => "---\nx", 'b' => '--- x', 'c' => '... x' }
}
misc.each { |n, v| add.call(n, v) }

# Random strings.
alpha = ['a', 'b', 'Z', '0', '1', '9', ' ', ' ', ' ', "\n", "\t", ':', '#', '-', '.', ',', "'", '"', '[', ']', '{', '}', '!', '&', '*', '|', '>',
         '%', '@', '`', '?', '~', '_', 'y', 'n', 'é', '日', '😀', '\\', "\u0085", "\u2028", "\u00a0", "\r", 'e', '+', 'x', 'T', 'Z', '/', '=']
300.times do |i|
  s = Array.new(rand(0..14)) { alpha.sample }.join
  add.call("rand #{i}", { 'k' => s, s => [s] })
end
numeric = ['0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '_', ',', '.', ':', '-', '+', 'e', 'E', 'x', 'b', 'a', 'f', ' ', 'T', 'Z']
400.times do |i|
  s = Array.new(rand(1..12)) { numeric.sample }.join
  add.call("num #{i}", { 'k' => s })
end
mixed = ['yes', 'no', 'on', 'off', 'true', 'false', 'null', 'nil', 'y', 'n', 'T', 'F', '~', 'o', 'N', 'Y', 'ON', 'Off', 'NULL', "\n", ' ', 'x']
300.times do |i|
  s = Array.new(rand(1..3)) { mixed.sample }.join(['', ' ', "\n"].sample)
  add.call("word #{i}", { 'k' => s })
end
# Dates and times.
200.times do |i|
  s = format('%04d-%d-%d', rand(0..9999), rand(0..14), rand(0..33))
  s += [' ', 'T', 't', '  '].sample + format('%d:%02d:%02d', rand(0..26), rand(0..61), rand(0..61)) if rand < 0.6
  s += ['', '.', '.5', '.123456', ' Z', 'Z', '+5', '-05:30', ' +0530', '+25', '+23:59', '-24:00', '+123'].sample if s.length > 10
  add.call("time #{i}", { 'k' => s })
end
# Random trees.
def tree(depth)
  case rand(depth > 3 ? 4 : 7)
  when 0 then [nil, true, false, rand(-10..1000), rand * 100, :sym, 'str'].sample
  when 1 then %w[build test deploy .pre on 1.0 yes a:b x\ y].sample
  when 2 then "l1\nl2#{"\n" if rand < 0.5}"
  when 3 then Array.new(rand(0..3)) { rand(10) }
  when 4 then Array.new(rand(0..4)) { tree(depth + 1) }
  else Array.new(rand(0..4)).each_with_object({}) { |_, h| h[%w[a b c d script image stage on 1].sample + rand(3).to_s] = tree(depth + 1) }
  end
end
150.times { |i| add.call("tree #{i}", { 'root' => tree(0) }) }

puts JSON.pretty_generate(cases)
