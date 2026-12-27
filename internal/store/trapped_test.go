package store

import (
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestTrapped(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, c *clock) {
		add := func(ip netip.Addr, expires time.Time) {
			t.Helper()
			if err := s.AddTrapped(ctx, Trapped{IP: ip, Last: c.now(), Expires: expires}); err != nil {
				t.Fatal(err)
			}
		}
		add(ip1, t0.Add(time.Hour))
		add(ip2, time.Time{})
		rev, _ := s.Revision(ctx)

		if got, err := s.Trapped(ctx, ip1); err != nil || got.IP != ip1 || !got.Last.Equal(t0) || !got.Expires.Equal(t0.Add(time.Hour)) {
			t.Fatalf("got %+v %v", got, err)
		}
		if _, err := s.Trapped(ctx, ip2.Next()); err != nil {
			t.Fatalf("another address of the same IPv6 network: %v", err)
		}
		// It is no ban, or services would kick the address from their copy.
		if bans, err := s.Bans(ctx); err != nil || len(bans) != 0 {
			t.Fatalf("got bans %+v %v", bans, err)
		}
		if _, err := s.Ban(ctx, ip1); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}

		c.set(t0.Add(time.Hour))
		if _, err := s.Trapped(ctx, ip1); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired: got %v", err)
		}
		if err := s.DeleteTrapped(ctx); err != nil {
			t.Fatal(err)
		}
		// Unbanning clears it, even if there is no ban.
		if err := s.RemoveBan(ctx, ip2); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Trapped(ctx, ip2); !errors.Is(err, ErrNotFound) {
			t.Fatalf("after unban: got %v", err)
		}
		if err := s.RemoveBan(ctx, ip2); !errors.Is(err, ErrNotFound) {
			t.Fatalf("nothing left to lift: got %v", err)
		}
		if now, _ := s.Revision(ctx); now == rev {
			t.Fatal("RemoveBan must change the revision")
		}
	})
}

func TestMigrateMovesHoneypotBans(t *testing.T) {
	db := openRaw(t)
	if err := migrate(ctx, db, migrations[:6]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO bans (ip, reason, created) VALUES
			('203.0.113.7', 'connected to the honeypot on port 2222', 5),
			('203.0.113.8', 'connected to the honeypot on port 2222', 5),
			('203.0.113.9', 'cheating', 5);
		INSERT INTO ban_identities (ip, kind, value) VALUES ('203.0.113.8', 'name', 'Tom')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	s := &SQLite{db: db, reads: db, now: time.Now}
	if bans, err := s.Bans(ctx); err != nil || len(bans) != 2 {
		t.Fatalf("got %+v %v, want the ban for cheating and the one with a name", bans, err)
	}
	if got, err := s.Trapped(ctx, ip1); err != nil || got.Last.UnixNano() != 5 {
		t.Fatalf("got %+v %v", got, err)
	}
}
