require_relative 'gitlab_shim'
def show(label, content, **kw) = puts("#{label}: #{(r = gitlab_load_content(content, **kw))[:ok] ? "docs=#{r[:docs]} header=#{r[:header]} content=#{canon_top(r[:content])[0,150]}" : "ERR #{r[:error_class]}: #{r[:error]}"}")
# 1) per-chunk size limit (limit lowered via env MAX_YAML_SIZE_BYTES=1000 in caller)
big = 'x' * 700
show 'one doc 1400B', "a: #{big}\nb: #{big}\n"
show 'header(700B)+content(700B)', "spec:\n  description: #{big}\n---\nb: #{big}\n"
show 'exactly limit', "a: " + 'x' * (Gitlab::CurrentSettings.max_yaml_size_bytes - 4) + "\n"
show 'limit+1', "a: " + 'x' * (Gitlab::CurrentSettings.max_yaml_size_bytes - 3) + "\n"
# 2) filename in error
show 'filename', "a: b: c\n", filename: 'templates/bad.yml'
show 'html+filename', "<html>\n<body>: x\n", filename: 'x.yml'
# 3) invalid UTF-8
begin; show 'invalid utf8', "a: caf\xE9\n".dup.force_encoding('UTF-8'); rescue => e; puts "invalid utf8: UNCAUGHT #{e.class}: #{e.message}"; end
show 'binary encoding', "a: caf\xE9\n".dup.force_encoding('ASCII-8BIT')
# 4) %YAML 1.1 + header + content
show 'directive+header', "%YAML 1.1\n---\nspec:\n  inputs:\n    a:\n---\nj: 1\n"
show '%TAG directive', "%TAG ! tag:example.com,2000:\n---\na: 1\n"
# 5) string key '<<' via !!str vs plain in flow
show 'flow merge', "x: &x {a: 1}\ny: {<<: *x, a: 2}\n"
# 6) duplicate anchor + merge order with override after
show 'merge override after', ".b: &b {a: 1}\nj: {<<: *b, a: 2}\n"
# 7) !omap with ActiveSupport::OrderedHash loaded (production behaviour per yaml_spec.rb:84-111)
require 'active_support/ordered_hash'
show 'omap (ordered_hash loaded)', "a: !!omap\n  - x: 1\n"
