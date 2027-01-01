package signals

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/iplist"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestNewcomer(t *testing.T) {
	const minute, hour, day = time.Minute, time.Hour, 24 * time.Hour
	now := time.Now()
	cases := map[string]struct {
		id       string
		known    time.Duration // how long ago the first user was ever seen
		first    time.Duration // how long ago this user was first seen; 0 is never
		ban      time.Duration // how long ago the ban was made
		banIP    string
		nameless bool // the ban is on an IP only
		ip       string
		want     string
		weight   int
	}{
		"evader on the same provider": {"new", 30 * day, 0, 5 * minute, "10.0.0.1", false, "10.0.9.9", "new_user joined_after_ban same_provider", 55},
		"comes back an hour later":    {"new", 30 * day, hour, hour + 5*minute, "10.0.0.1", false, "10.0.9.9", "new_user joined_after_ban same_provider", 55},
		"other provider":              {"new", 30 * day, 0, 5 * minute, "10.0.0.1", false, "20.0.0.1", "new_user joined_after_ban", 30},
		"hours after the ban":         {"new", 30 * day, 0, 5 * hour, "10.0.0.1", false, "10.0.9.9", "new_user same_provider", 30},
		"days after the ban":          {"new", 30 * day, 0, 5 * day, "10.0.0.1", false, "10.0.9.9", "new_user", 5},
		"here before the ban":         {"new", 30 * day, 10 * minute, 5 * minute, "10.0.0.1", false, "10.0.9.9", "new_user", 5},
		"same IP":                     {"new", 30 * day, 0, 5 * minute, "10.0.0.1", false, "10.0.0.1", "new_user joined_after_ban", 30},
		"next to the banned network":  {"new", 30 * day, 0, 5 * minute, "2001:db8:1:2::1", false, "2001:db8:1:3::1", "new_user joined_after_ban", 30},
		"further away in IPv6":        {"new", 30 * day, 0, 5 * minute, "2001:db8:1:2::1", false, "2001:db8:9:3::1", "new_user joined_after_ban same_provider", 55},
		"on a VPN list":               {"new", 30 * day, 0, 5 * minute, "10.0.6.1", false, "10.0.6.6", "new_user joined_after_ban", 30},
		"only a scanner was banned":   {"new", 30 * day, 0, 5 * minute, "10.0.0.1", true, "10.0.9.9", "new_user", 5},
		"regular user":                {"new", 30 * day, 2 * day, 5 * minute, "10.0.0.1", false, "10.0.9.9", "", 0},
		"still learning":              {"new", 6 * day, 0, 5 * minute, "10.0.0.1", false, "10.0.9.9", "", 0},
		"nobody known":                {"new", 0, 0, 5 * minute, "10.0.0.1", false, "10.0.9.9", "", 0},
		"no client ID":                {"", 30 * day, 0, 5 * minute, "10.0.0.1", false, "10.0.9.9", "", 0},
	}
	providers, _, err := iplist.ParseProviders(strings.NewReader("10.0.0.0\t10.0.255.255\t1\tAL\tHome\n20.0.0.0\t20.0.0.255\t2\tAL\tOther\n2001:db8::\t2001:db8:ffff:ffff:ffff:ffff:ffff:ffff\t3\tAL\tSix\n"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			m := store.NewMemory()
			if c.known > 0 {
				_ = m.MarkSeen(ctx, "somebody", now.Add(-c.known))
			}
			if c.first > 0 {
				id, _ := identity.ParseClientID(c.id)
				_ = m.MarkSeen(ctx, id, now.Add(-c.first))
			}
			ban := store.Ban{IP: netip.MustParseAddr(c.banIP), Reason: "cheating", Created: now.Add(-c.ban), Names: []string{"Tom"}}
			if c.nameless {
				ban.Names = nil
			}
			_ = m.AddBan(ctx, ban)
			vpn := netip.MustParseAddr("10.0.6.6")
			n := Newcomer{Store: m, Provider: providers.Lookup, Listed: func(ip netip.Addr) bool { return ip == vpn }}
			sigs, err := n.Collect(ctx, event.Event{
				Time: now, IP: netip.MustParseAddr(c.ip), Identifiers: map[string]string{event.IDClientID: c.id},
			})
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			total := 0
			for _, s := range sigs {
				names = append(names, s.Name)
				total += s.Weight
			}
			if got := strings.Join(names, " "); got != c.want || total != c.weight {
				t.Fatalf("got %q %d, want %q %d", got, total, c.want, c.weight)
			}
		})
	}
}
