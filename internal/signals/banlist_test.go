package signals

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
)

type failingLookup struct{}

func (failingLookup) Ban(context.Context, netip.Addr) (store.Ban, error) {
	return store.Ban{}, errors.New("database down")
}

func TestBanList(t *testing.T) {
	ctx := context.Background()
	banned := netip.MustParseAddr("203.0.113.7")
	m := store.NewMemory()
	_ = m.AddBan(ctx, store.Ban{IP: banned, Reason: "cheating"})
	c := BanList{Bans: m}

	sigs, err := c.Collect(ctx, event.Event{IP: banned})
	if err != nil {
		t.Fatal(err)
	}
	if len(sigs) != 1 || sigs[0].Weight != BannedIPWeight || !strings.Contains(sigs[0].Reason, "cheating") {
		t.Fatalf("unexpected signals for banned IP: %+v", sigs)
	}

	sigs, err = c.Collect(ctx, event.Event{IP: netip.MustParseAddr("198.51.100.1")})
	if err != nil || len(sigs) != 0 {
		t.Fatalf("clean IP: want no signals, got %v %v", sigs, err)
	}
}

func TestBanListCustomWeight(t *testing.T) {
	ctx := context.Background()
	ip := netip.MustParseAddr("203.0.113.7")
	m := store.NewMemory()
	_ = m.AddBan(ctx, store.Ban{IP: ip})
	sigs, _ := BanList{Bans: m, Weight: 25}.Collect(ctx, event.Event{IP: ip})
	if len(sigs) != 1 || sigs[0].Weight != 25 {
		t.Fatalf("want weight 25, got %+v", sigs)
	}
}

func TestBanListError(t *testing.T) {
	_, err := BanList{Bans: failingLookup{}}.Collect(context.Background(), event.Event{})
	if err == nil {
		t.Fatal("expected the lookup error")
	}
}

func TestBanListNamesTheIPv6Network(t *testing.T) {
	ctx := context.Background()
	m := store.NewMemory()
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("2001:db8:1:2::1")})
	sigs, err := BanList{Bans: m}.Collect(ctx, event.Event{IP: netip.MustParseAddr("2001:db8:1:2::99")})
	if err != nil || len(sigs) != 1 || !strings.Contains(sigs[0].Reason, "2001:db8:1:2::99 is in the banned network 2001:db8:1:2::/64") {
		t.Fatalf("got %+v %v", sigs, err)
	}
}
