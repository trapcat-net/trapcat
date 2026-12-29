package firewall

import (
	"net"
	"net/netip"
)

// local are networks that no banned user comes from over the internet.
// Blocking one could cut off the router, the name server, a load balancer
// or the containers on this computer.
var local = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/3"),
	netip.MustParsePrefix("::/127"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

type openRange struct {
	net netip.Prefix
	why string
}

// openList is what must never be blocked.
type openList []openRange

func (l *openList) add(p netip.Prefix, why string) { *l = append(*l, openRange{p.Masked(), why}) }

// why returns why n must stay open, or "". A network stays open if any part
// of it must.
func (l openList) why(n netip.Prefix) string {
	for _, r := range l {
		if r.net.Overlaps(n) {
			return r.why
		}
	}
	for _, p := range local {
		if p.Overlaps(n) {
			return "it is a local address"
		}
	}
	return ""
}

// ownAddresses returns the addresses of this computer.
func ownAddresses() []netip.Addr {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				out = append(out, ip)
			}
		}
	}
	return out
}
