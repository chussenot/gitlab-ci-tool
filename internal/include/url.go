// Upstream: lib/gitlab/url_sanitizer.rb:60-79
// Upstream: gems/gitlab-http/lib/gitlab/http_v2/url_blocker.rb:232-242
// Upstream: gems/gitlab-http/lib/gitlab/http_v2/url_blocker.rb:392-426

package include

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The readings GitLab makes of an include:remote URL before it connects: its
// address check (UrlSanitizer.valid?, on Addressable 2.9.0), whose refusal is an
// ordinary error; HTTParty's URI.parse (uri 1.1.2), whose refusal nothing
// rescues; then HTTParty's scheme check and GitLab's UrlBlocker (readRemoteURL).

var (
	urlSchemes  = []string{"http", "https", "ssh", "git"} // UrlSanitizer::ALLOWED_SCHEMES
	urlUserinfo = regexp.MustCompile(`(?i)^((?:git|ssh|https?):)//.*@`)
	// addressableURL is Addressable's URIREGEX up to the path: what follows
	// the path is never refused.
	addressableURL      = regexp.MustCompile(`^(?:([^:/?#]+):)?(//[^/?#]*)?([^?#]*)`)
	addressableUserinfo = regexp.MustCompile(`(?m)^[^\[\]]*@`)
	addressablePort     = regexp.MustCompile(`(?m):([^:@\[\]]*?)$`)
	addressableDigits   = regexp.MustCompile(`(?m)^[0-9]+$`)
	addressableIP       = regexp.MustCompile(`^\[(.*)\]$`)
	addressableIPChars  = regexp.MustCompile(`^[a-zA-Z0-9\-._~!$&'()*+,;=:]*$`)
	percentEscape       = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
)

// validURL is Gitlab::UrlSanitizer.valid?: Addressable parses the string,
// stripped and without its credentials, and its scheme is http, https, ssh or
// git, in lower case.
func validURL(url tree.RubyString) bool {
	s := url.String()
	if url.IsBinary() { // a byte that is not ASCII is no character: no space, for one
		b := []byte(s)
		for i, c := range b {
			b[i] = min(c, utf8.RuneSelf)
		}
		s = string(b)
	}
	s = urlUserinfo.ReplaceAllString(strings.Trim(s, "\x00\t\n\v\f\r "), "${1}//")
	m := addressableURL.FindStringSubmatch(s)
	scheme, path := m[1], m[3]
	authority, hasAuthority := strings.CutPrefix(m[2], "//")
	if !slices.Contains(urlSchemes, scheme) {
		return false
	}
	if !hasAuthority {
		return scheme == "git" || path != ""
	}
	host := authority
	if loc := addressableUserinfo.FindStringIndex(host); loc != nil {
		host = host[:loc[0]] + host[loc[1]:]
	}
	if loc := addressablePort.FindStringIndex(host); loc != nil {
		host = host[:loc[0]] + host[loc[1]:]
	}
	// The port is read from the whole authority, credentials included.
	if m := addressablePort.FindStringSubmatch(authority); m != nil && m[1] != "" {
		port := percentEscape.ReplaceAllStringFunc(m[1], func(e string) string {
			b, _ := strconv.ParseUint(e[1:], 16, 8)
			return string([]byte{byte(b)})
		})
		if !utf8.ValidString(port) || !addressableDigits.MatchString(port) {
			return false
		}
	}
	if host == "" && path == "" && scheme != "git" {
		return false
	}
	// Addressable::URI#validate matches the host with a [[:space:]] regexp, not blank?.
	if strings.ContainsAny(host, `<>{}/\?#@"`) || strings.ContainsFunc(host, unicode.IsSpace) {
		return false
	}
	ip := addressableIP.FindStringSubmatch(host)
	return ip == nil || addressableIPChars.MatchString(ip[1])
}

