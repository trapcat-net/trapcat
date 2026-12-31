package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
)

// fakeJudge returns a fixed decision and remembers the events it saw.
type fakeJudge struct {
	d   score.Decision
	err error
	got []event.Event
}

func (f *fakeJudge) Handle(_ context.Context, ev event.Event) (score.Decision, error) {
	f.got = append(f.got, ev)
	return f.d, f.err
}

var (
	game = config.Service{Name: "game-server", Port: 40000, Protocol: "UDP"}
	web  = config.Service{Name: "website", Port: 443, Protocol: "tcp"}
)

func post(j Judge, body string, services ...config.Service) *httptest.ResponseRecorder {
	s := newServer()
	s.Judge, s.Services = j, services
	req := httptest.NewRequest(http.MethodPost, "/v1/connections", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestConnectionDecision(t *testing.T) {
	j := &fakeJudge{d: score.Decision{Score: 85, Action: score.Block, Signals: []signals.Signal{
		{Name: "banned_ip", Weight: 60, Reason: "banned"}, {Name: "vpn", Weight: 25, Reason: "VPN"},
	}}}
	rec := post(j, `{"ip":"::ffff:203.0.113.7","service":"game-server","identifiers":{"name":"Tom"}}`, web, game)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	var resp connectionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Action != "block" || resp.Score != 85 || len(resp.Signals) != 2 || resp.Signals[1].Name != "vpn" {
		t.Fatalf("got %+v", resp)
	}

	ev := j.got[0]
	if err := ev.Validate(); err != nil {
		t.Fatal(err)
	}
	if ev.IP.String() != "203.0.113.7" || ev.Port != 40000 || ev.Protocol != event.UDP || ev.Identifier(event.IDName) != "Tom" {
		t.Fatalf("got event %+v", ev)
	}
}

func TestAllowHasEmptySignalList(t *testing.T) {
	rec := post(&fakeJudge{}, `{"ip":"198.51.100.1"}`, game)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"action":"allow","score":0,"signals":[]}` {
		t.Fatalf("got %d %s", rec.Code, got)
	}
}

func TestBadRequests(t *testing.T) {
	many := map[string]string{}
	for i := range maxIdentifiers + 1 {
		many[strings.Repeat("k", i+1)] = "v"
	}
	manyJSON, _ := json.Marshal(many)
	cases := map[string]struct {
		body string
		want int
	}{
		"not json":          {`hello`, http.StatusBadRequest},
		"empty":             {``, http.StatusBadRequest},
		"trailing data":     {`{"ip":"1.1.1.1","service":"website"} {}`, http.StatusBadRequest},
		"unknown field":     {`{"ip":"1.1.1.1","service":"website","username":"x"}`, http.StatusBadRequest},
		"no ip":             {`{"service":"website"}`, http.StatusBadRequest},
		"ip with port":      {`{"ip":"1.1.1.1:5000","service":"website"}`, http.StatusBadRequest},
		"ip with zone":      {`{"ip":"fe80::1%eth0","service":"website"}`, http.StatusBadRequest},
		"unknown service":   {`{"ip":"1.1.1.1","service":"nope"}`, http.StatusBadRequest},
		"ambiguous service": {`{"ip":"1.1.1.1"}`, http.StatusBadRequest},
		"empty id name":     {`{"ip":"1.1.1.1","service":"website","identifiers":{"":"x"}}`, http.StatusBadRequest},
		"many ids":          {`{"ip":"1.1.1.1","service":"website","identifiers":` + string(manyJSON) + `}`, http.StatusBadRequest},
		"too large":         {`{"ip":"` + strings.Repeat("1", maxBody) + `"}`, http.StatusRequestEntityTooLarge},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			j := &fakeJudge{}
			rec := post(j, c.body, game, web)
			if rec.Code != c.want || !strings.Contains(rec.Body.String(), `"error"`) {
				t.Fatalf("got %d %s, want %d", rec.Code, rec.Body, c.want)
			}
			if len(j.got) != 0 {
				t.Fatal("a bad request must not reach the pipeline")
			}
		})
	}
}

// The user chooses the name, so a long one must not stop the check.
func TestLongNameIsChecked(t *testing.T) {
	j := &fakeJudge{}
	rec := post(j, `{"ip":"1.1.1.1","identifiers":{"name":"`+strings.Repeat("x", 5000)+`"}}`, game)
	if rec.Code != http.StatusOK || len(j.got) != 1 {
		t.Fatalf("got %d %s, events %d", rec.Code, rec.Body, len(j.got))
	}
}

func TestConnectionNeedsToken(t *testing.T) {
	j := &fakeJudge{}
	s := newServer()
	s.Judge, s.Services = j, []config.Service{game}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/connections", strings.NewReader(`{"ip":"1.1.1.1"}`)))
	if rec.Code != http.StatusUnauthorized || len(j.got) != 0 {
		t.Fatalf("got %d, events %d", rec.Code, len(j.got))
	}
}

func TestJudgeErrors(t *testing.T) {
	down := errors.New("secret detail")
	rec := post(&fakeJudge{err: down}, `{"ip":"1.1.1.1"}`, game)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	// Another failure must not hide a block decision from the caller.
	rec = post(&fakeJudge{d: score.Decision{Score: 90, Action: score.Block}, err: down}, `{"ip":"1.1.1.1"}`, game)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"action":"block"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}
