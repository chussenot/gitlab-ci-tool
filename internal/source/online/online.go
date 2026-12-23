// Upstream: lib/gitlab/ci/config/external/file/remote.rb:112-121
// Upstream: lib/gitlab/ci/config/external/file/remote.rb:123-203

// Package online holds the sources that use the network: http, which fetches
// remote: includes, and gitlab, which reads project files, project trees and
// resolves component addresses through GitLab's API. Only `lock
// --allow-network` constructs them (ADR-0005; design D10 of
// add-inputs-includes-lockfile); every other command reads the lockfile.
//
// The rules, for both sources: only http and https; no proxy; a dial to an
// address that is not public (loopback, private, link-local, multicast,
// reserved, or NAT64) is refused unless AllowPrivate; a redirect to another
// host or scheme is refused; no cookies; GitLab's timeouts (open 10 s, read
// 30 s); a body is cut at a limit. The http source sends no credentials and
// refuses a URL that holds some; the gitlab source sends Token in
// PRIVATE-TOKEN and never anywhere else, over https unless InsecureHTTP, which
// dials local addresses only.
//
// What is locked follows remote.rb: a 4xx is GitLab's error, the same on
// every attempt (http-status); a 5xx, a 408, 425 or 429 (lock.Transient), a
// timeout or a connection error depends on the moment and is an error, never
// an entry. GitLab retries 5xx and transport errors three times; lock tries
// once and reports them.
package online

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// GitLab's remote include timeouts (Config::HTTP_OPEN_TIMEOUT_SECONDS and
// HTTP_READ_TIMEOUT_SECONDS, lib/gitlab/ci/config.rb:19-20).
const (
	openTimeout = 10 * time.Second
	readTimeout = 30 * time.Second
)

// userAgent names the tool only.
const userAgent = "gitlab-ci-tool"

// ErrPrivateAddress reports a dial refused because the address is not public.
var ErrPrivateAddress = errors.New("refused: not a public address (--allow-private-network allows it)")

// ErrInsecurePublic reports a dial of the gitlab source refused because
// InsecureHTTP would send the token in clear past the local network.
var ErrInsecurePublic = errors.New("refused: --insecure-http reaches a loopback, private or link-local address only")

// Options configure the sources.
type Options struct {
	// ServerFQDN is the context's server_fqdn: the gitlab source talks to
	// https://<ServerFQDN> (see InsecureHTTP), and component addresses start with it.
	ServerFQDN string
	// Token is the GitLab token, "" for anonymous requests.
	Token string
	// AllowPrivate allows dialling non-public addresses.
	AllowPrivate bool
	// InsecureHTTP makes the gitlab source use http://, on a loopback, private
	// or link-local address only. It does not replace AllowPrivate.
	InsecureHTTP bool
	// MaxBytes is max_yaml_size_bytes: the largest remote body.
	MaxBytes int64
	// Transport replaces the guarded transport (tests); the redirect rule
	// still applies, the address rule does not.
	Transport http.RoundTripper
}

// Sources resolves every request type but templates.
type Sources struct {
	client   *http.Client
	maxBytes int64
	gitlab   *gitLab
}

// New returns the sources configured by o.
func New(o Options) *Sources {
	c := newClient(o.Transport, guard(o.AllowPrivate, false))
	api, scheme := c, "https"
	if o.InsecureHTTP {
		api, scheme = newClient(o.Transport, guard(o.AllowPrivate, true)), "http"
	}
	base, err := gitLabBase(scheme, o.ServerFQDN)
	return &Sources{client: c, maxBytes: o.MaxBytes, gitlab: &gitLab{fqdn: o.ServerFQDN, base: base, baseErr: err, token: o.Token, client: api}}
}

// gitLabBase is <scheme>://<fqdn>: a host, an optional port and an optional
// relative URL root, nothing else, so that the token goes to that host only.
func gitLabBase(scheme, fqdn string) (string, error) {
	u, err := url.Parse(scheme + "://" + fqdn)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(fqdn, "?#@\\") {
		return "", fmt.Errorf("server_fqdn %q is not a host name with an optional port and path", fqdn)
	}
	return scheme + "://" + u.Host + strings.TrimSuffix(u.EscapedPath(), "/"), nil
}

// Resolve implements lock.Resolver.
func (s *Sources) Resolve(ctx context.Context, req lock.Request) (*lock.Resolution, error) {
	switch req.Type {
	case lock.TypeRemote:
		return s.remote(ctx, req.URL)
	case lock.TypeProjectFile:
		return s.gitlab.projectFile(ctx, req)
	case lock.TypeProjectTree:
		return s.gitlab.projectTree(ctx, req)
	case lock.TypeComponent:
		return s.gitlab.component(ctx, req.Address)
	}
	return nil, fmt.Errorf("the network sources do not resolve %s requests", req.Type)
}

// control is net.Dialer's Control: it sees the address actually dialled,
// after DNS resolution and before the connection.
type control func(network, address string, _ syscall.RawConn) error

