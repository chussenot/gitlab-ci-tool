# Records what GitLab's own Clause.compile_regexp and Ruby's Regexp make of the
# patterns below: loads the clause from a GitLab checkout and writes
# recorded-<ruby>.json, which TestRecorded replays. Run it once per Ruby the
# profile supports (ADR-0011):
#
#   GEM_PATH=$ORACLE_BUNDLE_PATH/ruby/3.3.0 ruby -E UTF-8 \
#     internal/rubycompat/onigmo/testdata/probe.rb /root/oracle/gitlab \
#     > internal/rubycompat/onigmo/testdata/recorded-3.3.14.json
#
# Each pattern gets one letter per path: T (match), F (no match); or the
# message of the RegexpError. "outside" patterns are the ones the Go package
# refuses although Ruby may take them: recorded to show why, or that nothing
# but the closed list keeps them out. "slow" ones are in the list, and Ruby
# passes GitLab's 50 ms on the path given with them.

require 'json'
require 'active_support'
require 'active_support/core_ext'
$VERBOSE = nil

module Gitlab
  module Ci
    module Build
      class Rules
        class Rule
        end
      end
    end
  end
end
load "#{ARGV.fetch(0)}/lib/gitlab/ci/build/rules/rule/clause.rb"
CLAUSE = Gitlab::Ci::Build::Rules::Rule::Clause

RANDOM = Random.new(20_261_222)

def pick(list)
  list[RANDOM.rand(list.size)]
end

PATHS = (
  ['', 'a', 'b', 'ab', 'ba', 'aa', 'aab', 'abab', 'A', '1', '12', '_', '-', '.', '/', 'é', 'éa', 'aé', 'É', '٣', 'あ', "\u{1F600}",
   'a b', ' ', "a\nb", "\n", "\na", "a\n", "a\n\nb", "b\na", "\u2028", "a\u2028b", "a\rb", "\t", '{a}', 'a{b', '}', ']', 'a]', '$', '^', '\\', '|', '(', ')',
   '*', '+', '?', '#', '&', '~', '"', "'", '`', '<', '>', '=', '!', '%', '@', ':', ';', ',', '-a', 'a-b', 'x' * 100, 'x' * 101,
   'src/a.rb', 'src/a.js', 'src/lib/deep/x_y-1.rb', 'src/a.rb.bak', 'docs/index.md', 'README.md', 'a.rb', 'xrb', 'Dockerfile',
   'app/models/user.rb', 'spec/a_spec.rb', 'v1.2.3', 'v10.20.30/x', '.gitlab-ci.yml', 'ci/$DIR/x', 'ci/${DIR}/x', 'été/à.md'] +
  Array.new(60) { Array.new(RANDOM.rand(1..7)) { pick(['a', 'b', 'c', 'a', 'b', '/', '.', '1', '-', '_', 'é', "\n"]) }.join }
).uniq

PUNCTUATION = (0x21..0x7e).map(&:chr).grep(/[^A-Za-z0-9]/)

