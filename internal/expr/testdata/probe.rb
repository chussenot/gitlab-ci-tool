# Records what GitLab's own expression code makes of the statements below:
# loads Gitlab::Ci::Pipeline::Expression from a GitLab checkout (lexer,
# lexemes, parser, statement, UntrustedRegexp) with ActiveSupport and the re2
# gem, and writes testdata/recorded.json, which TestRecorded replays.
#
#   GEM_PATH=$ORACLE_BUNDLE_PATH/ruby/3.3.0 ruby internal/expr/testdata/probe.rb \
#     /root/oracle/gitlab > internal/expr/testdata/recorded.json
#
# A case with "tool": true is one the Go port reports as not supported even
# though Ruby answers (the answer depends on an object address).
require 'json'
require 'strscan'
require 'active_support'
require 'active_support/core_ext'
require 'fast_blank' # String#blank? is this gem's in GitLab (tools/oracle/lib/boot.rb)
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
  'NOTPAT' => 'abc', 'CPAT' => '/\C/', 'GREEK' => 'αβ', 'BIGPAT' => '/\P{^L}{1000}/',
  'VPAT' => '/^v\d/', 'LIST' => 'main,dev', 'PATNL' => "/^ab/\n", 'PATX' => '/^ab/x', 'PATSP' => ' /^ab/', 'NOBODY' => '//'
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
  "#{'!' * 98}$A", "#{'!' * 99}$A", "$A#{' || $A' * 49}", "$A#{' || $A' * 49} || $A",
  "#{'(' * 49}$A#{')' * 49}", "#{'!' * 98}$A  ", "#{'!' * 98}$A ;", "#{'!' * 99}$A ;", "#{'!' * 97}$A ==",
  # precedence of the operators against one another, and associativity
  '$A || $NOPE && $NOPE2', '($A || $NOPE) && $NOPE2', '$NOPE && $NOPE2 || $A', '$NOPE && ($NOPE2 || $A)',
  '!$A && $NOPE || $B', '!($A && $NOPE)', '!($A == "b")', '!$A =~ /a/', '!$A =~ /b/', '!($A =~ /b/)',
  '!$NOPE == true', '$A == $B || $A =~ /a/', '$A =~ /a/ == true', '$A == "a" =~ /true/', '$A != $B != false',
  '$A =~ /a/ =~ "true"', '$NOPE == $NOPE2 == null', '"b" == $A || $B', '$A && $B == "b"', '($A && $B) == "b"',
  # what && and || return
  '$E && $B', '$E || $B', '$NOPE || $E', '$NOPE || $A', '$A && $NOPE', '$A && $B', 'false || $E', '$WS || $A',
  '($NOPE || $A) == "a"', '($A && null) == null', '/a/ && $A', '!($E || $B)', '!($NOPE || $B)',
  # null, empty and blank
  '$NOPE == ""', '$NOPE != ""', '$E != null', '$E == ""', '$WS == " "', 'null != null', 'null == false', '"" == false',
  'null == "null"', '"" == null', '$NOPE != false', "$F == 'false'", '!false', '!!$WS', '$F', '$F && $A', '$F == true',
  # patterns: where the right operand comes from
  '$CI_COMMIT_TAG =~ $VPAT', '$CI_COMMIT_BRANCH =~ $LIST', '$CI_COMMIT_BRANCH !~ $LIST', '"feature" =~ $LIST',
  '$X =~ ($NOPE || $PAT)', '$X =~ ($A && /b/)', '$X !~ ($NOPE || $NOPE2)', '$X =~ "/z/"', '$X !~ $BADPAT',
  '$X =~ $E', '$X !~ $E', '$X =~ ""', '$E =~ ""', '$NOPE =~ $E', '$NOPE !~ $E', '$NOPE =~ "x"', '$NOPE !~ /./', '$E =~ $X',
  '$NOPE =~ $PAT', '$NOPE =~ $NOPE2', '$X =~ $PATNL', '$X =~ $PATX', '"/^ab/x" =~ $PATX', '$X =~ $PATSP', '$X =~ $NOBODY',
  '$PAT == "/^ab/"', '$PAT == /^ab/', '$PAT =~ $PAT', '$A =~ $REF', '"$A" =~ $REF',
  # pattern literals
  '$A =~ /a/ || $B =~ /a\/b/', '$SL =~ /[/]/', '$A =~ /[^b]/', '$A =~ / a /', '$A =~ /a|b/', '$A =~ /a/Um', '$A =~ /a/i && $B',
  '$A =~ /a/ig', '$A =~ a', "$A =~ 'a", '$A =~', '=~ /a/', '$A =~ /a/ /b/', '$X =~ /^A/', '$X =~ /^A/i', '$X =~ /*a/',
  # \w and \d in a class: ASCII only, but for the letters /i folds to ASCII
  '$CI_COMMIT_TAG =~ /^[\w.-]+$/', '$CI_COMMIT_TAG =~ /^v[\d.]+$/', '$CI_COMMIT_TAG =~ /[^\w-]/', '$CI_COMMIT_BRANCH =~ /[^\w-]/',
  '$U =~ /^[\w-]+$/', '$U =~ /[^\w-]/', '$GREEK =~ /[\w-]/', '$GREEK =~ /^[^\d.]+$/', '"٣" =~ /[\d.]/', '"٣" =~ /[^\d.]/',
  '"ſ" =~ /[\w-]/', '"ſ" =~ /[\w-]/i', '"ſ" =~ /[^\w-]/i', '"-" =~ /^[\w-.]$/', '"b" =~ /[\w-z]/',
  # strings and keywords
  %q{"a'b" == 'a"b'}, '"" == \'\'', "\"a\nb\"", '"a\\nb"', '"$A" == $A', '"a" "b"', 'nulltrue', 'nullnull', 'null&&null',
  '"x"true', 'false1', 'TRUE', 'True', 'NULL', 'trueé', '$A==true', 'true==true', '$A = "a"', '$A === "a"', '$A & $B', '$A | $B',
  '$A and $B', '$A <= "b"', '$A == b', '%A%', '$é', '$Aé', "$A\u00a0== \"a\"", '$$A', '$ A', '$(A)', '$A # comment', '$A, $B',
  '$[[ inputs.foo | x ]]', "$[[\ninputs.foo\n]]", '$[[ inputs.fóo ]]', '$[[ inputs.foo ]] =~ /x/', '$[[ matrix.foo ]]',
  # parentheses
  '($A == "a"', '$A == "a")', '(($A)', '()$A', '$A()', '($A)($B)', '$A && ()', '$A && (!)', '($A ==) "a"', '$A == !$NOPE',
  '$A == (!$NOPE)', '! $A', '!()', '&&', '==', '$A == == "a"', '$A !!', '$A ! $B', '$A || || $B', '$A && $B ||',
  # not evaluated: && and || stop before Ruby would raise
  '$NOPE && /a/ == "a"', '$A || $A =~ true', '$A && /a/ == "a"', '$NOPE || $A =~ true'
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

