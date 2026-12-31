package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/console"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/store"
)

func commandServer() *Server {
	s, st := newServer(), store.NewMemory()
	id, _ := identity.ParseClientID("1")
	s.Store, s.Services = st, []config.Service{game}
	s.Console = console.New(st, slog.New(slog.DiscardHandler), console.Options{Admins: []identity.ClientID{id}})
	return s
}

func form(s *Server, path string, fields ...string) (int, string) {
	v := url.Values{"token": {testToken}}
	for i := 0; i < len(fields); i += 2 {
		v.Set(fields[i], fields[i+1])
	}
	rec := postForm(s, path, v.Encode())
	return rec.Code, rec.Body.String()
}

func TestCommandsInTheGame(t *testing.T) {
	s := commandServer()
	code, session := form(s, "/v1/simple/sync")
	session = strings.TrimSpace(session)
	if code != http.StatusOK || session == "" {
		t.Fatalf("got %d %q", code, session)
	}
	// The name is in the Windows code page.
	players := "0\t1\t192.0.2.1\t1\tBoss\n1\t3\t192.0.2.7\t77\tT\xebm\n2\t1\tnonsense\t\tOdd\n9\n"
	if code, got := form(s, "/v1/simple/sync", "session", session, "players", players); code != http.StatusOK || got != session+"\n" {
		t.Fatalf("got %d %q", code, got)
	}
	run := func(player, serial, admin, command string) string {
		t.Helper()
		code, got := form(s, "/v1/simple/command", "session", session, "player", player, "serial", serial, "admin", admin, "command", command)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %q", command, code, got)
		}
		return got
	}
	if got := run("1", "3", "0", "/tckick Boss"); got != "You may not use this command.\n" {
		t.Fatalf("got %q", got)
	}
	if got := run("0", "1", "0", "/tcban 1 {FF0000}cheating"); got != "Banned T\xebm (player 1) forever. Reason: (FF0000)cheating\n" {
		t.Fatalf("got %q", got)
	}
	want := session + "\n1 3 You are banned forever. Reason: (FF0000)cheating\n"
	if _, got := form(s, "/v1/simple/sync", "session", session); got != want {
		t.Fatalf("got %q", got)
	}
	if _, got := form(s, "/v1/simple/sync", "session", session, "players", "1\n"); got != session+"\n" {
		t.Fatalf("still kicking somebody who left: %q", got)
	}
	if b, err := s.Store.Ban(context.Background(), netip.MustParseAddr("192.0.2.7")); err != nil || b.Names[0] != "Tëm" || b.By != "Boss" {
		t.Fatalf("got %+v %v", b, err)
	}
	for _, bad := range []string{"x\n", "1\t2\n", "-1\n"} {
		if code, _ := form(s, "/v1/simple/sync", "session", session, "players", bad); code != http.StatusBadRequest {
			t.Fatalf("%q: got %d", bad, code)
		}
	}
	if code, _ := form(s, "/v1/simple/command", "session", session, "command", "/tchelp"); code != http.StatusBadRequest {
		t.Fatalf("no player: got %d", code)
	}
}