SUBSET = [
  '', '^src/', '\.(rb|js)$', '^src/.*\.rb$', 'src|docs', '^(src|docs)/', '(?:src|docs)/[^/]+$', '\Asrc/', '\.rb\z', '^$', '^', '$', '\A\z',
  '^[A-Z]', '[a-z]+', '[^a-z]', '[a-z0-9_]+\.md', '[a-c-]', '[-a]', '[^-a]', '[a.]', '[.]', '[$]', '[(|)]', '[*+?]', '[\]]', '[\[]', '[\\\\]',
  '[\-]', '[a\-c]', '[\^]', '[a^]', '[{}]', '[/]', '[é]', '[^é]', '[à-ü]', '[a-é]', '[^a-é]', '[a&b]', '[ -~]', '[^ -~]', '[!-\/]', '[a\/]', '[#]',
  '\d', '\w', '\d+', '\w+', '^\w+$', '^\d+$', 'v\d+\.\d+', '^v\d{1,3}\.\d{1,3}\.\d{1,3}$', '^\w{2}$', '^\w{2,}$', '^\w{1,2}$', '^\w{2,}?$', '^\w{1,2}?$',
  '^a?b', '^a*b', '^a+b', '^a??b', '^a*?b', '^a+?b', 'a{0}', '^a{0}$', '^a{0,1}$', '^(a|b){2}$', '^(a|b){1,3}$', '^(ab)*$', '^(ab)+$', '^(a|ab)*$',
  '^(a|)$', '^(|a)+$', '^(|a)*b', '^(|a){2}$', '^(|a){2}b$', '^(a|){1,2}$', '()', '()a', '(?:)', '^()*$', '^(?:)+a$', 'a|', '|a', '|', '(a|b|)c',
  '(^a)', '(^a|b)', '(a$|b)', '(^a|b)*$', '^(a$|b)+', '(\Aa)', 'a^b', 'a$b', "\u00e9", 'é+', '^é$', '.', '^.$', '^..$', '^.*$', '.*', '.+', 'x{100}', '^x{100}$',
  '${DIR}/', '^${DIR}', '{a}', 'a{b', 'a{b}', '^{a}$', 'a+{b', '}', 'a}', ']', 'a]', 'a|]', 'a-b', 'a b', '#', 'a#b', '&&', '-', ',', '~', '"', "'", '@', '%',
  'a:b', '=', '<', '>', '!', ';', '`', 'a/b', '\/', 'src\/', '\.\.', '((a))', '((a)(b))', '(((a|b)))c', '((a|b)c)+', '[ab][ab]', '[ab]+[bc]+',
  '[{1000}]', '[{5,1000}]', '[\{1001\}]', '\{1001}', '[{1001\}]', '[{1001]', '[{,1001}]', '[{x1001}]', '\\\\g', '[\\\\g]', '^a{0}b$', '^a{0,2}$', 'a{100}',
  '[\w-]', '[\w-]+', '^[\w-]+$', '[-\w]', '[^\w-]', '[^\w-]+', '^[^\w-]+$', '[\w]', '[^\w]', '[\d.]', '^[\d.]+$', '[.\d]', '[^\d.]', '^[^\d.]+$', '[\d]', '[^\d]',
  '[\d-]', '[^-\d]', '[\w.-]+', '^[\w.\/-]+$', '^[\w\/-]+\.rb$', '[\d\w]', '[^\d\w]', '[\d_]', '[a-c\d]', '[\da-c]', '[^a-c\d]', '[é\w]', '^[é\w]+$', '[^é\w]', '[à-ü\d]', '[^à-ü\d]',
  '[\w\-]', '[\w\]]', '[\w^]', '[\w$]', '[ \w]', '[\\\\w]', '[\\\\\w]', '^[\w-]{2}$', '^[\w-]{1,3}?$', '^(?:[\w-]+|[\d.]*)$', '^v[\d.]+\/', '^[\w-]*[^\w-][\w-]*$',
] + PUNCTUATION.map { |c| "\\#{c}" } + PUNCTUATION.map { |c| "^\\#{c}$" } + PUNCTUATION.map { |c| "[\\#{c}]" } + PUNCTUATION.map { |c| "[^\\#{c}]" } +
  (PUNCTUATION - %w[[ ] \\ ^ -]).map { |c| "[#{c}]" } + (PUNCTUATION - %w[[ ] \\ ^ -]).map { |c| "[a#{c}b]" }

