package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestGate(t *testing.T) {
	j := &fakeJudge{}
	s := newServer()
	s.Judge, s.Services = j, []config.Service{web}
	ask := func(ip, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/gate", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Real-IP", ip)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	want := func(ip string, status, asked int) *httptest.ResponseRecorder {
		t.Helper()
		rec := ask(ip, testToken)
		if rec.Code != status || len(j.got) != asked {
			t.Fatalf("%s: got %d after %d questions, want %d after %d", ip, rec.Code, len(j.got), status, asked)
		}
		return rec
	}
	want("203.0.113.7", http.StatusNoContent, 1)
	want("203.0.113.7", http.StatusNoContent, 1) // the same visit
	want("203.0.113.8", http.StatusNoContent, 2)
	want("", http.StatusBadRequest, 2)
	want("203.0.113.7, 1.1.1.1", http.StatusBadRequest, 2)
	if rec := ask("203.0.113.7", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", rec.Code)
	}

	// A ban counts at once.
	j.d = score.Decision{Action: score.Block, Score: 85, Code: "K7M-4QX"}
	if err := s.Store.AddBan(t.Context(), store.Ban{IP: netip.MustParseAddr("203.0.113.7")}); err != nil {
		t.Fatal(err)
	}
	if rec := want("203.0.113.7", http.StatusForbidden, 3); rec.Header().Get("X-Trapcat-Code") != "K7M-4QX" || rec.Header().Get("X-Trapcat-Action") != "block" {
		t.Fatalf("got %v", rec.Header())
	}
	want("203.0.113.7", http.StatusForbidden, 3)

	// An error is not remembered.
	j.d, j.err = score.Decision{}, errors.New("secret detail")
	want("203.0.113.9", http.StatusInternalServerError, 4)
	j.err = nil
	want("203.0.113.9", http.StatusNoContent, 5)
}
