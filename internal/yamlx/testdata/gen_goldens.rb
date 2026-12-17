# Regenerates split_golden.json and psych_errors_golden.json from GitLab's real
# loader (Ruby 3.4.13, Psych 5.2.2, libyaml 0.2.5, GitLab at the pin). The Go
# tests read the JSON only; they never run Ruby.
#
#   GITLAB_SRC=/root/oracle/gitlab GEM_PATH=<oracle bundle>/ruby/3.4.0 \
#     ruby internal/yamlx/testdata/gen_goldens.rb
#
# Inputs: the hand-written cases below, plus the tools/yaml-divergence corpus
# (gen_corpus.rb output and corpus-pos/), minus files over 16 KiB.
require 'tmpdir'
require 'base64'
require_relative 'gitlab_loader'

HERE = __dir__
ROOT = File.expand_path('../../..', HERE)
DIVIDER = Gitlab::Config::Loader::MultiDocYaml::MULTI_DOC_DIVIDER
REF = Gitlab::Ci::Config::Yaml::Tags::Reference
Psych.add_tag(REF.tag, REF) # Ci::Config::Yaml::Loader#ensure_custom_tags

abort "need Ruby 3.4.13, have #{RUBY_VERSION}" unless RUBY_VERSION == '3.4.13'
abort "need Psych 5.2.2, have #{Psych::VERSION}" unless Psych::VERSION == '5.2.2'

def utf8(s) = s.dup.force_encoding(Encoding::UTF_8)