def answer(stmt, env)
  {
    'stmt' => stmt,
    'tool' => TOOL.include?(stmt),
    'parse' => run { S.new(stmt).parse_tree && { 'ok' => true } },
    'valid' => run { { 'v' => S.new(stmt).valid? } },
    'value' => run { { 'v' => enc(S.new(stmt, env).evaluate) } },
    'truthful' => run { { 'v' => S.new(stmt, env).truthful? } }
  }
end

# Input reads variables[:inputs]. A CI/CD rule has none, and there a variable
# named `inputs` is found instead.
NO_INPUTS = ['$[[ inputs.foo ]]', '$[[ inputs.foo ]] == null', '$[[ inputs.foo ]] || $A', '$inputs'].freeze
INPUTS_VARIABLE = (NO_INPUTS + ['$inputs == "x"', '$NOPE && $[[ inputs.foo ]]', '$A || $[[ inputs.foo ]]']).freeze

puts JSON.pretty_generate(
  'ruby' => RUBY_VERSION, 'variables' => VARS, 'inputs' => INPUTS,
  'cases' => (STATEMENTS + TOOL + CRASH).map { |s| answer(s, VARS.merge(inputs: INPUTS)) },
  'no_inputs' => NO_INPUTS.map { |s| answer(s, VARS.with_indifferent_access) },
  'inputs_variable' => INPUTS_VARIABLE.map { |s| answer(s, VARS.merge('inputs' => 'x').with_indifferent_access) }
)
