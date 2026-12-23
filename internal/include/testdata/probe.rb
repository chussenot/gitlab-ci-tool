# Records what GitLab makes of include:remote URLs: Gitlab::UrlSanitizer.valid?, then the
# gitlab-http client File::Remote calls (its real one, not the oracle's stand-in), stopped
# at the DNS lookup, so that nothing is resolved or requested. TestRecordedURLs replays
# testdata/recorded.json. The two pinned Rubies must write the same file:
#
#   GITLAB_DIR=<checkout> ruby internal/include/testdata/probe.rb > internal/include/testdata/recorded.json
#
# A row's answer is one of `request` (the lookup was reached), `blocked: <reason>`,
# `scheme` (HTTParty::UnsupportedURIScheme, which File::Remote rescues) or `raises: <class>`
# (nothing rescues it). `pad` is a number of "a" to append to the URL; `binary` is a URL
# written `!!binary`.
require_relative '../../../tools/oracle/lib/boot'
OracleBoot.load!
require File.join(ENV.fetch('GITLAB_DIR'), 'gems/gitlab-http/lib/gitlab-http')
Gitlab::HTTP_V2.configuration.allowed_internal_uris = []

Lookup = Class.new(StandardError)
Addrinfo.define_singleton_method(:getaddrinfo) { |*| raise Lookup }
TCPSocket.define_singleton_method(:open) { |*| abort('probe: a connection was attempted') }

# Gitlab::HTTP#http_v2_options with an instance's default settings, then File::Remote's.
OPTIONS = {
  allow_local_requests: false, deny_all_requests_except_allowed: false, dns_rebinding_protection_enabled: true,
  outbound_local_requests_allowlist: [], silent_mode_enabled: false,
  async: true, open_timeout: 1, read_timeout: 1, write_timeout: 1, timeout: 1, max_bytes: 1
}.freeze

def answer(url)
  Gitlab::HTTP_V2.get(url, OPTIONS.dup).execute.value
  abort("probe: #{url.inspect} got a response")
rescue Lookup
  'request'
rescue Gitlab::HTTP_V2::BlockedUrlError => e
  "blocked: #{e.message.delete_prefix('URL is blocked: ')}"
rescue HTTParty::UnsupportedURIScheme
  'scheme'
rescue StandardError => e
  "raises: #{e.class}"
end

BASE = { scheme: 'https', s1: '://', user: 'user:pw', s2: '@', host: 'example.com', s3: ':', port: '8443',
         s4: '/', path: 'ci/a.yml', s5: '?', query: 'ref=main', s6: '#', fragment: 'top' }.freeze
PARTS = %i[scheme user host port path query fragment].freeze
INSERTS = [' ', "\t", "\n", 'é', '%', '%zz', '%4', '%41', '[', ']', '{', '|', '^', '\\', '#', '?', '@', ':', '/'].freeze

urls = [BASE.values.join]
PARTS.each do |part|
  INSERTS.each do |ins|
    v = BASE[part]
    urls << BASE.merge(part => v[0, 2] + ins + v[2..]).values.join # inside
    urls << BASE.merge(part => v + ins).values.join                # at the end
  end
  urls << BASE.merge(part => '').values.join
end
# The characters again where nothing else can go wrong, and in the schemes HTTParty refuses.
INSERTS.each { |ins| urls << "https://example.com/a#{ins}b.yml" << "ssh://example.com/a#{ins}b.yml" << "git:a#{ins}b.yml" }
%w[http https ssh git].each do |s|
  ['', '/', '//', '///', 'a.yml', '/a.yml', '//x', '//x/a.yml', '///a.yml', '?a.yml', '#a.yml', '//?a.yml',
    '//:80/a.yml', '//@/a.yml', '//@x/a.yml', '//:@x/a.yml', '//x:/a.yml', '//x:99999/a.yml'].each { |r| urls << "#{s}:#{r}" }
