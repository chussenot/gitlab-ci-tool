# Records what GitLab's own expression code makes of the statements below:
# loads Gitlab::Ci::Pipeline::Expression from a GitLab checkout (lexer,
# lexemes, parser, statement, UntrustedRegexp) with ActiveSupport and the re2
# gem, and writes testdata/recorded.json, which TestRecorded replays.
#
#   GEM_PATH=/root/oracle/gems/bundle/ruby/3.3.0 ruby internal/expr/testdata/probe.rb \
#     /root/oracle/gitlab > internal/expr/testdata/recorded.json
#
# A case with "tool": true is one the Go port reports as not supported even
# though Ruby answers (the answer depends on an object address).
require 'json'
require 'strscan'
require 'active_support'
require 'active_support/core_ext'
require 're2'

g = ARGV.fetch(0)
require "#{g}/gems/gitlab-utils/lib/gitlab/utils/strong_memoize"
module Gitlab
  module SafeRequestStore
    def self.fetch(_key)
      yield
    end
  end
end
require "#{g}/gems/gitlab-utils/lib/gitlab/untrusted_regexp"
require "#{g}/gems/gitlab-utils/lib/gitlab/untrusted_regexp/ruby_syntax"
module Gitlab
  module Ci
    module Pipeline
      module Expression
        ExpressionError = Class.new(StandardError)
      end
    end
  end
end
e = "#{g}/gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression"
require "#{e}/token"
%w[base operator value logical_operator unary_operator].each { |f| require "#{e}/lexeme/#{f}" }
Dir["#{e}/lexeme/*.rb"].sort.each { |f| require f }
require "#{e}/lexeme/pattern/regular_expression"
require "#{e}/lexer"
require "#{g}/lib/gitlab/ci/pipeline/expression/parser"
require "#{g}/lib/gitlab/ci/pipeline/expression/statement"

S = Gitlab::Ci::Pipeline::Expression::Statement
EE = Gitlab::Ci::Pipeline::Expression::ExpressionError

VARS = {
  'A' => 'a', 'B' => 'b', 'E' => '', 'WS' => " \t", 'NBSP' => "\u00a0", 'T' => 'true', 'F' => 'false',
  'X' => 'abcde', 'PAT' => '/^ab/', 'PATI' => '/^AB/i', 'BADPAT' => '/a(/', 'ML' => "junk\n/^ab/",
  'REF' => '$A', 'FLAG' => 'on', 'ONE' => '1', 'TWO' => '2', 'CI_COMMIT_TAG' => 'v1.2',
  'CI_COMMIT_BRANCH' => 'main', 'SL' => 'a/b', 'SLPAT' => '/a\/b/', 'NL' => "x\na", 'U' => 'ünï',
  'NOTPAT' => 'abc', 'CPAT' => '/\C/', 'GREEK' => 'αβ', 'BIGPAT' => '/\P{^L}{1000}/'
}.freeze
INPUTS = { 'foo' => 'x', 'a-b' => 'y', 'on' => true, 'off' => false, 'n' => 3, 'f' => 3.0, 'm' => 2.5, 'z' => 0 }.freeze

