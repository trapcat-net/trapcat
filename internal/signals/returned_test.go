package signals

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/trapcat-net/trapcat/internal/store"
)

func TestFindReturned(t *testing.T) {
	on := func(ip string, names ...string) *Match {
		return &Match{Ban: store.Ban{IP: netip.MustParseAddr(ip), Names: names}}
	}
	name := func(kind string, weight int, evidence, ip, n string) Signal {
		m := on(ip, n)
		m.Name = n
		return Signal{Name: kind, Weight: weight, Evidence: evidence, Ban: m}
	}
	account := func(m *Match) Signal {
		return Signal{Name: BannedClientID, Weight: 90, Evidence: "same account", Ban: m}
	}
	ip := func(weight int, m *Match) Signal {
		return Signal{Name: "banned_ip", Weight: weight, Evidence: "same IP", Ban: m}
	}
	vpn := func(weight int) Signal { return Signal{Name: "vpn", Weight: weight, Evidence: "uses a VPN"} }
	datacenter := Signal{Name: "datacenter", Weight: 20, Evidence: "uses a datacenter IP"}
	similar := name("similar_name", 25, "similar name", "192.0.2.1", "Tom")

	for title, c := range map[string]struct {
		sigs     []Signal
		names    []string // nil: not sure enough
		evidence []string
	}{
		"nothing":            {},
		"account":            {[]Signal{account(on("192.0.2.1", "Tom"))}, []string{"Tom"}, []string{"same account"}},
		"account and VPN":    {[]Signal{account(on("192.0.2.1", "Tom")), vpn(25), datacenter}, []string{"Tom"}, []string{"same account", "uses a VPN"}},
		"shared ban":         {[]Signal{account(on("192.0.2.1", "Eve", "Tom"))}, []string{"Eve", "Tom"}, []string{"same account"}},
		"shared ban, name":   {[]Signal{account(on("192.0.2.1", "Eve", "Tom")), similar}, []string{"Tom"}, []string{"same account", "similar name"}},
		"IP and name":        {[]Signal{ip(60, on("192.0.2.1", "Eve", "Tom")), similar}, []string{"Tom"}, []string{"same IP", "similar name"}},
		"IP alone, blocking": {[]Signal{ip(100, on("192.0.2.1", "Tom"))}, nil, nil},
		"every VPN blocked":  {[]Signal{vpn(90), similar}, nil, nil},
		// The IP is Eve's and the name Tom's: neither is sure.
		"two people": {[]Signal{ip(60, on("192.0.2.2", "Eve")), similar}, nil, nil},
		// Tom was banned on both.
		"two bans of one": {[]Signal{ip(60, on("192.0.2.2", "Tom")), similar}, []string{"Tom"}, []string{"same IP", "similar name"}},
		// Signals like this do not say who it is.
		"only circumstances": {[]Signal{vpn(30), datacenter, {Name: "joined_after_ban", Weight: 25, Ban: on("192.0.2.1", "Tom")}, {Name: "same_provider", Weight: 25, Ban: on("192.0.2.1", "Tom")}}, nil, nil},
		"IP without a name":  {[]Signal{ip(60, on("192.0.2.1")), vpn(25)}, nil, []string{"same IP", "uses a VPN"}},
	} {
		got, ok := FindReturned(c.sigs, "Tom_2")
		if ok != (c.evidence != nil) || !slices.Equal(got.Names, c.names) || !slices.Equal(got.Evidence, c.evidence) {
			t.Errorf("%s: got %v %q %q, want %q %q", title, ok, got.Names, got.Evidence, c.names, c.evidence)
		}
	}
	if got, _ := FindReturned([]Signal{account(on("192.0.2.1", "Eve", "Tom"))}, "Tom"); !slices.Equal(got.Names, []string{"Tom"}) {
		t.Errorf("their own name is on the ban: got %q", got.Names)
	}
}
