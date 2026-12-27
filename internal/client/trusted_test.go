package client

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

func TestTrustFromCode(t *testing.T) {
	c, m := start(t)
	id, _ := identity.ParseClientID("a1b2c3")
	ip := netip.MustParseAddr("203.0.113.7")
	record := func(a store.Attempt) string {
		t.Helper()
		a.IP, a.Action, a.Last = ip, "block", time.Now()
		code, err := m.RecordAttempt(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	a, err := c.AttemptByCode(ctx, strings.ToLower(record(store.Attempt{Name: "Tom", ClientID: id})))
	if err != nil || a.Name != "Tom" {
		t.Fatalf("got %+v %v", a, err)
	}
	if err := c.Trust(ctx, wire.TrustRequest{AttemptID: a.ID, Note: "brother"}); err != nil {
		t.Fatal(err)
	}
	got, err := c.Trusted(ctx)
	if err != nil || len(got) != 1 || got[0].Name != "Tom" || !got[0].ClientID || got[0].Note != "brother" || got[0].IP != "203.0.113.7" {
		t.Fatalf("got %+v %v", got, err)
	}
	if err := c.Untrust(ctx, got[0].ID); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Trusted(ctx); err != nil || len(got) != 0 {
		t.Fatalf("got %+v %v", got, err)
	}

	// What must not work, with a reason that helps.
	if err := m.AddBan(ctx, store.Ban{IP: ip, ClientIDs: []identity.ClientID{id}}); err != nil {
		t.Fatal(err)
	}
	nameless, err := c.AttemptByCode(ctx, record(store.Attempt{}))
	if err != nil {
		t.Fatal(err)
	}
	_, unknown := c.AttemptByCode(ctx, "222-222")
	for want, err := range map[string]error{
		"lift the ban on 203.0.113.7": c.Trust(ctx, wire.TrustRequest{AttemptID: a.ID}),
		"too little is known":         c.Trust(ctx, wire.TrustRequest{AttemptID: nameless.ID}),
		"no longer known":             c.Trust(ctx, wire.TrustRequest{AttemptID: 999}),
		"cannot be combined":          c.Trust(ctx, wire.TrustRequest{AttemptID: a.ID, Name: "x"}),
		"plain text":                  c.Trust(ctx, wire.TrustRequest{ClientID: "x9", Note: "\x1b[2J"}),
		"empty":                       c.Trust(ctx, wire.TrustRequest{}),
		"is not trusted":              c.Untrust(ctx, 999),
		"no attempt with this code":   unknown,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if err := c.Trust(ctx, wire.TrustRequest{ClientID: "x9", Name: "Anna"}); err != nil {
		t.Fatal(err)
	}
}

// The admin window must keep working with an agent before Build 13.
func TestOlderAgent(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/attempts", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"attempts":[{"id":1,"name":"Somebody Else"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c, err := New(srv.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Trusted(ctx); err != nil || len(got) != 0 {
		t.Fatalf("got %+v %v", got, err)
	}
	if a, err := c.AttemptByCode(ctx, "K7M-4QX"); err == nil || !strings.Contains(err.Error(), "update") {
		t.Fatalf("got %+v %v", a, err)
	}
}
