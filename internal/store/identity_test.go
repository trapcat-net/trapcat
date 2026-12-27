package store

import (
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

const (
	idA = identity.ClientID("hash-a")
	idB = identity.ClientID("hash-b")
)

func TestBanIdentities(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		if err := s.AddBan(ctx, Ban{IP: ip1, Reason: "cheating", Names: []string{"Tom"}, ClientIDs: []identity.ClientID{idA}}); err != nil {
			t.Fatal(err)
		}
		// Banning again adds to what is known instead of forgetting it.
		if err := s.AddBan(ctx, Ban{IP: ip1, Reason: "again", Names: []string{"Tom", "Jerry"}, ClientIDs: []identity.ClientID{idB}}); err != nil {
			t.Fatal(err)
		}
		_ = s.AddBan(ctx, Ban{IP: ip2})

		byIP, err := s.Ban(ctx, ip1)
		if err != nil {
			t.Fatal(err)
		}
		byID, err := s.BanByClientID(ctx, idA)
		if err != nil {
			t.Fatal(err)
		}
		bans, _ := s.Bans(ctx)
		for _, b := range []Ban{byIP, byID, bans[1]} {
			if b.IP != ip1 || b.Reason != "again" || !slices.Equal(b.Names, []string{"Jerry", "Tom"}) ||
				!slices.Equal(b.ClientIDs, []identity.ClientID{idA, idB}) {
				t.Fatalf("unexpected ban: %+v", b)
			}
		}
		if len(bans[0].Names)+len(bans[0].ClientIDs) != 0 {
			t.Fatalf("identities leaked to another ban: %+v", bans[0])
		}

		names, err := s.BannedNames(ctx)
		if err != nil || len(names) != 2 || names[1] != (BannedName{Name: "Tom", IP: ip1, Reason: "again", Created: names[1].Created}) || names[1].Created.IsZero() {
			t.Fatalf("got %+v %v", names, err)
		}
	})
}

func noIdentities(t *testing.T, s Store) {
	t.Helper()
	if _, err := s.BanByClientID(ctx, idA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if names, err := s.BannedNames(ctx); err != nil || names == nil || len(names) != 0 {
		t.Fatalf("want an empty list, got %#v %v", names, err)
	}
}

func TestUnbanForgetsIdentities(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		_ = s.AddBan(ctx, Ban{IP: ip1, Names: []string{"Tom"}, ClientIDs: []identity.ClientID{idA}})
		if err := s.RemoveBan(ctx, ip1); err != nil {
			t.Fatal(err)
		}
		noIdentities(t, s)
		_ = s.AddBan(ctx, Ban{IP: ip1})
		noIdentities(t, s)
	})
}

func TestExpiredBanForgetsIdentities(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, c *clock) {
		_ = s.AddBan(ctx, Ban{IP: ip1, Expires: t0.Add(time.Hour), Names: []string{"Tom"}, ClientIDs: []identity.ClientID{idA}})
		c.set(t0.Add(time.Hour))
		noIdentities(t, s)
		_ = s.AddBan(ctx, Ban{IP: ip1}) // must not bring Tom back
		noIdentities(t, s)
	})
}

func TestNewestBanWinsForClientID(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, c *clock) {
		_ = s.AddBan(ctx, Ban{IP: ip1, ClientIDs: []identity.ClientID{idA}})
		c.set(t0.Add(time.Minute))
		_ = s.AddBan(ctx, Ban{IP: ip2, ClientIDs: []identity.ClientID{idA}})
		if b, err := s.BanByClientID(ctx, idA); err != nil || b.IP != key(ip2) {
			t.Fatalf("got %+v %v", b, err)
		}
	})
}

// A database written by Build 4 must keep its bans.
func TestUpgradeFromSchema1(t *testing.T) {
	db := openRaw(t)
	if err := migrate(ctx, db, migrations[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO bans (ip, reason, created) VALUES ('203.0.113.7', 'old', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	s := &SQLite{db: db, reads: db, now: time.Now}
	if b, err := s.Ban(ctx, ip1); err != nil || b.Reason != "old" {
		t.Fatalf("got %+v %v", b, err)
	}
	if err := s.AddBan(ctx, Ban{IP: ip1, Names: []string{"Tom"}}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkBannedNames(b *testing.B) {
	s, err := OpenSQLite(ctx, filepath.Join(b.TempDir(), "trapcat.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	tx, err := s.db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	for i := range 10_000 {
		ip := netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}).String()
		_, _ = tx.Exec(`INSERT INTO bans (ip, created) VALUES (?, 1)`, ip)
		_, _ = tx.Exec(`INSERT INTO ban_identities VALUES (?, 'name', ?)`, ip, fmt.Sprintf("player%d", i))
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if n, err := s.BannedNames(ctx); err != nil || len(n) != 10_000 {
			b.Fatal(len(n), err)
		}
	}
}

func TestRevisionChangesWithBans(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		last := int64(-1)
		changed := func(what string, want bool) {
			t.Helper()
			rev, err := s.Revision(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if (rev != last) != want {
				t.Fatalf("%s: revision %d -> %d, want changed=%v", what, last, rev, want)
			}
			last = rev
		}
		changed("start", true)
		_ = s.AddBan(ctx, Ban{IP: ip1})
		changed("ban", true)
		_, _ = s.Bans(ctx)
		changed("read", false)
		_ = s.RemoveBan(ctx, ip1)
		changed("unban", true)
		_ = s.RemoveBan(ctx, ip1)
		changed("nothing to unban", false)
	})
}
