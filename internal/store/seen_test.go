package store

import (
	"errors"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

func TestSeen(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, _ *clock) {
		if _, err := s.SeenSince(ctx); !errors.Is(err, ErrNotFound) {
			t.Fatalf("empty: got %v", err)
		}
		day := 24 * time.Hour
		for _, m := range []struct {
			id identity.ClientID
			at time.Time
		}{{"regular", t0}, {"regular", t0.Add(time.Hour)}, {"gone", t0.Add(day)}, {"regular", t0.Add(3 * day)}} {
			if err := s.MarkSeen(ctx, m.id, m.at); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := s.FirstSeen(ctx, "regular"); err != nil || !got.Equal(t0) {
			t.Fatalf("first seen: %v %v", got, err)
		}
		if _, err := s.FirstSeen(ctx, "stranger"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("stranger: got %v", err)
		}
		if err := s.DeleteSeen(ctx, t0.Add(2*day)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FirstSeen(ctx, "gone"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("gone: got %v", err)
		}
		if got, err := s.SeenSince(ctx); err != nil || !got.Equal(t0) {
			t.Fatalf("a regular must be kept: %v %v", got, err)
		}
	})
}

func TestUserBansSince(t *testing.T) {
	forEach(t, func(t *testing.T, s Store, c *clock) {
		c.set(t0.Add(3 * time.Hour))
		_ = s.AddBan(ctx, Ban{IP: ip1, Created: t0, Names: []string{"old"}})
		_ = s.AddBan(ctx, Ban{IP: ip2, Created: t0.Add(2 * time.Hour), ClientIDs: []identity.ClientID{"x"}})
		_ = s.AddBan(ctx, Ban{IP: ip1.Next(), Created: t0.Add(2 * time.Hour), Reason: "scanner, nobody known"})
		got, err := s.UserBansSince(ctx, t0.Add(time.Hour))
		if err != nil || len(got) != 1 || got[0].IP != key(ip2) {
			t.Fatalf("got %+v %v", got, err)
		}
	})
}
