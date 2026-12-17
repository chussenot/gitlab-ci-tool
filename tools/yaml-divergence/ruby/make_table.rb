Encoding.default_external = Encoding::UTF_8
# Builds a markdown comparison table from out/psych.jsonl and out/go.tsv.
require 'json'
psych = File.readlines(ARGV[0]).map { JSON.parse(_1) }.to_h { [_1['name'], _1] }
go = Hash.new { |h, k| h[k] = {} }
File.foreach(ARGV[1]) { |l| n, lib, res = l.chomp.split("\t", 3); go[n][lib] = res.to_s.strip }
def cell(s) = s.to_s.gsub('|', '\\|').then { _1.size > 260 ? "#{_1[0, 260]}…" : _1 }
def norm_err(s) = s.start_with?('ERR') ? 'ERR' : s
puts '| input | Psych (safe_load, GitLab options) | GitLab loader result (MultiDocYaml→content) | yaml.v3 → any | goccy (ordered) | v4 → any | diverges |'
puts '|---|---|---|---|---|---|---|'
psych.each do |name, h|
  g = go[name]
  base = norm_err(h['psych_raw_sorted'])
  div = []
  { 'v3' => g['v3'], 'goccy' => g['goccy'], 'v4' => g['v4'] }.each { |lib, r| div << lib if norm_err(r.to_s) != base }
  mark = div.empty? ? '' : "**≠ #{div.join(',')}**"
  puts "| #{name} | #{cell(h['psych_raw'])} | #{cell(h['gitlab'])} | #{cell(g['v3'])} | #{cell(g['goccy-ordered'])} | #{cell(g['v4'])} | #{mark} |"
end
