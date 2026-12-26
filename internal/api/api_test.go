package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/store"
)

const testToken = "0123456789abcdef0123456789abcdef"

func newServer() *Server {
	return &Server{Store: store.NewMemory(), Token: testToken, Log: slog.New(slog.DiscardHandler)}
}

func TestHealthNeedsNoToken(t *testing.T) {
	rec := httptest.NewRecorder()
	newServer().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/health", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
}

type brokenStore struct{ *store.Memory }

func (brokenStore) Revision(context.Context) (int64, error) { return 0, errors.New("secret detail") }

func TestHealthFailsWithoutDatabase(t *testing.T) {
	s := newServer()
	s.Store = brokenStore{}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/health", nil))
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
}

func TestAuth(t *testing.T) {
	cases := map[string]struct {
		token, header string
		want          int
	}{
		"right token":      {testToken, "Bearer " + testToken, http.StatusNoContent},
		"lowercase scheme": {testToken, "bearer " + testToken, http.StatusNoContent},
		"no header":        {testToken, "", http.StatusUnauthorized},
		"wrong token":      {testToken, "Bearer nope", http.StatusUnauthorized},
		"token prefix":     {testToken, "Bearer " + testToken[:16], http.StatusUnauthorized},
		"wrong scheme":     {testToken, "Basic " + testToken, http.StatusUnauthorized},
		"no token set":     {"", "Bearer ", http.StatusUnauthorized},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newServer()
			s.Token = c.token
			h := s.auth(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			if c.header != "" {
				req.Header.Set("Authorization", c.header)
			}
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != c.want {
				t.Fatalf("got %d, want %d", rec.Code, c.want)
			}
		})
	}
}

func TestServeStopsWithContext(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- newServer().Serve(ctx, ln) }()

	resp, err := http.Get("http://" + ln.Addr().String() + "/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("got %d", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not stop")
	}
}
