package store

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/identity"
)

func TestServerBans(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, c *clock) {
		set := func(bans ...Ban) {
			t.Helper()
			if err := s.SetServerBans(ctx, bans); err != nil {
				t.Fatal(err)
			}
		}
		count := func(want int) []Ban {
			t.Helper()
			bans, err := s.Bans(ctx)
			if err != nil || len(bans) != want {
				t.Fatalf("got %d bans %+v %v, want %d", len(bans), bans, err, want)
			}
			return bans
		}
		tom := Ban{IP: ip1, Names: []string{"Tom"}, ClientIDs: []identity.ClientID{idA}, Reason: "cheating", By: "Admin1", Created: t0}
		eve := Ban{IP: ip1, Names: []string{"Eve"}, Reason: "older", Created: t0.Add(-time.Hour), Expires: t0.Add(time.Hour)}
		gone := Ban{IP: ip2, Names: []string{"Bob"}, Created: t0, Expires: t0.Add(-time.Minute)}
		set(tom, eve, gone)
		if b := count(1)[0]; !b.Server || b.Reason != "cheating" || b.By != "Admin1" || len(b.Names) != 2 || !b.Expires.IsZero() {
			t.Errorf("got %+v, want one ban with both names and the newest reason", b)
		}
		if names, err := s.BannedNames(ctx); err != nil || len(names) != 2 || names[1].By != "Admin1" || !names[1].Created.Equal(t0) {
			t.Errorf("got %+v %v", names, err)
		}
		c.set(t0.Add(2 * time.Hour))
		if names, _ := s.BannedNames(ctx); len(names) != 1 {
			t.Errorf("Eve's ban ended: %+v", names)
		}

		// Trapcat cannot lift it, and its own ban on the same IP is separate.
		if err := s.RemoveBan(ctx, ip1); !errors.Is(err, ErrServerBan) {
			t.Errorf("got %v, want ErrServerBan", err)
		}
		if err := s.AddBan(ctx, Ban{IP: ip1, Reason: "own", Names: []string{"Own"}}); err != nil {
			t.Fatal(err)
		}
		count(2)
		if b, err := s.Ban(ctx, ip1); err != nil || b.Server || b.Reason != "own" || len(b.Names) != 1 {
			t.Errorf("got %+v %v, want trapcat's own ban first", b, err)
		}

		rev, _ := s.Revision(ctx)
		set() // unbanned on the server
		if after, _ := s.Revision(ctx); after == rev {
			t.Error("the revision must change")
		}
		if b := count(1)[0]; b.Server {
			t.Errorf("got %+v, want only trapcat's own ban", b)
		}
		if _, err := s.BanByClientID(ctx, idA); !errors.Is(err, ErrNotFound) {
			t.Errorf("got %v, want ErrNotFound", err)
		}
		if err := s.RemoveBan(ctx, ip1); err != nil {
			t.Error(err)
		}

		// Again, and then with a change.
		set(tom)
		set(tom, Ban{IP: ip2, Created: t0})
		tom.Reason = "changed"
		set(tom, Ban{IP: ip2, Created: t0})
		if b := count(2); b[0].Reason != "changed" && b[1].Reason != "changed" {
			t.Errorf("got %+v", b)
		}
	})
}

// Another process, or the last run, may have left other bans.
func TestServerBansAfterARestart(t *testing.T) {
	path := t.TempDir() + "/trapcat.db"
	for _, ip := range []string{"203.0.113.1", "203.0.113.2"} {
		s, err := OpenSQLite(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetServerBans(ctx, []Ban{{IP: netip.MustParseAddr(ip), Created: t0}}); err != nil {
			t.Fatal(err)
		}
		if bans, err := s.Bans(ctx); err != nil || len(bans) != 1 || bans[0].IP.String() != ip {
			t.Errorf("got %+v %v, want only %s", bans, err, ip)
		}
		_ = s.Close()
	}
}

func TestAttemptKeepsTheReport(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		a := Attempt{IP: ip1, Name: "Tom_2", Action: "block", Last: t0, Back: &back.Report{Name: "Tom_2", Banned: []string{"Tom"}, BannedAt: t0}}
		if _, err := s.RecordAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
		got, err := s.Attempts(ctx, 1)
		if err != nil || got[0].Back == nil || got[0].Back.Title() != "BANNED PLAYER IS BACK: Tom_2 is Tom" || !got[0].Back.BannedAt.Equal(t0) {
			t.Fatalf("got %+v %v", got, err)
		}
		a.Back = nil // only the last try counts
		if _, err := s.RecordAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Attempts(ctx, 1); got[0].Back != nil {
			t.Errorf("got %+v", got[0].Back)
		}
	})
}
