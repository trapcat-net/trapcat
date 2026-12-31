package store

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestAttempts(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		record := func(name, action string, at time.Duration) {
			t.Helper()
			if _, err := s.RecordAttempt(ctx, Attempt{
				IP: ip1, Service: "web", Name: name, ClientID: idA, Action: action, Score: 60,
				Reasons: []string{"because " + action}, Last: t0.Add(at),
			}); err != nil {
				t.Fatal(err)
			}
		}
		record("Tom", "flag", 0)
		record("Jerry", "flag", time.Minute)
		record("Tom", "block", time.Hour)

		got, err := s.Attempts(ctx, 10)
		if err != nil || len(got) != 2 {
			t.Fatalf("got %+v %v", got, err)
		}
		tom := got[0]
		if tom.Name != "Tom" || tom.Tries != 2 || tom.Action != "block" || tom.IP != ip1 || tom.ClientID != idA ||
			!tom.First.Equal(t0) || !tom.Last.Equal(t0.Add(time.Hour)) || !slices.Equal(tom.Reasons, []string{"because block"}) {
			t.Fatalf("got %+v", tom)
		}
		if one, err := s.Attempt(ctx, tom.ID); err != nil || one.Name != "Tom" {
			t.Fatalf("got %+v %v", one, err)
		}
		if _, err := s.Attempt(ctx, 999); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
		if got, _ := s.Attempts(ctx, 1); len(got) != 1 || got[0].Name != "Tom" {
			t.Fatalf("limit: got %+v", got)
		}

		if err := s.DeleteAttempts(ctx, t0.Add(time.Minute+1)); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Attempts(ctx, 10); len(got) != 1 || got[0].Name != "Tom" {
			t.Fatalf("after delete: got %+v", got)
		}
		if _, err := s.RecordAttempt(ctx, Attempt{}); err == nil {
			t.Fatal("an attempt without IP should be refused")
		}
	})
}

func TestNoAttemptsIsNotNil(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		if got, err := s.Attempts(ctx, 10); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %#v %v", got, err)
		}
	})
}

func TestOldestAttemptsAreDropped(t *testing.T) {
	m := NewMemory()
	s, err := OpenSQLite(ctx, t.TempDir()+"/trapcat.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	// Fill SQLite in one transaction; one attempt at a time is slow.
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range MaxAttempts {
		if _, err := tx.Exec(`INSERT INTO attempts (ip, service, name, client_id, action, score, reasons, first, last, tries)
			VALUES ('203.0.113.7', '', ?, '', 'flag', 60, '[]', ?, ?, 1)`, fmt.Sprint(i), i, i); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for i := range MaxAttempts {
		m.attempts = append(m.attempts, Attempt{IP: ip1, Name: fmt.Sprint(i), Last: time.Unix(0, int64(i))})
	}
	for name, st := range map[string]Store{"memory": m, "sqlite": s} {
		if _, err := st.RecordAttempt(ctx, Attempt{IP: ip1, Name: "new", Last: t0}); err != nil {
			t.Fatal(err)
		}
		got, err := st.Attempts(ctx, MaxAttempts+10)
		if err != nil || len(got) != MaxAttempts-dropAtOnce+1 || got[0].Name != "new" || got[len(got)-1].Name != "100" {
			t.Fatalf("%s: got %d attempts, %v", name, len(got), err)
		}
	}
}

// Somebody who tries thousands of names must not make Trapcat forget the
// appeal codes of others.
func TestFloodKeepsOthers(t *testing.T) {
	for name, flood := range map[string]func(i int) netip.Addr{
		"one IP": func(int) netip.Addr { return netip.MustParseAddr("198.51.100.1") },
		"one IPv6 network": func(i int) netip.Addr {
			return netip.MustParseAddr(fmt.Sprintf("2001:db8:1:2::%x", i+1))
		},
	} {
		ips := []netip.Addr{netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("203.0.113.8")}
		for i := range MaxAttempts {
			ips = append(ips, flood(i))
		}
		drop := crowded(ips, dropAtOnce)
		if len(drop) != dropAtOnce || drop[0] || drop[1] || !drop[2] || !drop[1+dropAtOnce] {
			t.Errorf("%s: dropped %v", name, drop)
		}
	}
	// Many networks with few attempts each: the oldest go.
	many := []netip.Addr{}
	for i := range 500 {
		many = append(many, netip.AddrFrom4([4]byte{203, 0, byte(i / 256), byte(i)}))
	}
	if drop := crowded(many, 3); len(drop) != 3 || !drop[0] || !drop[1] || !drop[2] {
		t.Errorf("dropped %v", drop)
	}
}
