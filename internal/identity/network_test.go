package identity

import (
	"net/netip"
	"testing"
)

func TestNetworkString(t *testing.T) {
	cases := map[string]string{
		"203.0.113.7":                 "203.0.113.7",
		"::ffff:203.0.113.7":          "203.0.113.7",
		"2001:db8:1:2:aaaa:bbbb::1":   "2001:db8:1:2::/64",
		"2001:db8:1:2::":              "2001:db8:1:2::/64",
		"::1":                         "::1",
		"fe80::1":                     "fe80::1", // every device on the local network has fe80::/64
		"fd00::1":                     "fd00::1",
		"64:ff9b::cb00:7107":          "64:ff9b::cb00:7107", // NAT64: this /64 is all of IPv4
		"2001:0:4136:e378:8000::3fff": "2001:0:4136:e378:8000::3fff",
	}
	for in, want := range cases {
		if got := NetworkString(netip.MustParseAddr(in)); got != want {
			t.Errorf("NetworkString(%s) = %s, want %s", in, got, want)
		}
	}
	if n := Network(netip.Addr{}); n.IsValid() {
		t.Errorf("an invalid address has no network, got %v", n)
	}
}
