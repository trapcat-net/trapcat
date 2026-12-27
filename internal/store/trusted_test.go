package store

import (
	"errors"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

func TestTrusted(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		add := func(tr Trusted) {
			t.Helper()
			tr.Created = t0
			if err := s.AddTrusted(ctx, tr); err != nil {
				t.Fatal(err)
			}
		}
		add(Trusted{ClientID: idA, IP: ip1, Name: "Tom", Note: "brother"})
		add(Trusted{IP: ip2, Name: "Anna"})

		for name, c := range map[string]struct {
			id   identity.ClientID
			ip   int
			name string
			want string
		}{
			"ID on another IP":           {idA, 2, "Other", "Tom"},
			"before the login":           {"", 1, "Tom", "Tom"},
			"another account, same IP":   {idB, 1, "Tom", ""},
			"IP alone":                   {"", 1, "", ""},
			"another name":               {"", 1, "tom", ""},
			"name on another IP":         {"", 2, "Tom", ""},
			"nothing known, after login": {idB, 2, "Anna", "Anna"},
		} {
			ip := ip1
			if c.ip == 2 {
				ip = ip2.Next() // another address of the same IPv6 network
			}
			got, err := s.FindTrusted(ctx, c.id, ip, c.name)
			if (c.want == "") != errors.Is(err, ErrNotFound) || got.Name != c.want {
				t.Errorf("%s: got %+v %v", name, got, err)
			}
		}

		// Once the client ID is known, the name and IP no longer count for others.
		anna, _ := s.FindTrusted(ctx, "", ip2, "Anna")
		if err := s.SetTrustedClientID(ctx, anna.ID, idB); err != nil {
			t.Fatal(err)
		}
		if err := s.SetTrustedClientID(ctx, anna.ID, idA); err != nil { // must not replace it
			t.Fatal(err)
		}
		if got, err := s.FindTrusted(ctx, idB, ip1, ""); err != nil || got.ID != anna.ID {
			t.Fatalf("got %+v %v", got, err)
		}

		add(Trusted{ClientID: idA, IP: ip1, Name: "Tom", Note: "again"}) // replaces the first
		all, err := s.TrustedUsers(ctx)
		if err != nil || len(all) != 2 || all[0].Note != "again" || !all[0].Created.Equal(t0) || all[0].IP != ip1 {
			t.Fatalf("got %+v %v", all, err)
		}
		if err := s.RemoveTrusted(ctx, anna.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.RemoveTrusted(ctx, anna.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestTrustNeedsMoreThanAnIP(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		for _, tr := range []Trusted{{}, {IP: ip1}, {Name: "Tom"}} {
			if err := s.AddTrusted(ctx, tr); !errors.Is(err, ErrNotIdentified) {
				t.Errorf("%+v: got %v", tr, err)
			}
		}
		if got, err := s.TrustedUsers(ctx); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %#v %v", got, err)
		}
	})
}

func TestBanEndsTrust(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		for _, tr := range []Trusted{{ClientID: idA}, {ClientID: idB, IP: ip1, Name: "Brother"}, {IP: ip1, Name: "Tom"}} {
			if err := s.AddTrusted(ctx, tr); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.AddBan(ctx, Ban{IP: ip1, Names: []string{"Tom"}, ClientIDs: []identity.ClientID{idA}}); err != nil {
			t.Fatal(err)
		}
		got, err := s.TrustedUsers(ctx)
		if err != nil || len(got) != 1 || got[0].Name != "Brother" {
			t.Fatalf("only the brother should stay trusted: %+v %v", got, err)
		}
	})
}

func TestAppealCodes(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		record := func(a Attempt, at time.Duration) string {
			t.Helper()
			a.IP, a.Last = ip1, t0.Add(at)
			code, err := s.RecordAttempt(ctx, a)
			if err != nil || cleanCode(code) != code || code == "" {
				t.Fatalf("got %q %v", code, err)
			}
			return code
		}
		tom := record(Attempt{Name: "Tom", Action: actionBlock}, 0)
		if again := record(Attempt{Name: "Tom", Action: actionBlock}, time.Minute); again != tom {
			t.Fatalf("the code changed from %s to %s", tom, again)
		}
		if anna := record(Attempt{Name: "Anna", Action: "flag"}, 0); anna == tom {
			t.Fatal("two users have the same code")
		}
		// The code still works after the entry got a client ID, or a new one.
		record(Attempt{Name: "Tom", ClientID: idA, Action: actionBlock}, 2*time.Minute)
		record(Attempt{Name: "Tom", ClientID: idB, Action: "flag"}, 3*time.Minute)
		typed := " " + string(tom[0]|0x20) + tom[1:3] + " " + tom[4:] + " "
		if a, err := s.AttemptByCode(ctx, typed); err != nil || a.Name != "Tom" || a.Code != tom {
			t.Fatalf("got %+v %v", a, err)
		}
		// A code that was shown must survive the check after a login.
		blocked := record(Attempt{Name: "Ben", ClientID: idA, Action: actionBlock}, 0)
		shown := record(Attempt{Name: "Ben", Action: actionBlock}, time.Minute)
		record(Attempt{Name: "Ben", ClientID: idA, Action: "flag"}, 2*time.Minute)
		for _, c := range []string{blocked, shown} {
			if _, err := s.AttemptByCode(ctx, c); err != nil {
				t.Fatalf("code %s: %v", c, err)
			}
		}
		for _, bad := range []string{"", "-", "222-222", "%", "K7M-4Q1", "K7M-4QXX"} {
			if _, err := s.AttemptByCode(ctx, bad); !errors.Is(err, ErrNotFound) {
				t.Errorf("%q: got %v", bad, err)
			}
		}
	})
}

func TestNewCodesDiffer(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		c := newCode()
		if cleanCode(c) != c {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 995 {
		t.Fatalf("only %d different codes of 1000", len(seen))
	}
}
