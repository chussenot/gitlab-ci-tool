# frozen_string_literal: true

# Regenerates cases.json: what GitLab's ChronicDuration (gitlab_chronic_duration 0.13.0
# with numerizer 0.2.0, raise_exceptions = true as config/initializers/chronic_duration.rb
# sets it) answers for each input, error class and message included.
#
#   ORACLE_BUNDLE_PATH=... ruby internal/rubycompat/duration/testdata/regen.rb
#
# Ruby 3.4.13 and the oracle bundle (tools/oracle/setup) are required.

require 'json'
ENV['BUNDLE_GEMFILE'] ||= File.expand_path('../../../../tools/oracle/Gemfile', __dir__)
ENV['BUNDLE_PATH'] ||= ENV.fetch('ORACLE_BUNDLE_PATH') { File.join(Dir.home, '.cache', 'gitlab-ci-tool', 'oracle', 'bundle') }
ENV['BUNDLE_FROZEN'] = 'true'
require 'bundler/setup'
Encoding.default_external = 'UTF-8'
require 'gitlab_chronic_duration'
ChronicDuration.raise_exceptions = true

INPUTS = [
  # plain and unit forms
  '30', '30s', '30 s', '30 sec', '30 secs', '30 second', '30 seconds', '1m', '5 min', '5 mins', '5 minutes',
  '1h', '2 hrs', '2 hr', '3 hours', '1 hour', '1d', '2 days', '1 dy', '1w', '2 wks', '1 week', '1 wk',
  '1mo', '1 month', '2 mos', '3 months', '1y', '1 yr', '2 yrs', '1 year', '10 years',
  # combinations
  '1h30m', '1h 30m', '1 hour 30 minutes', '1 hour and 30 minutes', '1 hour, 30 minutes', '1 hour with 30 minutes',
  '1 day plus 2 hours', '1d 2h 3m 4s', '2 weeks 3 days', '1 year 2 months 3 weeks 4 days',
  '1 mo 10 hrs 29 mins 6 secs', '1 month and 2 days', '3 hours, 5 minutes and 7 seconds',
  # case and spacing
  '1 HOUR', '  1 hour  ', "1\thour", "1\nhour", "1 hour\n30 minutes", '1     hour', '1h  30m', '1H30M',
  # fractions and decimals
  '1.5 hours', '.5 hours', '0.5h', '1.5', '1.0 minute', '2.25 days', '1.5.5 hours', '1..5 hours', '1. 5 hours',
  '100.0', '1,5 hours', '1.5h 30s', '0.1 s', '3.3333 seconds',
  # defaults and zero
  '0', '0s', '0 hours', '0.0', '00', '0 seconds 0 minutes', '1', '60', '3600', '86400', '999999999',
  '99999999999999999999 seconds', '99999999999999999999 days', '1.5 99999999999999999999 days',
  # unit-first and bare units
  'day', 'hour', 'minute 30sec', 'second', 'week', 'month', 'year', 'h', 's', 'mo', 'd 2h',
  # chrono notation
  '1:30', '0:30', '1:30:00', '3:41:59', '1:00:00:00', '1:2:3:4:5', '1:2:3:4:5:6', '1:30.5', '1:30:15.25',
  '01:30', '1:5', ' 1:30 ', '1 : 30', '1:2:3:4:5:6:7', '1:2:3:4:5:6:7\n1:2', "1:2:3:4:5:6:7\n1:2",
  # words as numbers
  'one hour', 'two days', 'three weeks', 'ten minutes', 'eleven seconds', 'twenty seconds', 'twenty one hours',
  'twenty-one hours', 'thirty five minutes', 'ninety nine days', 'one hundred seconds', 'two hundred minutes',
  'one thousand seconds', 'a day', 'a hour', 'half an hour', 'one and a half hours', '1 and a half hours',
  'a quarter hour', 'two thirds hours', 'one half day', 'a third day', 'fifth', 'first hour', 'twentieth day',
  'twenty first day', 'zero seconds', 'ninteen days', 'fourty days', 'one million seconds', 'five billion seconds',
  'twelve hundred seconds', 'one hundred and five seconds', 'two thousand and one seconds', 'ONE HOUR', 'One Hour',
  # invalid words
  'abc', 'forever', 'never', 'hour abc', '1 hour abc', '1 foo', '1 hours foo', 'ten foos', '1 hour, foo', '1,000 seconds',
  '1 hour 30 minutes!', "1 h\u00e9", "caf\u00e9", "\u65e5\u672c", "1 \u03a3", "1 \u0130", 'unknown', "1 hour\u00a030 minutes",
  '1_000', '1e3', '1e-3 hours', '-1 hour', '+1 hour', '1 hour -30 minutes', '1/2 hour', '1 1/2 hours', '3/4 day',
  '10%', '$5', '#1', '1;2', '1:', ':30', ':', '::', '1::2', 'a:b', "\"1 hour\"", "'1 hour'", '[1 hour]', '(1 hour)',
  # more number-word and fraction oddities
  '1 and 1/2 hours', '1 1/0 hours', '0 0/0 hours', '2 3/4 days', 'hundred seconds', 'two hundred', 'twenty', 'twenty twenty',
  'one one', 'one two', 'three quarters', 'one fourth', 'twenty-first', 'thirty second', "one\nhour", 'a^', "a\bhour",
  'one-hour', 'five-minutes', '1--2', '1 - 2', 'nineteen', 'seventeen hours', 'forty-five', 'sixty minutes', 'ten-hundred',
  '1 hundred', '3 thousand seconds', '1 million', '123456789012345678901234567890 hours', '1.5 .5', '0.0000001 s',
  '1e20 s', '123456789.123456789 s', "1 h\n", "\t1 h", "1:30\n2:30", "1\n:30", 'x1h',
  # Float#to_s from 1e15 to 1e16: fixed only with a fraction
  '999999999999999.0 s', '1000000000000000.0 s', '1234567890123456.8 s', '1234567890123456.0 s', '10000000000000000.0 s',
  '999999999999999 and 1/1 seconds', '1234567890123456 and 3/4 seconds',
  # empty
  '', ' ', "\n", '   ', ',', 'and', 'and 1 hour', '1 hour and', 'with', 'plus 1', ', 1 hour', '1 hour ,',
  # month/year specifics
  '1 month 1 day', '12 months', '365 days', '52 weeks', '1 year 1 day', '31557600 seconds', '2629746', '2592000',
  '1 yr 1 mo 1 wk 1 dy 1 hr 1 min 1 sec'
].freeze

def encode(value)
  case value
  when nil then { 'nil' => true }
  when Integer then { 'int' => value.to_s }
  when Float then { 'float' => value.to_s }
  else raise "unexpected #{value.class}"
  end
end

parse = INPUTS.uniq.map do |input|
  begin
    { 'input' => input, 'result' => encode(ChronicDuration.parse(input)) }
  rescue StandardError => e
    { 'input' => input, 'error' => { 'class' => e.class.name, 'message' => e.message } }
  end
end

OUTPUTS = [0, 1, 59, 60, 61, 3599, 3600, 3661, 86_399, 86_400, 90_061, 604_800, 2_592_000, 2_629_746,
           2_678_400, 31_556_925, 31_557_600, 31_557_601, 63_115_200, 100_000_000].freeze
output = OUTPUTS.map { |s| { 'seconds' => s, 'text' => ChronicDuration.output(s) } }

File.write(File.join(__dir__, 'cases.json'), JSON.pretty_generate('parse' => parse, 'output' => output) + "\n")
puts "#{parse.size} parse cases, #{output.size} output cases"
