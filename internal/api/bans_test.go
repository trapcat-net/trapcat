package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

func postBan(b Store, body, token string) *httptest.ResponseRecorder {
	s := newServer()
	s.Store = b
	req := httptest.NewRequest(http.MethodPost, "/v1/bans", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestBan(t *testing.T) {
	m := store.NewMemory()
	rec := postBan(m, `{"ip":"203.0.113.7","reason":"cheating","duration_seconds":3600,"identifiers":{"name":"Tom","client_id":"a1b2c3"}}`, testToken)
	var resp wire.BanResult
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s %v", rec.Code, rec.Body, err)
	}
	if resp.Expires == nil || time.Until(*resp.Expires) > time.Hour || time.Until(*resp.Expires) < 59*time.Minute || len(resp.Ignored) != 0 {
		t.Fatalf("got %s", rec.Body)
	}
	b, err := m.Ban(context.Background(), netip.MustParseAddr("203.0.113.7"))
	if err != nil || b.Reason != "cheating" || len(b.Names) != 1 || len(b.ClientIDs) != 1 || strings.Contains(string(b.ClientIDs[0]), "a1b2c3") {
		t.Fatalf("got %+v %v", b, err)
	}
}

func TestBanNeverShortens(t *testing.T) {
	m := store.NewMemory()
	postBan(m, `{"ip":"203.0.113.7"}`, testToken)
	rec := postBan(m, `{"ip":"203.0.113.7","duration_seconds":3600}`, testToken)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"expires":null`) {
		t.Fatalf("got %d %s, want the end of the longer ban", rec.Code, rec.Body)
	}
}

// A ban must not get lost because of a text that comes with it.
func TestBanCleansTexts(t *testing.T) {
	m := store.NewMemory()
	body, _ := json.Marshal(map[string]any{"ip": "203.0.113.7", "reason": "a\u001b[2J\nb" + strings.Repeat("x", 600),
		"banned_by": strings.Repeat("ë", 60), "identifiers": map[string]string{"name": strings.Repeat("n", 300)}})
	if rec := postBan(m, string(body), testToken); rec.Code != http.StatusCreated {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	b, err := m.Ban(context.Background(), netip.MustParseAddr("203.0.113.7"))
	if err != nil || len(b.Reason) != maxReason || !strings.HasPrefix(b.Reason, "a [2J b") || b.By != strings.Repeat("ë", 32) || len(b.Names) != 1 {
		t.Fatalf("got %+v %v", b, err)
	}
}

func TestBanSkipsUnusableIdentifiers(t *testing.T) {
	m := store.NewMemory()
	rec := postBan(m, `{"ip":"203.0.113.7","identifiers":{"name":"\n","client_id":"unknown"}}`, testToken)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "placeholder") || !strings.Contains(rec.Body.String(), `"expires":null`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	b, err := m.Ban(context.Background(), netip.MustParseAddr("203.0.113.7"))
	if err != nil || len(b.Names)+len(b.ClientIDs) != 0 {
		t.Fatalf("got %+v %v", b, err)
	}
}

type brokenBans struct{ *store.Memory }

func (brokenBans) AddBan(context.Context, store.Ban) error { return errors.New("secret detail") }

func TestBanErrors(t *testing.T) {
	cases := map[string]struct {
		body, token string
		bans        Store
		want        int
	}{
		"no token":        {`{"ip":"1.1.1.1"}`, "nope", store.NewMemory(), http.StatusUnauthorized},
		"no ip":           {`{"reason":"x"}`, testToken, store.NewMemory(), http.StatusBadRequest},
		"negative":        {`{"ip":"1.1.1.1","duration_seconds":-1}`, testToken, store.NewMemory(), http.StatusBadRequest},
		"too long":        {`{"ip":"1.1.1.1","duration_seconds":9223372036854775807}`, testToken, store.NewMemory(), http.StatusBadRequest},
		"unknown attempt": {`{"attempt_id":9}`, testToken, store.NewMemory(), http.StatusNotFound},
		"attempt and ip":  {`{"attempt_id":9,"ip":"1.1.1.1"}`, testToken, store.NewMemory(), http.StatusBadRequest},
		"store fails":     {`{"ip":"1.1.1.1"}`, testToken, brokenBans{}, http.StatusInternalServerError},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			rec := postBan(c.bans, c.body, c.token)
			if rec.Code != c.want || strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("got %d %s, want %d", rec.Code, rec.Body, c.want)
			}
		})
	}
}

func TestBansOnlySentWhenChanged(t *testing.T) {
	s := newServer()
	get := func(etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/bans", nil)
		req.Header.Set("Authorization", "Bearer "+testToken)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	ctx := context.Background()
	_ = s.Store.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("2001:db8:1:2::1")})
	first := get("")
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), `"range":"2001:db8:1:2::/64"`) {
		t.Fatalf("got %d %s", first.Code, first.Body)
	}
	etag := first.Header().Get("ETag")
	if rec := get(etag); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("unchanged: got %d %s", rec.Code, rec.Body)
	}
	_ = s.Store.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("203.0.113.7")})
	if rec := get(etag); rec.Code != http.StatusOK || rec.Header().Get("ETag") == etag {
		t.Fatalf("changed: got %d", rec.Code)
	}
}
