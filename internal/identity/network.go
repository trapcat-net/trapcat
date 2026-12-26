package identity

import "net/netip"

// ipv6HomeBits is the size of the IPv6 network one customer gets. A
// device can take any address inside it, and a new one at any time.
const ipv6HomeBits = 64

// sharedIPv6 are networks where many unrelated people share one /64,
// because the address embeds an IPv4 address. Only the exact address
// says something about a person there.
var sharedIPv6 = []netip.Prefix{
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64: all of IPv4 in one /64
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64, local use
	netip.MustParsePrefix("2001::/32"),      // Teredo: one /64 per server
}

// Network returns the addresses that belong to the same connection as
// ip: the whole /64 for a public IPv6 address, and otherwise just ip.
// An IPv4-mapped IPv6 address counts as IPv4.
func Network(ip netip.Addr) netip.Prefix {
	ip = ip.Unmap().WithZone("")
	bits := ip.BitLen()
	if ip.Is6() && ip.IsGlobalUnicast() && !ip.IsPrivate() {
		bits = ipv6HomeBits
		for _, p := range sharedIPv6 {
			if p.Contains(ip) {
				bits = ip.BitLen()
			}
		}
	}
	return netip.PrefixFrom(ip, bits).Masked()
}

// NetworkString returns Network(ip) as text for admins: "2001:db8::/64",
// or the plain address if the network is a single one.
func NetworkString(ip netip.Addr) string {
	n := Network(ip)
	if n.IsSingleIP() {
		return n.Addr().String()
	}
	return n.String()
}