# Hand-written split cases: [name, text, max_yaml_size_bytes or nil].
SPLIT = [
  ['empty', ''],
  ['only-divider-eof', '---'],
  ['only-divider-space', '--- '],
  ['only-divider-newline', "---\n"],
  ['single-doc', "a: 1\n"],
  ['leading-divider', "---\na: 1\n"],
  ['two-docs', "a: 1\n---\nb: 2\n"],
  ['three-docs', "a: 1\n---\nb: 2\n---\nc: 3\n"],
  ['four-docs', "a: 1\n---\nb: 2\n---\nc: 3\n---\nd: 4\n"],
  ['four-docs-error-in-fourth', "a: 1\n---\nb: 2\n---\nc: 3\n---\nd: [x\n"],
  ['leading-divider-three-docs', "---\na: 1\n---\nb: 2\n---\nc: 3\n"],
  ['divider-eof-no-newline', "a: 1\n---"],
  ['divider-dashes-no-space', "a: 1\n---b: 2\n"],
  ['divider-four-dashes', "a: 1\n----\nb: 2\n"],
  ['divider-indented', "a: 1\n ---\nb: 2\n"],
  ['divider-inline-docs', "--- a: 1\n--- b: 2\n"],
  ['divider-eats-indentation', "---\n  a: 1\n  b: 2\n"],
  ['divider-eats-blank-lines', "a: 1\n---  \n\n\n   b: 2\n"],
  ['divider-tab', "a: 1\n---\tb: 2\n"],
  ['divider-vt', "a: 1\n---\vb: 2\n"],
  ['divider-ff', "a: 1\n---\fb: 2\n"],
  ['divider-cr', "a: 1\n---\rb: 2\n"],
  ['divider-nbsp-not-space', "a: 1\n---\u00a0b: 2\n"],
  ['divider-after-cr-not-line-start', "a: 1\r---\nb: 2\n"],
  ['crlf', "a: 1\r\n---\r\nb: 2\r\n"],
  ['crlf-leading', "---\r\na: 1\r\n"],
  ['consecutive-dividers', "---\n---\n"],
  ['many-dividers', "---\n---\n---\n---\n"],
  ['divider-then-indented-divider', "---\n  ---\na: 1\n"],
  ['doc-end-marker', "a: 1\n...\nb: 2\n"],
  ['doc-start-end', "--- \na: 1\n...\n"],
  ['empty-second-doc', "a: 1\n---\n"],
  ['header-and-content', "spec:\n  inputs:\n    x:\n---\njob:\n  script: echo\n"],
  ['header-empty-content', "spec:\n  inputs:\n---\n"],
  ['header-two-content-docs', "spec:\n  inputs:\n    x:\n---\nb: 2\n---\nc: 3\n"],
  ['header-string-key', "\"spec\": {}\n---\nb: 2\n"],
  ['header-symbol-key', ":spec: {}\n---\nb: 2\n"],
  ['header-not-first', "a: 1\n---\nspec: {}\n"],
  ['header-only', "spec: {}\n"],
  ['header-blank-first', "---\nspec: {}\n---\nb: 2\n"],
  ['header-marker-tag', "spec: {}\n--- !test/content\njob: {script: x}\n"],
  ['header-content-is-sequence', "spec: {}\n---\n- a\n"],
  ['blank-first-doc-comment', "# c\n---\na: 1\n"],
  ['blank-false-first', "false\n---\nb: 1\n"],
  ['blank-empty-string-first', "\"\"\n---\nb: 1\n"],
  ['blank-whitespace-string', "\"  \"\n"],
  ['blank-empty-map-first', "{}\n---\nb: 1\n"],
  ['blank-empty-seq-first', "[]\n---\nb: 1\n"],
  ['blank-tilde', "~\n"],
  ['only-comment', "# nothing\n"],
  ['only-whitespace', "  \n\n"],
  ['top-level-false', "false\n"],
  ['top-level-true', "true\n"],
  ['top-level-sequence', "- a\n- b\n"],
  ['top-level-scalar', "hello\n"],
  ['top-level-reference', "--- !reference [a]\n"],
  ['second-doc-sequence', "a: 1\n---\n- x\n"],
  ['third-doc-sequence', "a: 1\n---\nb: 2\n---\n- x\n"],
  ['first-doc-sequence', "- x\n---\na: 1\n"],
  ['yaml11-directive', "%YAML 1.1\n---\na: 1\n"],
  ['yaml11-directive-comments', "# top\n\n%YAML 1.1\n  # more\n---\na: 1\n"],
  ['yaml11-directive-padded', "  %YAML 1.1  \n---\na: 1\n"],
  ['yaml11-directive-bom', "\uFEFF%YAML 1.1\n---\na: 1\n"],
  ['yaml11-directive-crlf', "%YAML 1.1\r\n---\r\na: 1\r\n"],
  ['yaml11-directive-three', "%YAML 1.1\n---\na: 1\n---\nb: 2\n---\nc: 3\n"],
  ['yaml11-directive-header', "%YAML 1.1\n---\nspec: {}\n---\nj: 1\n"],
  ['yaml11-directive-long-divider', "%YAML 1.1\n---   \n\n  a: 1\n"],
  ['yaml11-directive-twice', "%YAML 1.1\n%YAML 1.1\n---\na: 1\n"],
  ['yaml11-directive-alone', "%YAML 1.1\n"],
  ['yaml11-directive-second-piece', "a: 1\n---\n%YAML 1.1\n---\nb: 2\n"],
  ['yaml12-directive', "%YAML 1.2\n---\na: 1\n"],
  ['tag-directive', "%TAG ! tag:x,2000:\n---\na: 1\n"],
  ['comment-only-first-piece', "# only\n---\na: 1\n"],
  ['directive-and-text', "%YAML 1.1\nx\n---\na: 1\n"],
  ['directive-double-space', "%YAML  1.1\n---\na: 1\n"],
  ['block-scalar-indented-dashes', "a: |\n  x\n  --- y\nb: 2\n"],
  ['block-scalar-col0-dashes', "a: |\n  x\n--- y\nb: 2\n"],
  ['quoted-scalar-col0-dashes', "a: \"x\n--- y\"\n"],
  ['bom', "\uFEFFa: 1\n"],
  ['bom-second-piece', "a: 1\n---\n\uFEFFb: 2\n"],
  ['bom-second-piece-error', "a: 1\n---\n\uFEFF  b: [\n"],
  ['bom-only', "\uFEFF"],
  ['multibyte', "é: ü\n---\nb: ✓\n"],
  ['invalid-utf8', "a: caf\xE9\n"],
  ['invalid-utf8-second-piece', "a: 1\n---\nb: caf\xE9\n"],
  ['html', "<!DOCTYPE html>\n<html>: :\n"],
  ['error-second-doc', "spec: {}\n---\njob:\n  script: [a\n"],
  ['error-first-doc-of-three', "a: [\n---\nb: 2\n---\nc: 3\n"],
  ['error-third-doc', "a: 1\n---\nb: 2\n---\nc: [\n"],
  ['size-first-piece', "a: 1234567890\n---\nb: 2\n", 12],
  ['size-second-piece', "a: 1\n---\nb: 1234567890\n", 12],
  ['size-exact', "a: 1234567\n", 11],
  ['size-directive-too-big', "%YAML 1.1\n---\na: 1\n", 9],
  ['size-directive-fits', "%YAML 1.1\n---\na: 1\n", 10],
  ['size-glued-piece', "%YAML 1.1\n---\na: 1\n", 18]
].freeze