end
hosts = <<~'HOSTS'.split
  [::1] [::] [1::2] [1:2:3:4:5:6:7:8] [1:2:3:4:5:6:7::] [::2:3:4:5:6:7:8] [1:2:3:4:5:6:7:8:9] [1::2::3] [12345::]
  [::ffff:1.2.3.4] [::1.2.3.256] [1:2:3:4:5:6:1.2.3.4] [::ffff:169.254.169.254] [::169.254.169.254] [::a9fe:a9fe] [fd00:ec2::254]
  [FD00:0EC2:0::0254] [fe80::1%25eth0] [fe80::1%eth0] [v1.a:b] [v1.] [vg.a] [] [x] [::1 ::1 [::1]x x[::1] [[::1]]
  bücher.example xn--bcher-kva.example é 例え.jp ex%C3%A9.com %65xample.com 127.0.0.1 0x7f.1 2130706433 1.2.3 256.1.1.1
  169.254.169.254 0169.254.169.254 169.254.169.254. 2852039166 100.100.100.200 192.0.0.192 metadata.google.internal
  METADATA.google.INTERNAL metadata.google.internal. localhost example.com. .example.com -a.com _a.com a_b.com a..b a!b $a ~a
  *.com (a) ; , = & + ' "a" <a> a%00b a%0ab a%20b
HOSTS
hosts.each { |h| urls << "https://#{h}/a.yml" }
%w[0 80 00080 65535 65536 099999 -1 +80 8a 80:80 ٣ 99999999999999999999].each { |p| urls << "https://x:#{p}/a.yml" << "https://[::1]:#{p}/a.yml" }
urls.push('a.yml', '//x/a.yml', '', 'HTTPS://x/a.yml', 'Https://x/a.yml', 'ftp://x/a.yml', 'https//x/a.yml', '://x/a.yml',
  "https://x/a.yml\n", " https://x/a.yml", "\thttps://x/a.yml", "https://x/a.yml ", "https://x/\r\na.yml", "https://x/a\u00a0b.yml", "https://x/a\u0001b.yml", "https://x/a\u007fb.yml",
  "https://x/?a\n%zz.yml", "https://x/?%\nzz.yml", 'https://x/?%4z.yml', 'https://x/?a%.yml', 'https://x/?a%z', 'https:a.yml?%zz', 'https:/a.yml?%zz',
  'https://x/%0aa.yml', 'https://x/%C3%A9.yml', 'https://x/?é%zz.yml', "https://x/a'b.yml", 'https://x/a"b.yml', 'https://x/a<b>.yml', 'https://x/a`b.yml',
  'https://x/a}b.yml', 'https://x//a.yml', 'https://x/../a.yml', 'https://x/;a,b=c&d+e.yml', 'https://a:b:c@x/a.yml', 'https://a@b:c@x/a.yml', 'https://%zz@x/a.yml', 'https://%41@x/a.yml')

rows = urls.uniq.map { |u| [u, 0] }
rows << ['https://example.com/', 14_980] << ['https://example.com/', 14_981] << ['ssh://example.com/', 14_983] << ['https://example.com/?', 20_000]
rows.map! { |url, pad| [url, pad, false] }
# White space outside ASCII, which is none in a !!binary URL.
spaces = ["\u00a0", "\u0085"].flat_map { |s| ["https://x#{s}/a.yml", "https://x#{s}y/a.yml", "https://x:80#{s}/a.yml", "https://#{s}@x/a.yml", "#{s}https://x/a.yml", "https:#{s}"] }
rows.concat(spaces.map { |url| [url, 0, false] })
rows.concat((urls + spaces).uniq.reject(&:ascii_only?).map { |url| [url, 0, true] })
rows.map! do |url, pad, binary|
  full = url + 'a' * pad
  full = full.b if binary
  { url: url, pad: pad, binary: binary, valid: Gitlab::UrlSanitizer.valid?(full), answer: answer(full) }.reject { |k, v| (k == :pad && v.zero?) || (k == :binary && !v) }
end
puts "[\n#{rows.map { |r| JSON.generate(r) }.join(",\n")}\n]"
