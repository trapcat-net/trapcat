package identity

import (
	"net/netip"
	"slices"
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

func TestNeighbors(t *testing.T) {
	ip := netip.MustParseAddr("2001:db8:1:2a7::99")
	got := Neighbors(ip)
	if len(got) != 255 || got[0].String() != "2001:db8:1:200::/64" || got[254].String() != "2001:db8:1:2ff::/64" {
		t.Fatalf("got %d: %v", len(got), got)
	}
	if slices.Contains(got, Network(ip)) {
		t.Error("its own network is not a neighbor")
	}
	for _, alone := range []string{"203.0.113.7", "::ffff:203.0.113.7", "fe80::1", "fd00::1", "64:ff9b::1", "2001:0:1:2::1", "::1"} {
		if got := Neighbors(netip.MustParseAddr(alone)); len(got) != 0 {
			t.Errorf("%s: got %d neighbors", alone, len(got))
		}
	}
}