def corpus_cases
  out = []
  Dir.mktmpdir do |dir|
    system(RbConfig.ruby, File.join(ROOT, 'tools/yaml-divergence/gen/gen_corpus.rb'), dir, out: File::NULL, exception: true)
    files = Dir.glob(File.join(dir, '*.yml')) + Dir.glob(File.join(ROOT, 'tools/yaml-divergence/corpus-pos/*.yml'))
    files.sort_by { |f| File.basename(f) }.each do |f|
      next if File.size(f) > 16 * 1024

      prefix = f.include?('corpus-pos') ? 'corpus-pos/' : 'corpus/'
      out << [prefix + File.basename(f, '.yml'), File.binread(f)]
    end
  end
  out
end

def with_size(max)
  old = ENV['MAX_YAML_SIZE_BYTES']
  ENV['MAX_YAML_SIZE_BYTES'] = max&.to_s
  yield
ensure
  ENV['MAX_YAML_SIZE_BYTES'] = old
end

def text_field(s)
  s.valid_encoding? ? { 'input' => s } : { 'input_b64' => Base64.strict_encode64(s) }
end

def str_list(list) = list.map { |s| s.valid_encoding? ? s : Base64.strict_encode64(s) }

# The facts the constructor will report for one piece, from Loader::Yaml itself.
def piece_facts(piece)
  y = Gitlab::Config::Loader::Yaml.new(piece, additional_permitted_classes: [REF])
  facts = { 'error' => nil, 'blank' => y.blank?, 'hash' => y.send(:hash?), 'too_big' => y.send(:too_big?) }
  begin
    v = y.load!
    facts['spec'] = v.key?(:spec)
    facts['load_error'] = nil
  rescue Gitlab::Config::Loader::FormatError => e
    facts['spec'] = false
    facts['load_error'] = e.message
  end
  facts
rescue Gitlab::Config::Loader::FormatError => e
  { 'error' => e.message, 'error_cause' => e.cause&.class&.name }
rescue StandardError => e
  { 'error' => nil, 'uncaught' => "#{e.class}: #{e.message}" }
end

def split_case(name, text, max)
  s = utf8(text)
  row = { 'name' => name }.merge(text_field(s))
  row['max_yaml_size_bytes'] = max if max
  with_size(max) do
    begin
      raw = s.split(DIVIDER, 3)
      row['raw'] = str_list(raw)
      md = Gitlab::Config::Loader::MultiDocYaml.new(s, max_documents: 2, allowed_leading_directives: ['%YAML 1.1'])
      pieces = md.send(:join_leading_directives, raw)
      row['pieces'] = str_list(pieces)
      row['facts'] = pieces.map { |p| piece_facts(p) }
    rescue ArgumentError => e
      row['split_error'] = "#{e.class}: #{e.message}"
    end
    begin
      r = Gitlab::Ci::Config::Yaml::Loader.new(s).load_uninterpolated_yaml
      row['result'] = if r.valid?
                        { 'error' => nil, 'has_header' => r.has_header?, 'docs' => r.instance_variable_get(:@config).size,
                          'content' => r.content.inspect }
                      else
                        { 'error' => r.error }
                      end
    rescue StandardError => e
      row['result'] = { 'uncaught' => "#{e.class}: #{e.message}" }
    end
  end
  row
