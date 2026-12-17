# Records what Psych (libyaml 0.2.5) reports for every input in this
# directory, as the expected values of TestPsychEvents.
#
# Usage (from the repository root):
#   ruby internal/yamlx/libyaml/testdata/psych/record.rb [DIR]
#
# DIR defaults to this directory. Another directory is how a differential
# run records a generated corpus (see TestPsychDifferential).
#
# For each <name>.yml it writes <name>.json: the events Psych::Parser emits
# (with the 0-based marks libyaml passes to Handler#event_location), then, if
# the parse fails, the Psych::SyntaxError fields. The input is read as bytes
# and tagged UTF-8, so Psych configures libyaml with an explicit UTF-8
# encoding, as it does for GitLab's content.
require 'yaml'
require 'json'

class Recorder < Psych::Handler
  attr_reader :out

  def initialize
    @out = []
  end

  def event_location(start_line, start_column, end_line, end_column)
    @loc = [start_line, start_column, end_line, end_column]
  end

  def ev(type, fields = {})
    @out << { 'type' => type, 'loc' => @loc }.merge(fields)
  end

  def start_stream(encoding) = ev('+STR', 'encoding' => encoding)
  def end_stream = ev('-STR')

  def start_document(version, tag_directives, implicit)
    ev('+DOC', 'version' => version, 'tags' => tag_directives, 'implicit' => implicit)
  end

  def end_document(implicit) = ev('-DOC', 'implicit' => implicit)
  def alias(anchor) = ev('=ALI', 'anchor' => anchor)

  def scalar(value, anchor, tag, plain, quoted, style)
    ev('=VAL', 'value' => value, 'anchor' => anchor, 'tag' => tag,
               'plain' => plain, 'quoted' => quoted, 'style' => style)
  end

  def start_sequence(anchor, tag, implicit, style)
    ev('+SEQ', 'anchor' => anchor, 'tag' => tag, 'implicit' => implicit, 'style' => style)
  end

  def end_sequence = ev('-SEQ')

  def start_mapping(anchor, tag, implicit, style)
    ev('+MAP', 'anchor' => anchor, 'tag' => tag, 'implicit' => implicit, 'style' => style)
  end

  def end_mapping = ev('-MAP')
end

dir = ARGV.fetch(0, __dir__)
Dir.glob(File.join(dir, '*.yml')).sort.each do |path|
  data = File.binread(path).force_encoding('UTF-8')
  rec = Recorder.new
  result = { 'psych' => Psych::VERSION, 'libyaml' => Psych::LIBYAML_VERSION }
  begin
    Psych::Parser.new(rec).parse(data)
  rescue Psych::SyntaxError => e
    result['error'] = {
      'line' => e.line, 'column' => e.column, 'offset' => e.offset,
      'problem' => e.problem, 'context' => e.context, 'message' => e.message
    }
  end
  result['events'] = rec.out
  # One event per line, so that a diff of a re-recording is readable.
  lines = result.except('events').map { |k, v| "  #{JSON.generate(k)}: #{JSON.generate(v)}" }
  events = rec.out.map { |e| "    #{JSON.generate(e)}" }.join(",\n")
  lines << "  \"events\": [\n#{events}\n  ]"
  File.write(path.sub(/\.yml\z/, '.json'), "{\n#{lines.join(",\n")}\n}\n")
end
