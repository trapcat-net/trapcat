package signals

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

func visitor(name, clientID string) event.Event {
	return event.Event{
		Time: time.Now(), IP: netip.MustParseAddr("198.51.100.1"),
		Identifiers: map[string]string{event.IDName: name, event.IDClientID: clientID},
	}
}

func bannedTom(t *testing.T) *store.Memory {
	t.Helper()
	id, err := identity.ParseClientID("a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	m := store.NewMemory()
	if err := m.AddBan(context.Background(), store.Ban{
		IP: netip.MustParseAddr("203.0.113.7"), Reason: "cheating",
		Names: []string{"Tom", "Tomcat"}, ClientIDs: []identity.ClientID{id},
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestIdentity(t *testing.T) {
	cases := []struct {
		name, id string
		similar  bool
		want     string // signal names
		weight   int
	}{
		{"Jerry", "zzz999", true, "", 0},
		{"", "", true, "", 0},
		{"", "unknown", true, "", 0},
		{"Jerry", "a1b2c3", true, "banned_client_id", 90},
		{"TOM", "", true, "banned_name", 35},
		{"TOM", "", false, "banned_name", 35},
		{"T0m_99", "", true, "similar_name", 25},
		{"T0m_99", "", false, "", 0},
		{"tom", "a1b2c3", true, "banned_client_id banned_name", 125},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s/%s/%v", c.name, c.id, c.similar), func(t *testing.T) {
			sigs, err := NewIdentity(bannedTom(t), c.similar).Collect(context.Background(), visitor(c.name, c.id))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			total := 0
			for _, s := range sigs {
				names = append(names, s.Name)
				total += s.Weight
				if !strings.Contains(s.Reason, "ban on 203.0.113.7 (cheating)") {
					t.Errorf("reason should name the ban: %q", s.Reason)
				}
				if strings.Contains(s.Reason, "a1b2c3") {
					t.Errorf("reason should not reveal the client ID: %q", s.Reason)
				}
			}
			if got := strings.Join(names, " "); got != c.want || total != c.weight {
				t.Fatalf("got %q %d, want %q %d", got, total, c.want, c.weight)
			}
		})
	}
}

func TestIdentitySeesNewBansAndUnbans(t *testing.T) {
	ctx := context.Background()
	m := store.NewMemory()
	c := NewIdentity(m, true)
	ip := netip.MustParseAddr("203.0.113.7")
	check := func(want int) {
		t.Helper()
		if sigs, err := c.Collect(ctx, visitor("Tom", "")); err != nil || len(sigs) != want {
			t.Fatalf("got %v %v, want %d signals", sigs, err, want)
		}
	}
	check(0)
	_ = m.AddBan(ctx, store.Ban{IP: ip, Names: []string{"Tom"}})
	check(1)
	_ = m.RemoveBan(ctx, ip)
	check(0)
}

func TestIdentityIgnoresNamesThatExpireWhileCached(t *testing.T) {
	m := store.NewMemory()
	now := time.Now()
	_ = m.AddBan(context.Background(), store.Ban{IP: netip.MustParseAddr("203.0.113.7"), Names: []string{"Tom"}, Expires: now.Add(time.Hour)})
	c := NewIdentity(m, true)
	ev := visitor("Tom", "")
	if sigs, _ := c.Collect(context.Background(), ev); len(sigs) != 1 {
		t.Fatalf("got %v", sigs)
	}
	ev.Time = now.Add(time.Hour)
	if sigs, _ := c.Collect(context.Background(), ev); len(sigs) != 0 {
		t.Fatalf("expired: got %v", sigs)
	}
}

type brokenNames struct{ *store.Memory }

func (brokenNames) Revision(context.Context) (int64, error) { return 0, errors.New("database down") }

func TestIdentityKeepsClientIDMatchWhenNamesFail(t *testing.T) {
	c := NewIdentity(brokenNames{bannedTom(t)}, true)
	sigs, err := CollectAll(context.Background(), []Collector{c}, visitor("Tom", "a1b2c3"))
	if err == nil || len(sigs) != 1 || sigs[0].Name != "banned_client_id" {
		t.Fatalf("got %v %v", sigs, err)
	}
}

func BenchmarkIdentity10kNames(b *testing.B) {
	m := store.NewMemory()
	for i := range 10_000 {
		ip := netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)})
		_ = m.AddBan(context.Background(), store.Ban{IP: ip, Names: []string{fmt.Sprintf("nightpaw%c%c%d", 'a'+i%26, 'a'+i/26%26, i)}})
	}
	c := NewIdentity(m, true)
	ev := visitor("daybreaker", "")
	for b.Loop() {
		if _, err := c.Collect(context.Background(), ev); err != nil {
			b.Fatal(err)
		}
	}
}
