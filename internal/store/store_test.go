package store

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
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

// clock is a settable time source shared by a store and its test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// implementations lists every Store, so each test runs against all of them.
var implementations = map[string]func(t *testing.T, c *clock) Store{
	"memory": func(_ *testing.T, c *clock) Store {
		m := NewMemory()
		m.now = c.now
		return m
	},
	"sqlite": func(t *testing.T, c *clock) Store {
		s, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "trapcat.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		s.now = c.now
		return s
	},
}

func forEach(t *testing.T, test func(t *testing.T, s Store, c *clock)) {
	for name, open := range implementations {
		t.Run(name, func(t *testing.T) {
			c := &clock{t: t0}
			test(t, open(t, c), c)
		})
	}
}

func TestAddAndGetBan(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		if err := s.AddBan(ctx, Ban{IP: ip1, Reason: "cheating"}); err != nil {
			t.Fatal(err)
		}
		b, err := s.Ban(ctx, ip1)
		if err != nil {
			t.Fatal(err)
		}
		if b.IP != ip1 || b.Reason != "cheating" || !b.Created.Equal(t0) || !b.Expires.IsZero() {
			t.Fatalf("unexpected ban: %+v", b)
		}
		if _, err := s.Ban(ctx, ip2); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unknown IP: want ErrNotFound, got %v", err)
		}
	})
}

func TestAddBanReplaces(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		_ = s.AddBan(ctx, Ban{IP: ip1, Reason: "first"})
		_ = s.AddBan(ctx, Ban{IP: ip1, Reason: "second"})
		b, err := s.Ban(ctx, ip1)
		if err != nil || b.Reason != "second" {
			t.Fatalf("want the newer ban, got %+v %v", b, err)
		}
		if bans, _ := s.Bans(ctx); len(bans) != 1 {
			t.Fatalf("replacing should not duplicate, got %d bans", len(bans))
		}
	})
}

func TestInvalidIPRejected(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		if err := s.AddBan(ctx, Ban{}); err == nil {
			t.Fatal("ban without IP should be rejected")
		}
	})
}

func TestMappedIPv4IsSameUser(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		mapped := netip.AddrFrom16(ip1.As16())
		_ = s.AddBan(ctx, Ban{IP: mapped})
		if _, err := s.Ban(ctx, ip1); err != nil {
			t.Fatalf("IPv4-mapped ban should match the plain IPv4 address: %v", err)
		}
		if err := s.RemoveBan(ctx, mapped); err != nil {
			t.Fatalf("remove by mapped address: %v", err)
		}
	})
}

func TestIPv6BanCoversTheNetwork(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		first, second := netip.MustParseAddr("2001:db8:1:2::1"), netip.MustParseAddr("2001:db8:1:2:9:9:9:9")
		_ = s.AddBan(ctx, Ban{IP: first, Names: []string{"Tom"}})
		b, err := s.Ban(ctx, second)
		if err != nil || b.Range() != "2001:db8:1:2::/64" || len(b.Names) != 1 {
			t.Fatalf("another address in the network: got %+v %v", b, err)
		}
		if _, err := s.Ban(ctx, netip.MustParseAddr("2001:db8:1:3::1")); !errors.Is(err, ErrNotFound) {
			t.Fatalf("the next network should not be banned, got %v", err)
		}
		_ = s.AddBan(ctx, Ban{IP: second})
		if bans, _ := s.Bans(ctx); len(bans) != 1 {
			t.Fatalf("one network is one ban, got %v", bans)
		}
		if err := s.RemoveBan(ctx, first); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Ban(ctx, second); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unbanned network: got %v", err)
		}
	})
}

func TestOutlasts(t *testing.T) {
	forever, long, short := Ban{}, Ban{Expires: t0.Add(2 * time.Hour)}, Ban{Expires: t0.Add(time.Hour)}
	for _, c := range []struct {
		a, b Ban
		want bool
	}{{forever, short, true}, {long, short, true}, {short, long, false}, {short, forever, false}, {forever, forever, false}, {short, short, false}} {
		if got := c.a.Outlasts(c.b); got != c.want {
			t.Errorf("%v outlasts %v = %v", c.a.Expires, c.b.Expires, got)
		}
	}
}

func TestExpiredBan(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, c *clock) {
		_ = s.AddBan(ctx, Ban{IP: ip1, Expires: t0.Add(time.Hour)})
		b, err := s.Ban(ctx, ip1)
		if err != nil {
			t.Fatalf("ban should be active before it expires: %v", err)
		}
		if !b.Expires.Equal(t0.Add(time.Hour)) {
			t.Fatalf("expires = %v, want %v", b.Expires, t0.Add(time.Hour))
		}
		c.set(t0.Add(2 * time.Hour))
		if _, err := s.Ban(ctx, ip1); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired ban should not be found, got %v", err)
		}
		if bans, _ := s.Bans(ctx); len(bans) != 0 {
			t.Fatalf("expired ban should not be listed, got %v", bans)
		}
	})
}

func TestRemoveBan(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		_ = s.AddBan(ctx, Ban{IP: ip1})
		if err := s.RemoveBan(ctx, ip1); err != nil {
			t.Fatal(err)
		}
		if err := s.RemoveBan(ctx, ip1); !errors.Is(err, ErrNotFound) {
			t.Fatalf("second remove: want ErrNotFound, got %v", err)
		}
	})
}

func TestBansSorted(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		_ = s.AddBan(ctx, Ban{IP: ip1})
		_ = s.AddBan(ctx, Ban{IP: ip2})
		bans, err := s.Bans(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(bans) != 2 || bans[0].IP != key(ip2) || bans[1].IP != ip1 {
			t.Fatalf("unexpected order: %v", bans)
		}
	})
}

func TestEmptyBansIsNotNil(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		bans, err := s.Bans(ctx)
		if err != nil || bans == nil || len(bans) != 0 {
			t.Fatalf("want empty non-nil list, got %#v %v", bans, err)
		}
	})
}

func TestConcurrentUse(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		var wg sync.WaitGroup
		errs := make(chan error, 50)
		for i := range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ip := netip.AddrFrom4([4]byte{10, 0, 0, byte(i)})
				if err := s.AddBan(ctx, Ban{IP: ip}); err != nil {
					errs <- fmt.Errorf("add %s: %w", ip, err)
					return
				}
				if _, err := s.Ban(ctx, ip); err != nil {
					errs <- fmt.Errorf("get %s: %w", ip, err)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		if bans, _ := s.Bans(ctx); len(bans) != 50 {
			t.Fatalf("want 50 bans, got %d", len(bans))
		}
	})
}
