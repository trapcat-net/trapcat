package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/store"
)

func postForm(s *Server, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestSimpleConnection(t *testing.T) {
	j := &fakeJudge{d: score.Decision{Score: 85, Action: score.Block}}
	s := newServer()
	s.Judge, s.Services = j, []config.Service{game, web}
	// %EB is "ë" in the Windows code page.
	rec := postForm(s, "/v1/simple/connection", "token="+testToken+"&ip=203.0.113.7&service=game-server&name=T%EBm&client_id=7")
	if rec.Code != http.StatusOK || rec.Body.String() != "block 85\n" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
	ev := j.got[0]
	if ev.IP.String() != "203.0.113.7" || ev.Identifier(event.IDName) != "Tëm" || ev.Identifier(event.IDClientID) != "7" || ev.Service != "game-server" {
		t.Fatalf("got %+v", ev)
	}
}

func TestAppealCodeInAnswers(t *testing.T) {
	j := &fakeJudge{d: score.Decision{Score: 85, Action: score.Block, Code: "K7M-4QX"}}
	s := newServer()
	s.Judge, s.Services = j, []config.Service{game}
	if rec := postForm(s, "/v1/simple/connection", "token="+testToken+"&ip=203.0.113.7"); rec.Body.String() != "block 85 K7M-4QX\n" {
		t.Fatalf("got %q", rec.Body)
	}
	if rec := post(j, `{"ip":"203.0.113.7"}`, game); !strings.Contains(rec.Body.String(), `"code":"K7M-4QX"`) {
		t.Fatalf("got %s", rec.Body)
	}
}

func TestSimpleErrors(t *testing.T) {
	tok := "token=" + testToken
	cases := map[string]struct {
		path, body string
		want       int
	}{
		"no token":      {"/v1/simple/connection", "ip=1.1.1.1", http.StatusUnauthorized},
		"wrong token":   {"/v1/simple/ban", "token=nope&ip=1.1.1.1", http.StatusUnauthorized},
		"token in URL":  {"/v1/simple/connection?" + tok, "ip=1.1.1.1", http.StatusUnauthorized},
		"unknown field": {"/v1/simple/connection", tok + "&ip=1.1.1.1&nme=x", http.StatusBadRequest},
		"bad form":      {"/v1/simple/connection", tok + "&ip=%zz", http.StatusBadRequest},
		"no ip":         {"/v1/simple/connection", tok, http.StatusBadRequest},
		"too large":     {"/v1/simple/connection", tok + "&ip=" + strings.Repeat("1", maxBody), http.StatusRequestEntityTooLarge},
		"judge fails":   {"/v1/simple/connection", tok + "&ip=1.1.1.1", http.StatusInternalServerError},
		"bad duration":  {"/v1/simple/ban", tok + "&ip=1.1.1.1&duration_seconds=1d", http.StatusBadRequest},
		"negative time": {"/v1/simple/ban", tok + "&ip=1.1.1.1&duration_seconds=-1", http.StatusBadRequest},
		"bad offset":    {"/v1/simple/bans", tok + "&offset=-1", http.StatusBadRequest},
		"bad limit":     {"/v1/simple/bans", tok + "&limit=0", http.StatusBadRequest},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newServer()
			s.Judge, s.Services = &fakeJudge{err: errors.New("secret detail")}, []config.Service{game}
			rec := postForm(s, c.path, c.body)
			if rec.Code != c.want || !strings.HasPrefix(rec.Body.String(), "error: ") || strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("got %d %q, want %d", rec.Code, rec.Body, c.want)
			}
		})
	}
}

func TestSimpleBan(t *testing.T) {
	s := newServer()
	rec := postForm(s, "/v1/simple/ban", "token="+testToken+"&ip=203.0.113.7&name=Tom&client_id=7&reason=speed+hack%21&duration_seconds=3600")
	if rec.Code != http.StatusCreated || rec.Body.String() != "ok\n" {
		t.Fatalf("got %d %q", rec.Code, rec.Body)
	}
	b, err := s.Store.(*store.Memory).Ban(context.Background(), netip.MustParseAddr("203.0.113.7"))
	if err != nil || b.Reason != "speed hack!" || len(b.Names) != 1 || len(b.ClientIDs) != 1 || b.Expires.IsZero() {
		t.Fatalf("got %+v %v", b, err)
	}
}

func TestSimpleBanListPages(t *testing.T) {
	s, ctx, now := newServer(), context.Background(), time.Now()
	for i := range 5 {
		_ = s.Store.AddBan(ctx, store.Ban{
			IP: netip.MustParseAddr(fmt.Sprintf("203.0.113.%d", i)), Created: now.Add(time.Duration(i) * time.Minute),
		})
	}
	_ = s.Store.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("198.51.100.1"), Created: now.Add(-time.Hour), Expires: now.Add(time.Hour)})

	page := func(version string, offset int) (int, string, string, []string) {
		form := url.Values{"token": {testToken}, "version": {version}, "offset": {fmt.Sprint(offset)}, "limit": {"4"}}
		rec := postForm(s, "/v1/simple/bans", form.Encode())
		lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
		v, next, _ := strings.Cut(lines[0], " ")
		return rec.Code, v, next, lines[1:]
	}
	code, version, next, bans := page("", 0)
	if code != http.StatusOK || next != "4" || len(bans) != 4 || bans[0] != "203.0.113.4 0" {
		t.Fatalf("first page: got %d %q %q", code, next, bans)
	}
	_, v2, next, bans := page(version, 4)
	if v2 != version || next != "0" || len(bans) != 2 || bans[1] != fmt.Sprintf("198.51.100.1 %d", now.Add(time.Hour).Unix()) {
		t.Fatalf("last page: got %q %q", next, bans)
	}
	if _, v, _, _ := page(version, 0); v != "same" {
		t.Fatalf("unchanged list: got %q", v)
	}
	if code, _, next, bans := page(version, 99); code != http.StatusOK || next != "0" || len(bans) != 0 {
		t.Fatalf("past the end: got %d %q %q", code, next, bans)
	}
	_ = s.Store.RemoveBan(ctx, netip.MustParseAddr("203.0.113.0"))
	if code, _, _, _ := page(version, 4); code != http.StatusConflict {
		t.Fatalf("list changed between pages: got %d", code)
	}
	if _, v, _, _ := page(version, 0); v == "same" || v == version {
		t.Fatal("a changed list must get a new version")
	}
}