// guard is the address rule: a public address, any with allowPrivate; with
// insecure, a local one.
func guard(allowPrivate, insecure bool) control {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		ip = ip.Unmap() // ::ffff:a.b.c.d is dialled as a.b.c.d
		switch {
		case insecure && !local(ip):
			return fmt.Errorf("%s: %w", host, ErrInsecurePublic)
		case !allowPrivate && !public(ip):
			return fmt.Errorf("%s: %w", host, ErrPrivateAddress)
		}
		return nil
	}
}

// local reports a loopback, private or link-local address. It is narrower
// than !public, which holds NAT64 and 6to4 forms of public addresses.
func local(ip netip.Addr) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func newClient(rt http.RoundTripper, allow control) *http.Client {
	if rt == nil {
		d := &net.Dialer{Timeout: openTimeout, Control: allow}
		rt = &http.Transport{
			Proxy:                 nil, // a proxy would dial for us, past the address rule
			DialContext:           d.DialContext,
			TLSHandshakeTimeout:   openTimeout,
			ResponseHeaderTimeout: readTimeout,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          4,
			IdleConnTimeout:       readTimeout,
		}
	}
	return &http.Client{Transport: rt, Timeout: readTimeout, CheckRedirect: sameOrigin}
}

// special holds the IPv4 blocks, and the IPv6 blocks of 2000::/3, that the
// IANA special-purpose address registries do not list as globally reachable.
// The few reachable addresses inside 192.0.0.0/24 and 2001::/23 (anycast and
// protocol assignments) are refused with their block.
var special = prefixes(
	"0.0.0.0/8",       // this network
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // carrier-grade NAT
	"127.0.0.0/8",     // loopback
	"169.254.0.0/16",  // link-local
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // documentation
	"192.88.99.0/24",  // 6to4 relay, deprecated
	"192.168.0.0/16",  // private
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"224.0.0.0/4",     // multicast
	"240.0.0.0/4",     // reserved, limited broadcast
	"2001::/23",       // IETF protocol assignments: Teredo, benchmarking, ORCHID
	"2001:db8::/32",   // documentation
	"2002::/16",       // 6to4: embeds an IPv4 address
	"3fff::/20",       // documentation
)

// globalUnicast is the only IPv6 space IANA allocates addresses from. Outside
// it are loopback, NAT64 (64:ff9b::/96 and 64:ff9b:1::/48, which embed an
// IPv4 address), discard-only, SRv6, unique local, link-local and multicast.
var globalUnicast = netip.MustParsePrefix("2000::/3")

func prefixes(list ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range list {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

// public reports whether ip, unmapped, may be dialled without AllowPrivate.
func public(ip netip.Addr) bool {
	return (ip.Is4() || globalUnicast.Contains(ip)) &&
		!slices.ContainsFunc(special, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// sameOrigin refuses a redirect to another scheme or host: the gitlab
// source's token header would follow it.
func sameOrigin(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if first := via[0].URL; req.URL.Scheme != first.Scheme || req.URL.Host != first.Host {
		return fmt.Errorf("redirect to %s refused: another host or scheme", req.URL.Redacted())
	}
	return nil
}

// get sends a GET with header and returns the status, the header and at
// most limit bytes of the body; a longer body is an error.
func get(ctx context.Context, c *http.Client, u string, header http.Header, limit int64) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	return do(c, req, limit)
}

// do sends req and returns the status, the header and at most limit bytes
// of the body.
func do(c *http.Client, req *http.Request, limit int64) (int, http.Header, []byte, error) {
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return 0, nil, nil, err
	}
	if int64(len(body)) > limit {
		return 0, nil, nil, fmt.Errorf("the response is larger than %d bytes", limit)
	}
	return resp.StatusCode, resp.Header, body, nil
}

// remote fetches a remote: URL as File::Remote does, once.
func (s *Sources) remote(ctx context.Context, raw string) (*lock.Resolution, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("not an http or https URL")
	}
	if u.User != nil {
		return nil, errors.New("the URL holds credentials, which the http source never sends")
	}
	code, header, body, err := get(ctx, s.client, raw, nil, s.maxBytes)
	switch {
	case err != nil:
		return nil, err
	case code >= 400 && code < 500 && !lock.Transient(code):
		return &lock.Resolution{Outcome: lock.HTTPStatus, Failure: &lock.Failure{Status: code}}, nil
	case code >= 200 && code < 300 && len(body) == 0:
		// HTTParty reads an empty body as no response (remote.rb:140).
		return &lock.Resolution{Outcome: lock.EmptyResponse, Failure: &lock.Failure{}}, nil
	case code >= 200 && code < 300:
		return &lock.Resolution{Outcome: lock.Found, Resolved: map[string]string{"url": raw}, Content: body,
			Charset: lock.CharsetOf(strings.Join(header.Values("Content-Type"), ", "), body)}, nil
	}
	return nil, fmt.Errorf("HTTP %d", code)
}
