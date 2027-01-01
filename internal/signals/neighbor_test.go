package signals

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestNeighbor(t *testing.T) {
	ctx := context.Background()
	m := store.NewMemory()
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("2001:db8:1:2::1"), Reason: "cheating", Names: []string{"Tom"}})
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("2001:db8:1:5::1"), Reason: "cheating", Names: []string{"Eve"}, Created: time.Unix(1, 0)})
	c := Neighbor{Bans: m, Listed: func(ip netip.Addr) bool { return ip == netip.MustParseAddr("2001:db8:1:4::1") }}
	for ip, want := range map[string]int{
		"2001:db8:1:3::1":   NeighborWeight,
		"2001:db8:1:2::9":   0, // banned itself, and another one in the block is too
		"2001:db8:1:4::1":   0, // on a VPN list
		"2001:db8:1:103::1": 0,
		"203.0.113.7":       0,
	} {
		sigs, err := c.Collect(ctx, event.Event{IP: netip.MustParseAddr(ip)})
		if err != nil {
			t.Fatal(err)
		}
		got := 0
		for _, s := range sigs {
			got += s.Weight
			if !strings.Contains(s.Reason, "2001:db8:1:2::/64") || !strings.Contains(s.Reason, "cheating") {
				t.Errorf("reason: %s", s.Reason)
			}
		}
		if got != want {
			t.Errorf("%s: got %d, want %d", ip, got, want)
		}
	}
}
