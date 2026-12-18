# The RE2 side of TestRE2Differential: reads a JSON array of patterns on
# stdin and prints, for each, whether the re2 gem compiles it, as GitLab's
# UntrustedRegexp does (RE2::Regexp.new(pattern, log_errors: false).ok?).
#
#   GCT_RE2_PROBE="env PATH=<ruby 3.4 bin>:$PATH GEM_PATH=/root/oracle/gems/bundle/ruby/3.4.0 \
#     ruby internal/rubycompat/untrusted/testdata/re2_probe.rb" go test ./internal/rubycompat/untrusted -run TestRE2Differential
require 'json'
require 're2'

patterns = JSON.parse($stdin.read.force_encoding('UTF-8'))
puts JSON.generate(patterns.map { |p| RE2::Regexp.new(p, log_errors: false).ok? })
