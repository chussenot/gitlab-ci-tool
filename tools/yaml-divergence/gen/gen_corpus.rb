# Generates the tricky-YAML corpus. Usage: ruby gen_corpus.rb <outdir>
out = ARGV.fetch(0)
Dir.mkdir(out) unless Dir.exist?(out)
Dir.glob(File.join(out, '*.yml')).each { |f| File.delete(f) }
C = {}
def c(name, body) = C[name] = body

c '01-bool-yaml11', <<~Y
  a_yes: yes
  b_no: no
  c_on: on
  d_off: off
  e_y: y
  f_n: n
  g_True: True
  h_TRUE: TRUE
  i_tRUE: tRUE
  j_Yes: Yes
  k_YES: YES
  l_yES: yES
  m_true: true
  n_Off: Off
  o_quoted_yes: "yes"
  p_Y: Y
Y
c '02-int-octal-hex', <<~Y
  a: 010
  b: 0o10
  c: 0x1F
  d: 0b101
  e: 08
  f: 09
  g: 0_7
  h: -010
  i: +010
  j: 1_000
  k: 1,000
  l: 1,2,3
  m: 12345678901234567890
  n: -0
  o: +12
Y
c '02b-int-0x-underscore', "p: 0x_\nq: 0b_\nr: 0_\n"
c '03-sexagesimal', <<~Y
  a: 1:20
  b: 1:20:30
  c: 190:20:30.15
  d: 1:60
  e: "1:20"
  f: 12:30:00
  g: -1:30
  h: 1:2:3:4
Y
c '04-floats', <<~Y
  a: .inf
  b: -.inf
  c: .NaN
  d: 1e3
  e: 1.0e+3
  f: 1.5e3
  g: 1.5e-3
  h: 1.5
  i: .5
  j: 5.
  k: +.5
  l: 6.8523015e+5
  m: 1_000.5
  n: 1,000.5
  o: .
  p: 1E3
  q: 0.1
  r: -.INF
  s: .Inf
Y
c '05-nulls', <<~Y
  a: ~
  b: null
  c:
  d: Null
  e: NULL
  f: nUll
  g: ""
  h: '~'
  i: !!null ''
Y
c '06a-date', "a: 2024-01-01\n"
c '06b-timestamp-z', "a: 2024-01-01T10:00:00Z\n"
c '06c-timestamp-space', "a: 2024-01-01 10:00:00\n"
c '06d-date-short', "a: 2024-1-1\n"
c '06e-date-invalid-month', "a: 2024-13-01\n"
c '06f-date-quoted', "a: \"2024-01-01\"\nb: '2024-01-01T10:00:00Z'\n"
c '06g-date-invalid-day', "a: 2024-02-30\n"
c '07a-merge-basic', <<~Y
  .base: &base
    a: 1
    b: 1
  job:
    <<: *base
    b: 2
Y
c '07b-merge-key-before', <<~Y
  .base: &base
    a: 1
    b: 1
  job:
    b: 2
    <<: *base
    c: 3
Y
c '07c-merge-multiple', <<~Y
  .a: &a {x: a, y: a}
  .b: &b {x: b, z: b}
  job:
    <<: [*a, *b]
    w: own
Y
c '07d-merge-repeated-key', <<~Y
  .a: &a {x: a}
  .b: &b {x: b, y: b}
  job:
    <<: *a
    <<: *b
Y
c '07e-merge-scalar-alias', <<~Y
  .s: &s scalar
  job:
    <<: *s
    k: v
Y
c '07f-merge-quoted-key', <<~Y
  .a: &a {x: a}
  job:
    "<<": *a
    y: 1
Y
c '07g-merge-str-tag', <<~Y
  .a: &a {x: a}
  job:
    !!str <<: *a
    y: 1
Y
c '07h-merge-inline-map', <<~Y
  job:
    <<: {x: 1, y: 1}
    y: 2
Y
c '07i-merge-nested-deep', <<~Y
  .a: &a
    vars: {A: 1, B: 1}
  job:
    <<: *a
    vars: {B: 2}
Y
c '07j-merge-seq-with-scalar', <<~Y
  .a: &a {x: 1}
  .s: &s str
  job:
    <<: [*a, *s]
    y: 2
