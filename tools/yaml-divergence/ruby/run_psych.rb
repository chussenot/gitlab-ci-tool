# For each corpus file prints: name \t raw-psych-result \t gitlab-loader-result (JSON lines)
require_relative 'gitlab_shim'
dir = ARGV.fetch(0)
Dir.glob(File.join(dir, '*.yml')).sort.each do |path|
  name = File.basename(path, '.yml')
  content = File.binread(path).force_encoding(Encoding::UTF_8)
  raw = gitlab_psych_raw(content)
  gl = begin
    Timeout.timeout(20) { gitlab_load_content(content) }
  rescue Timeout::Error
    { ok: false, error: 'TIMEOUT' }
  end
  rawc = raw[:ok] ? canon_top(raw[:value]) : "ERR #{raw[:error_class]}: #{raw[:error]}"
  glc = gl[:ok] ? "docs=#{gl[:docs]} header=#{gl[:header]} content=#{canon_top(gl[:content])}" : "ERR #{gl[:error_class]}: #{gl[:error]}"
  raws = raw[:ok] ? canon_top(raw[:value], sorted: true) : rawc
  puts JSON.generate({ name: name, psych_raw: rawc, psych_raw_sorted: raws, gitlab: glc })
end
