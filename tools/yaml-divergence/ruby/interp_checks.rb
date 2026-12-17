# Runs GitLab's REAL Interpolation::Template / Access / Block / functions against edge cases.
require_relative 'gitlab_shim'
T = Gitlab::Ci::Config::Interpolation::Template
Ctx = Gitlab::Ci::Config::Interpolation::Context
def run(label, config, inputs, variables: [], component: nil)
  data = { inputs: inputs }
  data[:component] = component if component
  ctx = Ctx.new(data, variables: variables)
  t = T.new(config, ctx)
  out = t.valid? ? canon(t.interpolated) : "ERRORS #{t.errors.inspect}"
  puts "#{label.ljust(34)} #{out}"
rescue => e
  puts "#{label.ljust(34)} RAISED #{e.class}: #{e.message}"
end
inp = { s: 'dev', n: 6, f: 1.5, b: true, nl: nil, arr: %w[x y], harr: [{ 'k' => 1 }], e: '', key: 'jobname',
        sp: "it's a $HOME; rm -rf /", u: 'Ünïcödé Straße', long: 'abcdefghij', csv: ' a, b ,,c ' }
run 'whole-node int', { 'p' => '$[[ inputs.n ]]' }, inp
run 'whole-node bool', { 'p' => '$[[ inputs.b ]]' }, inp
run 'whole-node float', { 'p' => '$[[ inputs.f ]]' }, inp
run 'whole-node nil', { 'p' => '$[[ inputs.nl ]]' }, inp
run 'whole-node array', { 'p' => '$[[ inputs.arr ]]' }, inp
run 'array splice into seq', { 'p' => ['a', '$[[ inputs.arr ]]', 'b'] }, inp
run 'array in string', { 'p' => 'v=$[[ inputs.arr ]]' }, inp
run 'hash-array in string', { 'p' => 'v=$[[ inputs.harr ]]' }, inp
run 'int/bool/nil in string', { 'p' => '$[[ inputs.n ]]/$[[ inputs.b ]]/[$[[ inputs.nl ]]]/$[[ inputs.f ]]' }, inp
run 'key interpolation', { '$[[ inputs.key ]]' => { 'x' => 1 } }, inp
run 'key whole-node int', { '$[[ inputs.n ]]' => 1 }, inp
run 'symbol value/key', { sym_key: :sym_val, 'k' => 1 }, inp
run 'no spaces', { 'p' => '$[[inputs.s]]' }, inp
run 'newline inside block', { 'p' => "$[[\ninputs.s\n]]" }, inp
run 'single-char data', { 'p' => '$[[ a ]]' }, inp
run 'leading space => string', { 'p' => ' $[[ inputs.n ]]' }, inp
run 'two blocks', { 'p' => '$[[ inputs.s ]]$[[ inputs.s ]]' }, inp
run 'unknown input', { 'p' => '$[[ inputs.zzz ]]' }, inp
run 'unknown context', { 'p' => '$[[ foo.bar ]]' }, inp
run 'no dot', { 'p' => '$[[ inputs ]]' }, inp
run 'deep access on string', { 'p' => '$[[ inputs.s.x ]]' }, inp
run 'access >5 parts', { 'p' => '$[[ inputs.a.b.c.d.e.f ]]' }, inp
run 'index ok', { 'p' => '$[[ inputs.arr[1] ]]' }, inp
run 'index oob', { 'p' => '$[[ inputs.arr[5] ]]' }, inp
run 'index non-array', { 'p' => '$[[ inputs.s[0] ]]' }, inp
run 'index bad', { 'p' => '$[[ inputs.arr[x] ]]' }, inp
run 'index unclosed', { 'p' => '$[[ inputs.arr[1 ]]' }, inp
run 'index then key', { 'p' => '$[[ inputs.harr[0].k ]]' }, inp
run 'matrix skipped', { 'p' => 'n-$[[ matrix.OS ]]-$[[ inputs.s ]]' }, inp
run 'truncate', { 'p' => '$[[ inputs.long | truncate(2,3) ]]' }, inp
run 'truncate no close paren', { 'p' => '$[[ inputs.long | truncate(2,3 ]]' }, inp
run 'truncate offset>len', { 'p' => '$[[ inputs.long | truncate(50,3) ]]' }, inp
run 'truncate unicode', { 'p' => '$[[ inputs.u | truncate(0,3) ]]' }, inp
run 'truncate on int', { 'p' => '$[[ inputs.n | truncate(0,1) ]]' }, inp
run 'posix_escape', { 'p' => '$[[ inputs.sp | posix_escape ]]' }, inp
run 'posix_escape unicode', { 'p' => '$[[ inputs.u | posix_escape ]]' }, inp
run 'posix_escape empty', { 'p' => '$[[ inputs.e | posix_escape ]]' }, inp
run 'slugify', { 'p' => '$[[ inputs.u | slugify ]]' }, inp
run 'split', { 'p' => "$[[ inputs.csv | split(',') ]]" }, inp
run 'split not last', { 'p' => "$[[ inputs.csv | split(',') | truncate(0,1) ]]" }, inp
run 'split in string', { 'p' => "x $[[ inputs.csv | split(',') ]]" }, inp
run 'split splice', { 'p' => ['a', "$[[ inputs.csv | split(',') ]]"] }, inp
run 'default literal on empty', { 'p' => "$[[ inputs.e | default('fb') ]]" }, inp
run 'default access', { 'p' => '$[[ inputs.nl | default(inputs.n) ]]' }, inp
run 'unknown function', { 'p' => '$[[ inputs.s | upcase ]]' }, inp
run '4 functions', { 'p' => '$[[ inputs.s | slugify | slugify | slugify | slugify ]]' }, inp
run 'expand_vars', { 'p' => '$[[ inputs.sp | expand_vars ]]' }, inp, variables: [{ key: 'HOME', value: '/root' }]
run 'expand_vars masked', { 'p' => '$[[ inputs.sp | expand_vars ]]' }, inp, variables: [{ key: 'HOME', value: 'x', masked: true }]
run 'expand_vars %VAR% ${VAR}', { 'p' => '$[[ inputs.s | expand_vars ]]' }, { s: '%A% ${A} $A $B' }, variables: [{ key: 'A', value: '1' }]
run 'component', { 'p' => '$[[ component.version ]]' }, inp, component: { version: '1.0' }
run 'value containing block', { 'p' => '$[[ inputs.s ]]' }, { s: '$[[ inputs.s ]]' }
run 'access too long', { 'p' => "$[[ inputs.#{'a' * 1100} ]]" }, inp
run 'int/true nodes untouched', { 'p' => 5, 'q' => true, 'r' => nil }, inp
run 'block inside quotes', { 'p' => %q{echo "$[[ inputs.sp ]]"} }, inp
run 'nested $[[ $[[', { 'p' => '$[[ $[[ inputs.s ]] ]]' }, inp
run 'hash input whole', { 'p' => '$[[ inputs.h ]]' }, { h: { 'a' => 1 } }
