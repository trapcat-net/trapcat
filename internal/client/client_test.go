package client

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/api"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

const token = "0123456789abcdef0123456789abcdef"

var ctx = context.Background()

// start serves the real API on an in-memory store.
func start(t *testing.T) (*Client, *store.Memory) {
	t.Helper()
	m := store.NewMemory()
	srv := httptest.NewServer((&api.Server{Store: m, Token: token, Log: slog.New(slog.DiscardHandler)}).Handler())
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

func TestBanFromAttempt(t *testing.T) {
	c, m := start(t)
	id, _ := identity.ParseClientID("a1b2c3")
	now := time.Now().UTC()
	_, _ = m.RecordAttempt(ctx, store.Attempt{
		IP: netip.MustParseAddr("203.0.113.7"), Name: "Tom", ClientID: id,
		Action: "flag", Score: 60, Reasons: []string{"VPN"}, Last: now,
	})
	got, err := c.Attempts(ctx, 10)
	if err != nil || len(got) != 1 || got[0].Name != "Tom" || !got[0].Last.Equal(now) || got[0].Reasons[0] != "VPN" {
		t.Fatalf("got %+v %v", got, err)
	}
	res, err := c.Ban(ctx, wire.BanRequest{AttemptID: got[0].ID, Reason: "evasion", DurationSeconds: 3600})
	if err != nil || res.IP != "203.0.113.7" || res.Expires == nil {
		t.Fatalf("got %+v %v", res, err)
	}
	if b, err := m.BanByClientID(ctx, id); err != nil || b.Names[0] != "Tom" || b.Reason != "evasion" {
		t.Fatalf("the ban should know the person: %+v %v", b, err)
	}
	all, err := c.Bans(ctx)
	bans := all.Bans
	if err != nil || len(bans) != 1 || bans[0].ClientIDs != 1 || bans[0].Expires == nil {
		t.Fatalf("got %+v %v", bans, err)
	}
	if err := c.Unban(ctx, "203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	if err := c.Unban(ctx, "203.0.113.7"); err == nil || !strings.Contains(err.Error(), "is not banned") {
		t.Fatalf("got %v", err)
	}
}

func TestIPv6Unban(t *testing.T) {
	c, m := start(t)
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("2001:db8::1")})
	if err := c.Unban(ctx, "2001:db8::1"); err != nil {
		t.Fatal(err)
	}
}

func TestErrors(t *testing.T) {
	c, _ := start(t)
	if _, err := c.Attempts(ctx, 5000); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("got %v", err)
	}
	c.token = "wrong"
	if _, err := c.Bans(ctx); err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Fatalf("got %v", err)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	c, _ = New(gone.URL, token)
	if _, err := c.Bans(ctx); err == nil || !strings.Contains(err.Error(), "cannot reach") {
		t.Fatalf("got %v", err)
	}

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	defer page.Close()
	c, _ = New(page.URL, token)
	if _, err := c.Bans(ctx); err == nil || !strings.Contains(err.Error(), "does not answer like trapcat") {
		t.Fatalf("got %v", err)
	}
}

func TestNew(t *testing.T) {
	cases := map[string]struct{ ok, exposed bool }{
		"127.0.0.1:8787":              {true, false},
		"localhost:8787":              {true, false},
		"[::1]:8787":                  {true, false},
		"https://trapcat.example.com": {true, false},
		"10.0.0.5:8787":               {true, true},
		"trapcat.example.com:8787":    {true, true},
		"":                            {false, false},
		"ftp://127.0.0.1":             {false, false},
	}
	for addr, want := range cases {
		c, err := New(addr, token)
		if (err == nil) != want.ok || (err == nil && c.Exposed() != want.exposed) {
			t.Errorf("New(%q) = %v, want %+v", addr, err, want)
		}
	}
	if _, err := New("127.0.0.1:8787", " "); err == nil {
		t.Error("an empty token should be refused")
	}
}