func TestCommandFromATerminal(t *testing.T) {
	s := commandServer()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	c, err := client.New(srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if res, err := c.Command(ctx, "tchelp"); err != nil || !res.OK || !strings.Contains(res.Text, "tcplayers") {
		t.Fatalf("got %+v %v", res, err)
	}
	if res, err := c.Command(ctx, "tckick Tom"); err != nil || res.OK || !strings.Contains(res.Text, "No game server") {
		t.Fatalf("got %+v %v", res, err)
	}
	if _, err := c.Command(ctx, strings.Repeat("x", maxCommand+1)); err == nil {
		t.Fatal("a huge command was accepted")
	}
	if got, err := c.Players(ctx); err != nil || got.Connected {
		t.Fatalf("got %+v %v", got, err)
	}
	session, _ := s.Console.Sync(game.Name, "", nil, nil)
	s.Console.Sync(game.Name, session, []console.Player{{ID: 5, Serial: 1, Name: "Tom", IP: netip.MustParseAddr("192.0.2.7")}}, nil)
	if got, err := c.Players(ctx); err != nil || !got.Connected || len(got.Players) != 1 || got.Players[0].IP != "192.0.2.7" {
		t.Fatalf("got %+v %v", got, err)
	}
	wrong, _ := client.New(srv.URL, strings.Repeat("x", 32))
	if _, err := wrong.Command(ctx, "tchelp"); err == nil {
		t.Fatal("a wrong token was accepted")
	}
	old := httptest.NewServer(newServer().Handler())
	defer old.Close()
	c, _ = client.New(old.URL, testToken)
	if got, err := c.Players(ctx); err != nil || got.Connected {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := c.Command(ctx, "tchelp"); err == nil || !strings.Contains(err.Error(), "Build 15") {
		t.Fatalf("got %v", err)
	}
}

func TestCooldownInAnswers(t *testing.T) {
	j := &fakeJudge{d: score.Decision{Score: 100, Action: score.Block, Wait: 239500 * time.Millisecond}}
	s := newServer()
	s.Judge, s.Services = j, []config.Service{game}
	if _, got := form(s, "/v1/simple/connection", "ip", "203.0.113.7"); got != "block 100 wait 240\n" {
		t.Fatalf("got %q", got)
	}
	if rec := post(j, `{"ip":"203.0.113.7"}`, game); !strings.Contains(rec.Body.String(), `"wait_seconds":240`) {
		t.Fatalf("got %s", rec.Body)
	}
}

func TestForGame(t *testing.T) {
	long := forGame(strings.Repeat("word ", 60) + "\nПривет")
	for l := range strings.Lines(long) {
		if len(l) > chatLine+1 {
			t.Fatalf("line of %d: %q", len(l), l)
		}
	}
	if !strings.HasSuffix(long, "\n??????") {
		t.Fatalf("got %q", long)
	}
	if n := len(forGame(strings.Repeat("x", 5000))); n > chatMessage {
		t.Fatalf("answer of %d bytes", n)
	}
}

func TestPanel(t *testing.T) {
	s := commandServer()
	_, session := form(s, "/v1/simple/sync")
	session = strings.TrimSpace(session)
	form(s, "/v1/simple/sync", "session", session, "players", "0\t1\t192.0.2.1\t1\tBoss\n1\t3\t192.0.2.7\t77\tT\xebm\n")
	panel := func(player, serial, dialog, button, row, input string) string {
		t.Helper()
		code, got := form(s, "/v1/simple/panel", "session", session, "player", player, "serial", serial, "admin", "0",
			"dialog", dialog, "button", button, "row", row, "input", input)
		if code != http.StatusOK {
			t.Fatalf("got %d %q", code, got)
		}
		return got
	}
	for _, step := range []struct{ dialog, button, row, input, want string }{
		{"0", "0", "0", "", "1 2\nTrapcat\nSelect\nClose\nPlayers online (2)\nBanned players who came back (0)\nBans (0)\n"},
		{"1", "1", "0", "Players online (2)", "2 2\nPlayers online (2)\nSelect\nBack\nBoss (player 0)\nT\xebm (player 1)\n"},
		{"2", "1", "1", "T\xebm (player 1)", "3 2\nT\xebm (player 1)\nSelect\nBack\nInfo\nKick\nCooldown\nBan for some time\nBan forever\n"},
		{"3", "1", "1", "Kick", "4 1\nT\xebm (player 1)\nKick\nBack\nKick T\xebm (player 1)? They can join again at once.\nReason, or leave it empty:\n"},
		{"4", "1", "-1", "{FF0000}spam", "5 0\nT\xebm (player 1)\nBack\nClose\nKicked T\xebm (player 1). Reason: (FF0000)spam\n"},
		{"5", "0", "-1", "", "0 0\n\n"},
		{"5", "0", "-1", "", "0 0\nThe panel is too old. Open it again.\n"},
	} {
		if got := panel("0", "1", step.dialog, step.button, step.row, step.input); strings.TrimRight(got, "\n") != strings.TrimRight(step.want, "\n") {
			t.Fatalf("got %q\nwant %q", got, step.want)
		}
	}
	if got := panel("1", "3", "0", "0", "0", ""); got != "0 0\nYou may not use this command.\n" {
		t.Fatalf("got %q", got)
	}
	if code, _ := form(s, "/v1/simple/panel", "session", session, "player", "0", "serial", "1"); code != http.StatusBadRequest {
		t.Fatalf("got %d", code)
	}
	if code, _ := form(s, "/v1/simple/panel", "player", "0", "serial", "1", "dialog", "0", "button", "0", "row", "0", "input", strings.Repeat("x", maxCommand+1)); code != http.StatusBadRequest {
		t.Fatalf("got %d", code)
	}
}

// FuzzSimple sends odd forms to every address of the simple API. Nothing
// that a player or a script sends may crash it or fail inside.
func FuzzSimple(f *testing.F) {
	f.Add("1\t1\t192.0.2.1\t1\tTom\n2", "/tcban 1 7d x", "Tom\t\x00\xff", 5, 1)
	f.Add("", "tctban \"", "\u202e", -1, 0)
	f.Fuzz(func(t *testing.T, players, command, text string, a, b int) {
		s := commandServer()
		s.Judge = &fakeJudge{}
		_, session := form(s, "/v1/simple/sync")
		session = strings.TrimSpace(session)
		form(s, "/v1/simple/sync", "session", session, "players", "1\t1\t192.0.2.1\t1\tBoss")
		n, m := fmt.Sprint(a), fmt.Sprint(b)
		for _, c := range [][]string{
			{"sync", "session", session, "players", players, "utf8", m},
			{"command", "session", session, "player", "1", "serial", "1", "admin", "1", "command", command, "utf8", m},
			{"panel", "session", session, "player", "1", "serial", "1", "admin", "1", "dialog", n, "button", "1", "row", m, "input", text},
			{"connection", "ip", "192.0.2.1", "name", text, "client_id", command},
			{"ban", "ip", "192.0.2.1", "name", text, "reason", command, "banned_by", text, "duration_seconds", n},
			{"bans", "offset", n, "limit", m},
		} {
			if code, got := form(s, "/v1/simple/"+c[0], c[1:]...); code >= 500 {
				t.Fatalf("%q: %d %q", c, code, got)
			}
		}
	})
}
