# frozen_string_literal: true

# Regenerates cases-<ruby version>.json: what Ruby's own
# File.fnmatch?(pattern, path, FNM_PATHNAME | FNM_DOTMATCH | FNM_EXTGLOB)
# answers for every pattern against every path below. Run it once per Ruby the
# profile supports (ADR-0011):
#
#   ruby internal/rubycompat/fnmatch/testdata/regen.rb > internal/rubycompat/fnmatch/testdata/cases-$RUBY_VERSION.json
#
# Each pattern gets one string of results over `paths`: T (true), F (false),
# E (Ruby raised, e.g. ArgumentError for a NUL byte).

require 'json'
Encoding.default_external = Encoding::UTF_8
Encoding.default_internal = nil

FLAGS = File::FNM_PATHNAME | File::FNM_DOTMATCH | File::FNM_EXTGLOB

paths = [
  '', 'a', 'b', 'ab', 'ba', 'aa', 'a/b', 'a/a', 'b/a', 'a/b/c', 'a/b/a', '.a', 'a/.a', '.a/b', './a', 'a/.', '.', '..',
  '/', '/a', 'a/', 'a//b', '*', '?', '[', ']', '{', '}', '{a}', ',', '\\', '-', '!', 'a.b', 'a.rb', 'x.js', 'src/x.js',
  'src/a/b/x.js', 'a/b/c/d.js', '.github/workflows/ci.yml', 'dir/.hidden/f', 'lib/x.so.1', 'Dockerfile', 'dockerfile',
  "\u00e9", "\u00e9a", "a\u00e9", "\u00e9/\u00e9", "\u3042", "\u{1F600}", "a b", "tab\t", "a\nb", "\x00", "a\x00b",
]

symbols = %w[a b * ? [ ] / . { } , \\ - !]
generated = [''] + symbols.flat_map { |x| [x] } +
            symbols.product(symbols).map(&:join) +
            symbols.product(symbols, symbols).map(&:join)

handwritten = [
  '*', '**', '***', '*/', '**/', '**/*', '**/a', '**/**/a', '**/**', '*/*', '*/**', 'a/**', 'a/**/', 'a/**/b', 'a/**/**/b',
  'a**', '**a', 'a**b', '**/*.js', '*.js', '**/*.so.1', '*.so.*', 'src/**/*.js', 'src/**', 'src/*', 'src/*/*.js',
  'src/**/x.js', '**/x.js', '**/.hidden/*', '**/.*', '.*', '.*/*', '*/.*', '**/.github/**/*', '.github/**', '.github/**/*',
  '?', '??', '???', 'a?', '?a', '?/?', '?*', '*?', '*?*', 'a*', '*a', '*a*', 'a*b', 'a*a', '*a*b*', 'a*b*c', '**/a*', '**/*a',
  '[a]', '[ab]', '[!a]', '[^a]', '[a-b]', '[!a-b]', '[^a-b]', '[b-a]', '[a-]', '[-a]', '[]a]', '[a]]', '[]]', '[!]]', '[]', '[!]',
  '[', '[a', '[a-', '[a-b', '[\\]]', '[\\a]', '[a\\-b]', '[a-\\b]', '[\\a-b]', '[*]', '[?]', '[/]', 'a[/]b', '[.]', '[.]a', '[[]',
  '[[:alpha:]]', '[[:digit:]]', '[a-z]', '[A-Z]', '[0-9]', '[a-zA-Z]', '[!a-z]', '*[a-z]', '[a-z]*', '[a-z]/[a-z]', '**/[a-z]',
  '{a,b}', '{a,b}/*', '{a,b}*', '*.{js,ts}', '**/*.{js,ts}', '{a,b', 'a}', '}{', '{', '}', '{}', '{,}', '{a}', '{a,}', '{,a}',
  '{a,{b,c}}', '{a,b}{a,b}', '{a,b}/{a,b}', '{{a,b},c}', 'a{b', 'a{b}', '{a,b}}', '{{a,b}', '{a\\,b,c}', '{a,b\\}}', '\\{a,b\\}',
  'src/{a,b}/**/*.js', '{src,lib}/**', '{src,lib}/**/*.{js,so.1}', '*.{rb}', '{*.rb,*.js}', '{a/b,c}', '{a/**,b}', '{**/a,b}',
  '\\a', '\\*', '\\?', '\\[', '\\{', '\\\\', '\\', 'a\\', '\\/', 'a\\/b', '\\*\\*', '*\\', '\\.a', '\\.*', '.\\*',
  'a/b', 'a/b/', '/a', '/a/b', './a', 'a/./b', 'a//b', 'a/b/c', 'a/*/c', 'a/**/c', 'a/*', 'a/*/', '*/*/*', '**/*/*', '*/**/*',
  '.a', 'a/.a', '*a', '.*a', '**/.a', 'a/**/.a', '\u00e9', '?', "\u00e9*", "*\u00e9", "[\u00e9]", "[a-\u00e9]", "[\u00e9-\u3042]",
  '[\u3042]', "?\u00e9", "\u{1F600}", "[\u{1F600}]", '?', "a\x00", "\x00", "*\x00", '[a-b', '[a-b]]', '[!a', '[\\', '[a\\', '[a-\\',
  '**/', '**//', '**/ /', 'a/**', 'a**/b', '**b', '**/**b', '***/a', '****/a', '*/**/', '**/**/**/a', 'a/**/**',
  '*.rb', '*.rb*', 'Dockerfile', 'Dockerfile*', '*ockerfile', 'D*', 'd*', '**/Dockerfile', '**/D*',
  'a b', 'a*b', "tab\t", "a\nb", "a?b", "a\n*", "*\n*", "?\n?",
].uniq

patterns = (handwritten + generated).uniq

def run(pattern, path, flags)
  File.fnmatch?(pattern, path, flags) ? 'T' : 'F'
rescue StandardError
  'E'
end

out = patterns.map { |pat| { pattern: pat.b.unpack1('H*'), results: paths.map { |s| run(pat, s, FLAGS) }.join } }
puts JSON.generate({
  ruby: RUBY_VERSION,
  flags: 'FNM_PATHNAME|FNM_DOTMATCH|FNM_EXTGLOB',
  paths: paths.map { _1.b.unpack1('H*') },
  cases: out
})