Y
c '08-anchors', <<~Y
  scalar: &s hello
  s_alias: *s
  seq: &q [1, 2]
  q_alias: *q
  redefine1: &r first
  redefine2: &r second
  r_alias: *r
  *s : key_from_alias
  map: &m {k: v}
  nested: {a: *m, b: *q}
Y
c '09a-duplicate-keys', <<~Y
  a: 1
  b: x
  a: 2
Y
c '09b-duplicate-nested', <<~Y
  job:
    script: one
    script: two
Y
c '10a-alias-bomb', <<~Y
  a: &a ["lol","lol","lol","lol","lol","lol","lol","lol","lol"]
  b: &b [*a,*a,*a,*a,*a,*a,*a,*a,*a]
  c: &c [*b,*b,*b,*b,*b,*b,*b,*b,*b]
  d: &d [*c,*c,*c,*c,*c,*c,*c,*c,*c]
  e: &e [*d,*d,*d,*d,*d,*d,*d,*d,*d]
  f: &f [*e,*e,*e,*e,*e,*e,*e,*e,*e]
  g: &g [*f,*f,*f,*f,*f,*f,*f,*f,*f]
  h: &h [*g,*g,*g,*g,*g,*g,*g,*g,*g]
  i: &i [*h,*h,*h,*h,*h,*h,*h,*h,*h]
Y
c '10b-alias-small-fanout', <<~Y
  a: &a [x, x, x]
  b: &b [*a, *a, *a]
  c: [*b, *b, *b]
Y
c '10c-cyclic', "--- &1\n- hi\n- *1\n"
c '11-nonstring-keys', <<~Y
  1: int
  true: bool
  on: on_key
  off: off_key
  yes: yes_key
  ~: nullkey
  1.5: float
  010: octal
  :sym: symbol
  y: y_key
  ? [a, b]
  : seq_key
  ? {x: 1}
  : map_key
Y
c '11b-nonstring-key-date', "2024-01-01: d\n"
c '12a-tab-indent', "a:\n\tb: 1\n"
c '12b-tab-after-colon', "a:\tb\nc: \"x\\ty\"\nd: x\ty\n"
c '12c-tab-in-seq', "a:\n  -\tb\n"
c '13a-doc-start-end', "--- \na: 1\n...\n"
c '13b-two-docs-inline', "--- a: 1\n--- b: 2\n"
c '13c-three-docs', "a: 1\n---\nb: 2\n---\nc: 3\n"
c '13d-header-and-two-docs', "spec:\n  inputs:\n    x:\n---\nb: 2\n---\nc: 3\n"
c '13e-yaml-directive-11', "%YAML 1.1\n---\na: 1\n"
c '13f-yaml-directive-12', "%YAML 1.2\n---\na: 1\n"
c '13g-doc-marker-indented-content', "---\n  a: 1\n  b: 2\n"
c '13h-doc-end-then-doc', "a: 1\n...\nb: 2\n"
c '13i-dashes-no-space', "a: 1\n---b: 2\n"
c '13j-trailing-marker-no-newline', "a: 1\n---"
c '13k-empty-second-doc', "a: 1\n---\n"
c '13l-header-empty-content', "spec:\n  inputs:\n---\n"
c '13m-dashes-in-block-scalar', "a: |\n  x\n  --- y\nb: 2\n"
c '13n-marker-tag-content', "spec: {}\n--- !test/content\njob: {script: x}\n"
c '14a-reference', <<~Y
  .base:
    script: [echo a]
  job:
    script:
      - !reference [.base, script]
      - echo b
    vars: !reference [.base]
Y
c '14b-reference-scalar', "a: !reference str\n"
c '14c-reference-map', "a: !reference {b: c}\n"
c '14d-reference-empty', "a: !reference\n"
c '14e-reference-int', "a: !reference [1]\n"
c '14f-reference-anchor', ".x: {k: v}\na: &r !reference [.x]\nb: *r\n"
c '15a-unknown-tags', <<~Y
  a: !foo bar
  b: !foo 123
  c: !foo "123"
  d: !foo [1, 2]
  e: !foo {k: 1}
  f: !!str 123
  g: !!int "5"
  h: !!float 1
  i: !!binary aGVsbG8=
  j: !ruby/sym foo
  k: !!bool yes
  l: !<tag:yaml.org,2002:str> 7
  m: !!timestamp "x"
  n: !!int 0x1F
