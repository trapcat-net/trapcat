package store

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	ip1 = netip.MustParseAddr("203.0.113.7")
	ip2 = netip.MustParseAddr("2001:db8::1")
)

func newAt(now time.Time) *Memory {
	m := NewMemory()
	m.now = func() time.Time { return now }
	return m
}

func TestAddAndGetBan(t *testing.T) {
	m := newAt(t0)
	if err := m.AddBan(ctx, Ban{IP: ip1, Reason: "cheating"}); err != nil {
		t.Fatal(err)
	}
	b, err := m.Ban(ctx, ip1)
	if err != nil {
		t.Fatal(err)
	}
	if b.Reason != "cheating" || !b.Created.Equal(t0) {
		t.Fatalf("unexpected ban: %+v", b)
	}
	if _, err := m.Ban(ctx, ip2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown IP: want ErrNotFound, got %v", err)
	}
}

func TestMappedIPv4IsSameUser(t *testing.T) {
	m := newAt(t0)
	_ = m.AddBan(ctx, Ban{IP: ip1})
	mapped := netip.AddrFrom16(ip1.As16())
	if _, err := m.Ban(ctx, mapped); err != nil {
		t.Fatalf("IPv4-mapped address should match the ban: %v", err)
	}
}

func TestExpiredBan(t *testing.T) {
	m := newAt(t0)
	_ = m.AddBan(ctx, Ban{IP: ip1, Expires: t0.Add(time.Hour)})
	if _, err := m.Ban(ctx, ip1); err != nil {
		t.Fatalf("ban should be active before it expires: %v", err)
	}
	m.now = func() time.Time { return t0.Add(2 * time.Hour) }
	if _, err := m.Ban(ctx, ip1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired ban should not be found, got %v", err)
	}
	if bans, _ := m.Bans(ctx); len(bans) != 0 {
		t.Fatalf("expired ban should not be listed, got %v", bans)
	}
}

func TestRemoveBan(t *testing.T) {
	m := newAt(t0)
	_ = m.AddBan(ctx, Ban{IP: ip1})
	if err := m.RemoveBan(ctx, ip1); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveBan(ctx, ip1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second remove: want ErrNotFound, got %v", err)
	}
}

func TestBansSorted(t *testing.T) {
	m := newAt(t0)
	_ = m.AddBan(ctx, Ban{IP: ip2})
	_ = m.AddBan(ctx, Ban{IP: ip1})
	bans, err := m.Bans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(bans) != 2 || bans[0].IP != ip2 || bans[1].IP != ip1 {
		t.Fatalf("unexpected order: %v", bans)
	}
}

func TestConcurrentUse(t *testing.T) {
	m := NewMemory()
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ip := netip.AddrFrom4([4]byte{10, 0, 0, byte(i)})
			_ = m.AddBan(ctx, Ban{IP: ip})
			_, _ = m.Ban(ctx, ip)
			_, _ = m.Bans(ctx)
		}()
	}
	wg.Wait()
	if bans, _ := m.Bans(ctx); len(bans) != 50 {
		t.Fatalf("want 50 bans, got %d", len(bans))
	}
}
