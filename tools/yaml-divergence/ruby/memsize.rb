require 'objspace'
require 'yaml'
def m(label, o) = puts("#{label.ljust(28)} #{ObjectSpace.memsize_of(o)}")
m 'nil/true/1/:sym/1.5', [nil, true, 1, :sym, 1.5].map { ObjectSpace.memsize_of(_1) }.inspect
m '""', +''
(%w[x*23 x*24 x*100 x*1000]).each { |e| n = e.split('*')[1].to_i; m("str #{n}B (literal)", 'x' * n) }
# strings as Psych creates them
YAML.safe_load("a: #{'x'*23}\nb: #{'x'*24}\nc: #{'x'*100}\n").each { |k, v| m("psych str #{v.bytesize}B", v) }
m '{} ', {}
(1..10).each { |n| m("hash #{n} entries (psych)", YAML.safe_load((1..n).map { |i| "k#{i}: 1" }.join("\n"))) }
m '[]', []
(1..6).each { |n| m("array #{n} (psych)", YAML.safe_load("[#{(['1'] * n).join(',')}]")) }
m 'bignum', 12345678901234567890
