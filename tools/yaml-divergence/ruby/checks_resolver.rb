require_relative 'gitlab_shim'
R = Gitlab::Ci::Config::Yaml::Tags::Resolver
def t(label, y)
  c = gitlab_load_content(y)
  return puts("#{label.ljust(32)} LOAD ERR #{c[:error]}") unless c[:ok]
  puts "#{label.ljust(32)} #{canon_top(R.new(c[:content]).to_hash)}"
rescue Gitlab::Ci::Config::Yaml::Tags::TagError => e
  puts "#{label.ljust(32)} TagError(#{e.class.name.split('::').last}): #{e.message}"
end
t 'nested arrays not flattened', ".a: {s: [x, y]}\nj: {script: [!reference [.a, s], z]}\n"
t 'deep nesting refs', ".a: [x]\n.b: [!reference [.a], y]\n.c: [!reference [.b], z]\nj: {script: [!reference [.c]]}\n"
t 'ref into array index', ".a: {s: [x, y]}\nj: !reference [.a, s, '0']\n"
t 'ref into array int', ".a: {s: [x, y]}\nj: !reference [.a, s, 0]\n"
t 'ref through scalar', ".a: {s: str}\nj: !reference [.a, s, x]\n"
t 'ref through reference', ".a: !reference [.b]\n.b: {k: v}\nj: !reference [.a, k]\n"
t 'ref to reference', ".a: !reference [.b]\n.b: {k: v}\nj: !reference [.a]\n"
t 'ref to null', ".a: {k: null}\nj: !reference [.a, k]\n"
t 'ref to false', ".a: {k: false}\nj: !reference [.a, k]\n"
t 'ref missing', "j: !reference [.nope, k]\n"
t 'self ref', "j: !reference [j]\n"
t 'circular', "a: !reference [b]\nb: !reference [a]\n"
t 'invalid map', "a: !reference {b: c}\n"
t 'invalid scalar', "a: !reference str\n"
t 'invalid empty', "a: !reference\n"
t 'invalid int elem', "a: !reference [1]\n"
t 'invalid nested seq', "a: !reference [[x]]\n"
t 'ref to integer key', "1: {k: v}\nj: !reference ['1', k]\n"
t 'ref to true key (on:)', "on: {k: v}\nj: !reference ['on', k]\n"
t 'ref key as hash key', "? !reference [a]\n: v\na: x\n"
t 'ref in included-like dup', "a: &x !reference [c]\nc: 1\n"