STATEMENTS = [
  # include-forms fixtures
  %q{$A == '1' && ($B == '2' || $C)}, '$A ==', '$FLAG =~ /^o/', %q{$FLAG == 'on'}, '$NOPE', '$A',
  %q{$A == 'x'}, '$CI_COMMIT_BRANCH == "main"', '$CI_COMMIT_TAG =~ /^v\d+/', %q{$ONE == '1' && ($TWO == '2' || $C)},
  # parser quirks
  '$A "a" ==', '== $A "a"', '$A !', '$A == "a" == true', '!$A == "b"', '!$E == true',
  '$A == "a" || $B == "x" && $E', '($A == "a" || $B == "x") && $E', '!', '(', '($A', '$A)', '$A $B', ')',
  '()', '(($A))', '((($A == "a")))', '$A == ($B', '"a" ("b")', '$A && && $B', '&& $A', '$A ||', '! !',
  '', '   ', "\v", "$A\v==\v\"a\"", "$A\n==\n'a'",
  # truthiness
  '$E && "x"', '$E || "x"', '$WS', '!$WS', '$WS && "x"', '$NBSP', '!$NBSP', '$E', '!$E', '!$NOPE',
  '!/a/', '!"x"', '!null', '!!$A', '$A && /a/', '/a/', '/a/i', 'null || $E', '$NOPE && $A', 'false || null',
  'true', 'false', 'null', '"x"', "''",
  # equality
  '$NOPE == null', '$E == null', '$A != null', '$T == true', '$A == true', 'true == $T', 'true == "true"',
  'false == $F', 'null == null', '$NOPE == $NOPE2', '/a/ == /a/', '/a/i == /a/', '"a" == /a/', 'null == /a/',
  '$REF == "$A"', '"a" == \'a\'', '$T == \'true\'', 'true != "true"', 'true == false', 'true == null',
  '$A == "a"', '$A=="a"', '$A!=$B', '$A != "a"',
  # matching
  '$NOPE =~ /^$/', '$X =~ $BADPAT', '"a(" =~ $BADPAT', '"bcd" =~ $X', '$X =~ "/^ab/"', '$X =~ $ML',
  '$X =~ $PAT', '$X !~ $PAT', '$X =~ $PATI', '$X !~ $NOPE', '$X =~ $NOPE', '$A =~ false', '$A !~ false',
  '$A !~ null', '$A =~ null', 'true =~ "true"', 'null =~ "x"', 'null =~ /^$/', 'false =~ /fal/',
  '$X =~ "abc"', '$X =~ $NOTPAT', '"abc" =~ $X', '$X !~ "abc"', '"abc" !~ $X', '$NL =~ /^a$/', '$NL =~ /^a$/m',
  '$A =~ /A/i', '$NL =~ /x.a/', '$NL =~ /x.a/s', '$A =~ /a+?/U', '$A =~ /a/ism', '$SL =~ /a\/b/',
  '$SL =~ $SLPAT', '$U =~ /^.{3}$/', '$GREEK =~ /^\p{Greek}+$/', '$A =~ /[[:alpha:]]/', '$X =~ /(a)(b)/',
  '$X =~ /(?P<n>a)/', '$X =~ /(?<n>a)/', '$A =~ /\Qa/', '$A =~ /\Qa\E/', '$A=~/a/', '$A =~ /a/ && $B =~ /b/',
  '$X =~ /^abcde$/', '$X =~ /bcd/', '$X !~ /bcd/', '$A =~ /a\//', '$A =~ /a\\\\/',
  # lexer
  '${A}', '$1A', '$A-B', '"a\"b"', '123', 'nullx', '$nullable', 'truex', 'true1', 'true$A', '"it\'s"',
  "'say \"hi\"'", '/a/x', '/a//', '/a\/b/', '//', '/\\/', '/a', '/(?=a)/', '/a{1001}/', '/(/', '/\p{Garay}/',
  '$A == "a" && $B =~ /(/', "$A =~ /a\n/", '"a', '$', '$[[ inputs.foo ]]', '$[[inputs.foo]] == "x"',
  '$[[ inputs.a-b ]] == "y"', '$[[ inputs.on ]] == true', '$[[ inputs.on ]] == "true"', '$[[ inputs.off ]]',
  '!$[[ inputs.off ]]', '$[[ inputs.nope ]]', '$[[ inputs.foo ]', '$[[ input.foo ]]', '=', '&', '|', '~',
  'a', '$A == "a" ;', '$A =~ /a/ismU', '"é" == "é"', '$U == "ünï"',
  # number inputs
  '$[[ inputs.n ]]', '$[[ inputs.z ]]', '!$[[ inputs.z ]]', '$[[ inputs.z ]] && "x"', '$[[ inputs.n ]] == "3"',
  '"3" == $[[ inputs.n ]]', '$[[ inputs.n ]] != "3"', '$[[ inputs.n ]] == $[[ inputs.f ]]',
  '$[[ inputs.n ]] == $[[ inputs.m ]]', '$[[ inputs.n ]] == null', '$[[ inputs.n ]] == true',
  '$[[ inputs.n ]] =~ /^3$/', '$[[ inputs.f ]] =~ /^3\.0$/', '$[[ inputs.m ]] !~ /^2/', '$[[ inputs.n ]] =~ "a3"',
  # token limit: 99 tokens lex, 100 do not
  "#{'!' * 98}$A", "#{'!' * 99}$A", "$A#{' || $A' * 49}", "$A#{' || $A' * 49} || $A"
].freeze

# Expected TOOL in Go: Ruby's answer depends on an object address, or on an
# RE2 behaviour the tool does not decide.
TOOL = ['/a/ =~ /b/', '/a/ !~ "x"', '$A =~ /\C/', '$A =~ $CPAT', '$A =~ $BIGPAT'].freeze
CRASH = ['/a/ == "a"', '/a/ == null', '/a/ != $A', '$A =~ true', '$A !~ true', '/a/ == true',
         '$A =~ $[[ inputs.n ]]', '$[[ inputs.n ]] == /a/', '/a/ == $[[ inputs.n ]]'].freeze

def enc(value)
  case value
  when nil then { 't' => 'nil' }
  when true, false then { 't' => 'bool', 'v' => value }
  when String then { 't' => 'string', 'v' => value }
  when Numeric then { 't' => 'number', 'v' => value.to_s }
  when Gitlab::UntrustedRegexp then { 't' => 'regexp', 'v' => value.source }
  else { 't' => "unexpected #{value.class}" }
  end
end

def run
  yield
rescue EE => e
  { 'error' => e.message }
rescue StandardError => e
  { 'crash' => e.class.name }
end

cases = (STATEMENTS + TOOL + CRASH).map do |stmt|
  env = VARS.merge(inputs: INPUTS) # Input reads variables[:inputs]
  {
    'stmt' => stmt,
    'tool' => TOOL.include?(stmt),
    'parse' => run { S.new(stmt).parse_tree && { 'ok' => true } },
    'valid' => run { { 'v' => S.new(stmt).valid? } },
    'value' => run { { 'v' => enc(S.new(stmt, env).evaluate) } },
    'truthful' => run { { 'v' => S.new(stmt, env).truthful? } }
  }
end

puts JSON.pretty_generate('ruby' => RUBY_VERSION, 'variables' => VARS, 'inputs' => INPUTS, 'cases' => cases)