Y
c '15e-set', "a: !!set {x, y}\n"
c '15b-ruby-regexp-tag', "a: !ruby/regexp /a/\n"
c '15c-ruby-object-tag', "a: !ruby/object:OpenStruct {x: 1}\n"
c '15d-omap', "a: !!omap\n  - x: 1\n  - y: 2\n"
c '16-block-scalars', <<~Y
  lit: |
    line1
      indented
    line3

  lit_strip: |-
    a
    b

  lit_keep: |+
    a

  fold: >
    a
    b

    c
      more
    d
  fold_keep: >+
    a

  lit_indent: |2
      two-extra
  plain_multi: a
    b
    c
  dq_multi: "a
    b\\
    c"
Y
c '17-long-strings', "plain: #{'x' * 100_000}\nquoted: \"#{'y' * 100_000}\"\n"
c '18a-bom', "\xEF\xBB\xBFa: 1\n"
c '18b-unicode', "é: \"caf\\u00e9 \\x41 \\N \\_ \\L \\P \\e\"\n日本: 語\nemoji: \"\\U0001F600\"\n"
c '18c-bom-mid', "a: \"x\xEF\xBB\xBFy\"\n"
c '19a-empty', ""
c '19b-comment-only', "# just a comment\n"
c '19c-whitespace-only', "   \n\n"
c '20a-top-array', "- a\n- b\n"
c '20b-top-scalar', "hello\n"
c '20c-top-false', "false\n"
c '20d-top-empty-map', "{}\n"
c '21-symbols', ":sym_value_key: :sym_value\nb: :\"quoted sym\"\nc: ':not_sym'\ne: ::double\nf: !ruby/sym bar\ng: :1\n"
c '22-misc-scalars', <<~Y
  eq: =
  dot: .
  tilde_str: ~x
  colon_end: 'a:'
  hash_in: a#b
  sp_hash: a #comment
  amp: a&b
  backslash: a\\b
  percent: '%x'
  version: 1.10
  ver2: 1.2.3
  semver: v1.0
  yesno: yes/no
  six: noway!
  nine: 1_2_3
Y
c '23-flow-edge', "a: [a, b, ]\nb: {x: 1, }\nc: [ {k: v}, [1, [2]] ]\nd: {? q}\n"
c '24-syntax-error', "a: b: c\n"
c '24b-syntax-error-2nd-doc', "spec: {}\n---\njob:\n  script: [a\n"
c '25-deep-nesting', ('[' * 120) + (']' * 120) + "\n"
c '25b-deep-nesting-map', "a: " + ('[' * 99) + (']' * 99) + "\n"
c '25c-deep-nesting-boundary', "a: " + ('[' * 100) + (']' * 100) + "\n"
c '26-html', "<!DOCTYPE html>\n<html><body>: x</body></html>\n"
c '27-big-int-key', "12345678901234567890: big\n"
c '28-key-collision-symbol', "a: str_key\n:a: sym_key\n"
c '29-merge-into-reference', ".a: &a {s: !reference [.b]}\n.b: [x]\njob:\n  <<: *a\n"
c '14g-reference-scalar-anchor', "a: &r !reference str\nb: *r\n"
c '14h-reference-map-anchor', "a: &r !reference {x: y}\nb: *r\n"
c '31-merge-in-seq-item', ".a: &a {x: 1}\nlist:\n  - <<: *a\n    y: 2\n"
c '32-merge-chain', ".a: &a {x: 1}\n.b: &b\n  <<: *a\n  y: 2\njob:\n  <<: *b\n  z: 3\n"
c '33-anchor-forward-ref', "a: *later\nb: &later 1\n"
c '34-reference-key', "? !reference [a]\n: v\n"
c '30-crlf', "a: 1\r\nb: |\r\n  x\r\n  y\r\n"

C.each do |name, body|
  File.binwrite(File.join(out, "#{name}.yml"), body)
end
puts "wrote #{C.size} files"
