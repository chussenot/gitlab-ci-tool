// Upstream: gems/gitlab-http/lib/gitlab/http_v2/url_blocker.rb:20-33
// Upstream: gems/gitlab-http/lib/gitlab/http_v2/url_blocker.rb:473-492

package source

import (
	"net/netip"
	"slices"
	"strings"
)

// metadataIPs is UrlBlocker::CLOUD_METADATA_IPS.
var metadataIPs = []netip.Addr{
	netip.MustParseAddr("169.254.169.254"), netip.MustParseAddr("fd00:ec2::254"),
	netip.MustParseAddr("100.100.100.200"), netip.MustParseAddr("192.0.0.192"),
}

// CloudMetadataHost reports a URL host (no brackets) that GitLab never
// requests, whatever its settings: the metadata host name, or a metadata
// address written as IPv4 or, as IPAddr#native reads it, inside ::ffff:0:0/96
// or ::/96. It looks nothing up.
func CloudMetadataHost(host string) bool {
	if strings.EqualFold(host, "metadata.google.internal") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	if b := ip.As16(); ip.Is6() && netip.PrefixFrom(netip.IPv6Unspecified(), 96).Contains(ip) {
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	return slices.Contains(metadataIPs, ip)
}