end

# Syntax-error inputs, each parsed as one piece (the BOM-stripped text GitLab
# hands to safe_load).
ERRORS = [
  "a: [\n",
  "job:\n  script: [echo, \"x\"\n  stage: test\n",
  "a:\n\tb: 1\n",
  "-\tb\n",
  "a: b: c\n",
  "ééé = abc: x: y\n",
  "a: 'x\n",
  "a: \"x\n",
  "a: {b: 1\n",
  "a: !<x\n",
  "a: &\n",
  "a: *\n",
  "%YAML 1.2\n",
  "%TAG ! tag:x,2000:\n",
  "%FOO\n---\na: 1\n",
  "a: 1\n b: 2\n",
  "- a\nb: 1\n",
  "a: |\n x\n  y\n z: 1\n",
  "? a\n? b\n: c\n:\n",
  "a: 1\n...\n...\nb\n",
  "[a, b]]\n",
  "{a: 1}}\n",
  "a: @x\n",
  "a: `x\n",
  "a: \"\\q\"\n",
  "a: 'x' y\n",
  "key: \"line\n  \t\"\n",
  "<!DOCTYPE html>\n<html>: :\n",
  "<HTML>\n<body>: :\n",
  "x: y\n<html>: :\n",
  "#{'x' * 600}\n<html>: :\n",
  "a: \u00e9\u00e9\n  b: [\n",
  "a: \"\x01\"\n",
  "\x00\n",
  "a: 1\n%YAML 1.1\n",
  "--- a\n--- b: c\n"
].freeze

def error_row(text, filename: nil)
  s = utf8(text)
  row = text_field(s)
  row['file'] = filename
  begin
    YAML.safe_load(Gitlab::EncodingHelper.strip_bom(s), permitted_classes: [Symbol, REF], permitted_symbols: [],
      aliases: true, filename: filename)
    row['syntax_error'] = nil
  rescue Psych::SyntaxError => e
    row['line'] = e.line
    row['column'] = e.column
    row['offset'] = e.offset
    row['problem'] = e.problem
    row['context'] = e.context
    row['message'] = e.message
  end
  begin
    Gitlab::Config::Loader::Yaml.new(s, additional_permitted_classes: [REF], filename: filename)
    row['gitlab'] = nil
  rescue Gitlab::Config::Loader::FormatError => e
    row['gitlab'] = e.message
  end
  row
end

# Messages for problem/context combinations libyaml never produces, straight
# from Psych::SyntaxError.
def synthetic_rows
  [[nil, 'p', 'c'], [nil, 'p', nil], [nil, nil, 'c'], [nil, nil, nil], ['f.yml', nil, nil]].map do |file, problem, context|
    e = Psych::SyntaxError.new(file, 3, 9, 17, problem, context)
    { 'synthetic' => true, 'file' => file, 'line' => 3, 'column' => 9, 'offset' => 17, 'problem' => problem,
      'context' => context, 'message' => e.message }
  end
end

split_rows = (SPLIT + corpus_cases).map { |name, text, max| split_case(name, text, max) }
error_rows = ERRORS.map { |t| error_row(t) } +
  ERRORS.first(4).map { |t| error_row(t, filename: 'templates/bad.yml') } +
  [error_row("<html>\n<b>: :\n", filename: 'templates/page.yml')] +
  synthetic_rows

stamp = { 'ruby' => RUBY_VERSION, 'psych' => Psych::VERSION, 'libyaml' => Psych::LIBYAML_VERSION,
          'gitlab_commit' => `git -C #{GITLAB_SRC} rev-parse HEAD`.strip }
File.write(File.join(HERE, 'split_golden.json'), JSON.pretty_generate({ 'stamp' => stamp, 'cases' => split_rows }) + "\n")
File.write(File.join(HERE, 'psych_errors_golden.json'), JSON.pretty_generate({ 'stamp' => stamp, 'cases' => error_rows }) + "\n")
warn "wrote #{split_rows.size} split cases, #{error_rows.size} error cases"
