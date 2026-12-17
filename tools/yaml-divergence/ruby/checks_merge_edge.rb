require_relative 'gitlab_shim'
def t(label, y)
  r = gitlab_load_content(y)
  puts "#{label.ljust(30)} #{r[:ok] ? canon_top(r[:content]) : "ERR #{r[:error_class]}: #{r[:error]}"}"
rescue Exception => e
  puts "#{label.ljust(30)} UNCAUGHT #{e.class}: #{e.message[0, 120]}"
end
t 'merge of !reference seq', "job:\n  <<: !reference [x]\n"
t 'merge of !reference map', "job:\n  <<: !reference {a: 1}\n"
t 'merge !foo-tagged << key', ".a: &a {x: 1}\njob:\n  !foo <<: *a\n"
t 'merge with null', "job:\n  <<: ~\n  a: 1\n"
t 'merge seq of seq', ".a: &a [1]\njob:\n  <<: [*a]\n"
t 'single-quoted <<', ".a: &a {x: 1}\njob:\n  '<<': *a\n"
t 'merge into top-level', ".a: &a {x: {script: s}}\n<<: *a\n"
t 'non-specific tag !', "a: ! 123\nb: ! yes\n"
t 'tagged quoted', "a: !foo \"yes\"\nb: !!str \"yes\"\nc: !!int \"010\"\n"
t 'block scalars typed?', "a: |-\n  123\nb: >-\n  yes\n"
t 'ref in flow key', "{? !reference [a] : 1}\n"
t 'anchor on merge target reused', ".a: &a {x: 1}\nj1: {<<: *a}\nj2: {<<: *a, x: 2}\n"
