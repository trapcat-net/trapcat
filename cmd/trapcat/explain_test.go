package main

import (
	"strings"
	"testing"
)

func TestExplainCleanIP(t *testing.T) {
	code, out, errOut := trapcat("explain", "198.51.100.1", "--config", testConfig(t))
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"Score:", "0 / 100", "ALLOW", "none"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestExplainBannedIP(t *testing.T) {
	cfg := testConfig(t)
	trapcat("ban", "203.0.113.7", "--reason", "cheating", "--config", cfg)
	code, out, errOut := trapcat("explain", "203.0.113.7", "--service", "game-server", "--config", cfg)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"60 / 100", "FLAG", "+60", "banned_ip", "cheating", "game-server (udp/40000)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestExplainUnknownService(t *testing.T) {
	code, _, errOut := trapcat("explain", "203.0.113.7", "--service", "nope", "--config", testConfig(t))
	if code != 1 || !strings.Contains(errOut, `no service named "nope"`) {
		t.Fatalf("exit %d %q", code, errOut)
	}
}
