package main

import (
	"strings"
	"testing"
)

func TestBannedPersonOnNewIP(t *testing.T) {
	cfg := testConfig(t)
	if code, _, errOut := trapcat("ban", "203.0.113.7", "--name", "Tom", "--client-id", "a1b2c3", "--config", cfg); code != 0 {
		t.Fatal(errOut)
	}
	code, out, errOut := trapcat("explain", "198.51.100.1", "--client-id", "a1b2c3", "--config", cfg)
	if code != 0 || !strings.Contains(out, "BLOCK") || !strings.Contains(out, "banned_client_id") {
		t.Fatalf("client ID: %d %s %s", code, out, errOut)
	}
	_, out, _ = trapcat("explain", "198.51.100.1", "--name", "T0m_99", "--config", cfg)
	if !strings.Contains(out, "ALLOW") || !strings.Contains(out, "similar_name") {
		t.Fatalf("a similar name alone must be allowed:\n%s", out)
	}
	_, out, _ = trapcat("bans", "--config", cfg)
	if !strings.Contains(out, "Tom") || strings.Contains(out, "a1b2c3") {
		t.Fatalf("bans should show the name and not the client ID:\n%s", out)
	}
}

func TestBanRefusesPlaceholderID(t *testing.T) {
	cfg := testConfig(t)
	if code, _, errOut := trapcat("ban", "203.0.113.7", "--client-id", "unknown", "--config", cfg); code != 1 || !strings.Contains(errOut, "placeholder") {
		t.Fatalf("got %d %q", code, errOut)
	}
	if _, out, _ := trapcat("bans", "--config", cfg); !strings.Contains(out, "no active bans") {
		t.Fatalf("nothing should be banned:\n%s", out)
	}
}

func TestSafe(t *testing.T) {
	if got := safe("a\x1b[2J"); strings.Contains(got, "\x1b") {
		t.Fatalf("got %q", got)
	}
	if got := safe("José 🐾"); got != "José 🐾" {
		t.Fatalf("got %q", got)
	}
}
