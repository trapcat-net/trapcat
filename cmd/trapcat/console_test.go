package main

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/api"
	"github.com/trapcat-net/trapcat/internal/console"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestConsoleCommands(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	st, log := store.NewMemory(), slog.New(slog.DiscardHandler)
	srv := httptest.NewServer((&api.Server{Store: st, Token: token, Log: log, Console: console.New(st, log, console.Options{})}).Handler())
	defer srv.Close()
	cfg := testConfig(t, "api:\n  listen: "+strings.TrimPrefix(srv.URL, "http://")+"\n  token: "+token+"\n")

	if code, out, errOut := trapcat("tcban", "203.0.113.7", "bad", "words", "--config", cfg); code != 0 || !strings.Contains(out, "Banned 203.0.113.7 forever. Reason: bad words") {
		t.Fatalf("got %d %q %q", code, out, errOut)
	}
	if code, _, errOut := trapcat("tckick", "--config", cfg, "Two Words"); code != 1 || !strings.Contains(errOut, "No game server") {
		t.Fatalf("got %d %q", code, errOut)
	}
	if code, _, errOut := trapcat("tckick", "Tom", "--config", testConfig(t)); code != 1 || !strings.Contains(errOut, "the API is off") {
		t.Fatalf("got %d %q", code, errOut)
	}
}