// rfc3986URI is URI::RFC3986_Parser::RFC3986_URI: every part but the query is
// limited to its RFC 3986 characters. Its groups are the scheme, the host, the
// port, the opaque part (a path with no leading slash) and the query.
var rfc3986URI = func() *regexp.Regexp {
	const (
		pct   = `%[0-9A-Fa-f]{2}`
		chars = `!$&-.0-9;=A-Z_a-z~` // unreserved and sub-delims
		seg   = `(?:` + pct + `|[` + chars + `:@/])`
		octet = `(?:[1-9][0-9]|1[0-9]{2}|2[0-4][0-9]|25[0-5]|[0-9])`
		h16   = `[0-9A-Fa-f]{1,4}`
		ls32  = `(?:` + h16 + `:` + h16 + `|` + octet + `(?:\.` + octet + `){3})`
		ipv6  = `(?:(?:` + h16 + `:){6}` + ls32 +
			`|::(?:` + h16 + `:){5}` + ls32 +
			`|` + h16 + `::(?:` + h16 + `:){4}` + ls32 +
			`|(?:(?:` + h16 + `:)?` + h16 + `)?::(?:` + h16 + `:){3}` + ls32 +
			`|(?:(?:` + h16 + `:){0,2}` + h16 + `)?::(?:` + h16 + `:){2}` + ls32 +
			`|(?:(?:` + h16 + `:){0,3}` + h16 + `)?::` + h16 + `:` + ls32 +
			`|(?:(?:` + h16 + `:){0,4}` + h16 + `)?::` + ls32 +
			`|(?:(?:` + h16 + `:){0,5}` + h16 + `)?::` + h16 +
			`|(?:(?:` + h16 + `:){0,6}` + h16 + `)?::)`
		host = `(\[(?:` + ipv6 + `|v[0-9A-Fa-f]+\.[` + chars + `:]+)\]|(?:` + pct + `|[` + chars + `])*)`
	)
	return regexp.MustCompile(`^([A-Za-z][+\-.0-9A-Za-z]*):` +
		`(?://(?:(?:` + pct + `|[` + chars + `:])*@)?` + host + `(?::([0-9]*))?(?:/` + seg + `*)?` +
		`|/(?:(?:` + pct + `|[` + chars + `:@])` + seg + `*)?` +
		`|((?:` + pct + `|[` + chars + `:@])` + seg + `*)?)` +
		`(?:\?([^#]*))?` +
		`(?:#(?:` + pct + `|[` + chars + `:@/?])*)?$`)
}()

// badQueryEscape is what URI::Generic#query= refuses, white space removed; an
// opaque URI has no query. One hexadecimal digit after the % is enough.
var (
	badQueryEscape = regexp.MustCompile(`%[^0-9A-Fa-f]{2}`)
	querySpace     = strings.NewReplacer("\t", "", "\r", "", "\n", "")
)

// The errors of remoteURL.raises.
const (
	invalidURI    = "URI::InvalidURIError"
	noRequestPath = "ArgumentError"
)

// remoteURL is what GitLab's HTTP client makes of a URL before it looks its
// host up: at most one field is set, and none for a URL it would request.
type remoteURL struct {
	raises  string // the Ruby error it raises, which nothing rescues
	scheme  bool   // HTTParty::UnsupportedURIScheme
	blocked string // the reason of UrlBlocker::BlockedUrlError
}

// maxURLLength is the longest URL Gitlab::Patch::Uri lets URI.parse read.
const maxURLLength = 15_000

// readRemoteURL reads s, a URL validURL accepts, neither stripped nor escaped.
// The addresses UrlBlocker refuses after the DNS lookup or by an instance
// setting (localhost, a private network) are not told apart from the others.
func readRemoteURL(s string) remoteURL {
	if utf8.RuneCountInString(s) > maxURLLength || strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) {
		return remoteURL{raises: invalidURI}
	}
	m := rfc3986URI.FindStringSubmatch(s)
	if m == nil {
		return remoteURL{raises: invalidURI}
	}
	scheme, host, port, opaque, query := m[1], m[2], m[3], m[4], m[5]
	switch {
	case opaque == "" && badQueryEscape.MatchString(querySpace.Replace(query)):
		return remoteURL{raises: invalidURI}
	case scheme != "http" && scheme != "https":
		return remoteURL{scheme: true}
	case opaque != "": // Net::HTTP::Get has no path to request
		return remoteURL{raises: noRequestPath}
	}
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n > 65535 {
			return remoteURL{blocked: "Port is invalid"}
		}
	}
	bare := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if bare == host && !hostStart.MatchString(host) {
		return remoteURL{blocked: "Hostname or IP address invalid"}
	}
	if source.CloudMetadataHost(bare) {
		return remoteURL{blocked: "Requests to cloud metadata endpoints are not allowed"}
	}
	return remoteURL{}
}

var hostStart = regexp.MustCompile(`^[0-9A-Za-z]`)
