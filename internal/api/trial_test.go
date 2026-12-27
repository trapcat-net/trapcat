package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/store"
)

// In trial mode nobody may be refused, also not from a copy of the ban list.
func TestTrialGivesNoListToRefuseWith(t *testing.T) {
	s, m := newServer(), store.NewMemory()
	s.Store, s.Trial = m, true
	_ = m.AddBan(context.Background(), store.Ban{IP: netip.MustParseAddr("203.0.113.7")})
	if got := postForm(s, "/v1/simple/bans", "token="+testToken).Body.String(); got != "trial 0\n" {
		t.Errorf("got %q, want an empty list", got)
	}
	if got := postForm(s, "/v1/simple/bans", "token="+testToken+"&version=trial").Body.String(); got != "same\n" {
		t.Errorf("got %q", got)
	}
	s.Trial = false
	if got := postForm(s, "/v1/simple/bans", "token="+testToken+"&version=trial").Body.String(); !strings.Contains(got, "203.0.113.7 0") {
		t.Errorf("got %q, want the list once trial mode ends", got)
	}
}

func TestServerBanCannotBeLiftedHere(t *testing.T) {
	s, m := newServer(), store.NewMemory()
	s.Store = m
	_ = m.SetServerBans(context.Background(), []store.Ban{{IP: netip.MustParseAddr("203.0.113.7"), By: "Admin1"}})
	req := httptest.NewRequest(http.MethodDelete, "/v1/bans/203.0.113.7", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "unban it there") {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestBannedBy(t *testing.T) {
	s, m := newServer(), store.NewMemory()
	s.Store = m
	if rec := postForm(s, "/v1/simple/ban", "token="+testToken+"&ip=203.0.113.7&banned_by=Admin1"); rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if b, err := m.Ban(context.Background(), netip.MustParseAddr("203.0.113.7")); err != nil || b.By != "Admin1" {
		t.Errorf("got %+v %v", b, err)
	}
}