OUTSIDE = [
  '(?=a)', '(?!a)', '(?<=a)b', '(?<!a)b', '(?<n>a)', "(?'n'a)", '(?>a)', '(?i)a', '(?i:A)', '(?-i)a', '(?m)a.b', '(?x) a', '(?#c)a', '(?~a)', '(a)\1', '(a)\k<1>',
  '(?<n>a)\g<n>', '(a)?(?(1)b|c)', 'a++', 'a*+', 'a?+', 'a**', 'a+*', 'a?*', 'a*??', 'a{2}+', '^a{2}?$', 'a{2}{2}', 'a+{2}', '(a*)*', '(a+)?', '(a?){2}', '((a+))+',
  '(a{2})*', 'a{101}', 'a{1,101}', 'a{1001}', 'a{,2}', 'a{,}', 'a{2,1}', 'a{ 2 }', 'a{2', 'a{', '{', '{2}', '{}', 'a{}', '\h', '\H', '\s', '\S', '\D', '\W', '\b', '\B', '\Z', '\G',
  '\K', '\R', '\X', '\n', '\t', '\x41', '\101', '\0', '\u0041', '\cA', '\e', '\a', '\p{Alpha}', '\P{Alpha}', '\p{^Alpha}', '\é', '\ ', '\\', '\q', '\C', '\Q', '\E', '\y',
  '[[:alpha:]]', '[a[bc]]', '[a&&b]', '[a-z&&[^b]]', '[\D]', '[\W]', '[^\W]', '[\w-.]', '[\w-z]', '[\w--\/]', '[\w&&a]', '[\w\s]', '[\h]', '[\s]', '[\n]', '[\b]', '[]a]', '[^]a]', '[]', '[^]', '[a-c-e]', '[a-', '[a', '[', '[z-a]', '[a-\d]', '[--a]',
  # Refused on the text of the pattern, wherever the repeat or the call is.
  '[{1001}]', '[x{1001}a]', '[{5,5000}]', '[{2000,}]', '[{ 1001 }]', "[{\v1001\t}]", '[{1000,1001}]', '[{01001}]', '[{5}{1001}]', '[{99999999999999999999}]', '\\\\{1001}',
  '[\\\\{1001}]', 'a{1001}', 'a{1,1001}', 'a{1001}(?=b)', '(?=b){1001}\g<1>', '[\g]', '\\\\\g', '(a)\g<1>',
  # A bound with a leading zero: a repeat for Ruby, five characters for Go.
  'a{01}', '^a{001}$', '^a{00}$', '^a{1,02}$', '^a{01,2}$', '^a{02,}$', '^a{00,1}$', '^a{010}$', '^(?:ab){02}$', 'a{0100}',
  '^*', '$+', '\A?', '\z*', '*a', '+', '?', '(*a)', 'a|*', '(', ')', 'a)', '(a', '((a)', 'a(?', "\t", "a\nb",
]

SLOW = [['a{1,100}' * 3 + 'x\z', 'x' + 'a' * 255], ['[a-c]{1,2}' * 25 + 'x\z', 'x' + 'a' * 255], ['(aa|a){2,25}?a+.(?:a|)(?:.|a)??\w*a??ax\z', 'x' + 'a' * 255]]

# A random pattern of the subset over the alphabet of the random paths.
def random_pattern(depth)
  Array.new(RANDOM.rand(1..3)) do
    Array.new(RANDOM.rand(1..4)) do
      quantifiable = true
      item =
        case RANDOM.rand(depth > 0 ? 12 : 9)
        when 0..3 then pick(['a', 'b', 'c', '1', '/', '\.', '-', '_', 'é'])
        when 4 then pick(['.', '\w', '\d'])
        when 5, 6 then pick(['[ab]', '[^a]', '[a-c]', '[^/]', '[é-]', '[^\n]'.sub('\n', '.'), '[a-é]'])
        when 7 then quantifiable = false; pick(['^', '$', '\A', '\z'])
        when 8 then pick(['a', 'b'])
        else
          body = random_pattern(depth - 1)
          quantifiable = !body.match?(/(?<!\\)(\*|\+|\?(?!:)|\{)/)
          "#{pick(['(', '(?:'])}#{body}#{pick(['', '', '|'])})"
        end
      quantifiable && RANDOM.rand(3) == 0 ? item + pick(['*', '+', '?', '*?', '+?', '??', '{2}', '{1,2}', '{0,2}?', '{1,}', '{2,}?', '{0}']) : item
    end.join
  end.join(pick(['|', '']))
end

def answers(pattern, paths)
  re = CLAUSE.compile_regexp(pattern, timeout: 5)
  { pattern: pattern, linear: Regexp.linear_time?(re), results: paths.map { |s| re.match?(s) ? 'T' : 'F' }.join }
rescue RegexpError => e
  { pattern: pattern, error: e.message }
end

random = Array.new(1500) { random_pattern(2) }.uniq.select { |p| p.length <= 255 }
slow = SLOW.map do |pattern, path|
  re = CLAUSE.compile_regexp(pattern, timeout: CLAUSE::REGEXP_TIMEOUT_SECONDS)
  timed_out = begin
    re.match?(path)
    false
  rescue Regexp::TimeoutError
    true
  end
  { pattern: pattern, path: path, timed_out: timed_out }
end

puts '{'
puts %("ruby": #{JSON.generate(RUBY_VERSION)},)
puts %("paths": #{JSON.generate(PATHS)},)
{ subset: (SUBSET + random).uniq, outside: OUTSIDE.uniq }.each do |name, patterns|
  puts %("#{name}": [), patterns.map { |p| JSON.generate(answers(p, PATHS)) }.join(",\n"), '],'
end
puts %("slow": #{JSON.generate(slow)})
puts '}'
