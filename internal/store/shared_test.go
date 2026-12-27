package store

import (
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

// People who share an IP can be banned for different times. One must not
// be freed early or banned for longer because of the other.
func TestBansOnASharedIP(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, c *clock) {
		const day = 24 * time.Hour
		add := func(b Ban) {
			t.Helper()
			b.IP = ip1
			if err := s.AddBan(ctx, b); err != nil {
				t.Fatal(err)
			}
		}
		add(Ban{Names: []string{"Tom"}, ClientIDs: []identity.ClientID{idA}, Expires: t0.Add(day)})
		add(Ban{Names: []string{"Eve"}, ClientIDs: []identity.ClientID{"eve"}})
		add(Ban{Names: []string{"Bob"}, ClientIDs: []identity.ClientID{"bob"}, Reason: "last", Expires: t0.Add(2 * day)})

		if b, err := s.Ban(ctx, ip1); err != nil || !b.Expires.IsZero() || b.Reason != "last" || len(b.Names) != 3 {
			t.Fatalf("got %+v %v, want a ban forever with 3 names", b, err)
		}
		c.set(t0.Add(3 * day))
		if _, err := s.BanByClientID(ctx, idA); err == nil {
			t.Error("Tom's ban ended")
		}
		if _, err := s.BanByClientID(ctx, "eve"); err != nil {
			t.Errorf("Eve is banned forever: %v", err)
		}
		b, err := s.Ban(ctx, ip1)
		if err != nil || !slices.Equal(b.Names, []string{"Eve"}) || len(b.ClientIDs) != 1 {
			t.Errorf("got %+v %v, want only Eve", b, err)
		}
		if names, err := s.BannedNames(ctx); err != nil || len(names) != 1 || names[0].Name != "Eve" || !names[0].Expires.IsZero() {
			t.Errorf("got %+v %v, want only Eve", names, err)
		}

		// The same person again, for a shorter time.
		add(Ban{ClientIDs: []identity.ClientID{"eve"}, Expires: t0.Add(4 * day)})
		c.set(t0.Add(5 * day))
		if _, err := s.BanByClientID(ctx, "eve"); err != nil {
			t.Errorf("a shorter ban must not end a longer one: %v", err)
		}
	})
}

func TestMigrateKeepsTheEndOfIdentities(t *testing.T) {
	db := openRaw(t)
	if err := migrate(ctx, db, migrations[:5]); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if _, err := db.Exec(`INSERT INTO bans (ip, created, expires) VALUES ('203.0.113.7', 1, ?), ('203.0.113.8', 1, NULL);
		INSERT INTO ban_identities (ip, kind, value) VALUES ('203.0.113.7', 'client_id', 'a'), ('203.0.113.8', 'client_id', 'b')`,
		later.UnixNano()); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	s := &SQLite{db: db, reads: db, now: func() time.Time { return later.Add(time.Second) }}
	if _, err := s.BanByClientID(ctx, "a"); err == nil {
		t.Error("the ban of a has ended")
	}
	if _, err := s.BanByClientID(ctx, "b"); err != nil {
		t.Errorf("b is banned forever: %v", err)
	}
}

// A decision must not wait for whatever is being written.
func TestReadsDoNotWaitForWrites(t *testing.T) {
	s, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "trapcat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	_ = s.AddBan(ctx, Ban{IP: ip1})
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(bumpRevision); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := s.Ban(ctx, ip1); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("reading waits for the writer")
	}
}

func TestSameUser(t *testing.T) {
	bans := []Ban{
		{IP: ip1, ClientIDs: []identity.ClientID{"a", "b"}},
		{IP: ip2, ClientIDs: []identity.ClientID{"a", "b"}},
		{IP: netip.MustParseAddr("198.51.100.9"), ClientIDs: []identity.ClientID{"c"}},
	}
	got := SameUser(bans)
	if len(got) != 2 || !slices.Equal(got["203.0.113.7"], []string{"2001:db8::/64"}) {
		t.Fatalf("got %v", got)
	}
}

// A service asks when the user joins, and again after the login.
func TestAttemptAfterLoginIsTheSameVisit(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		record := func(id identity.ClientID, at time.Duration) {
			t.Helper()
			if _, err := s.RecordAttempt(ctx, Attempt{IP: ip1, Service: "g", Name: "Tom", ClientID: id, Action: "flag", Last: t0.Add(at)}); err != nil {
				t.Fatal(err)
			}
		}
		for visit := range 2 {
			at := time.Duration(visit) * time.Hour
			record("", at)
			record(idA, at+time.Minute)
			got, err := s.Attempts(ctx, 10)
			if err != nil || len(got) != 1 || got[0].ClientID != idA || got[0].Tries != visit+1 {
				t.Fatalf("visit %d: got %+v %v", visit+1, got, err)
			}
		}
		record("", 3*time.Hour)
		record(idA, 5*time.Hour) // much later: not the same visit
		if got, _ := s.Attempts(ctx, 10); len(got) != 2 {
			t.Fatalf("got %+v, want 2 attempts", got)
		}
	})
}
