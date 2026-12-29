package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/config"
)

func TestSetup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if code, _, errOut := trapcat("setup", "--config", path); code != 2 || !strings.Contains(errOut, "--use game|app|server") {
		t.Fatalf("without --use: exit %d %q", code, errOut)
	}
	if code, _, errOut := trapcat("setup", "--use", "database", "--config", path, "--data", dir); code != 1 || !strings.Contains(errOut, "database") {
		t.Fatalf("an unknown use: exit %d %q", code, errOut)
	}
	code, out, errOut := trapcat("setup", "--use", "server", "--never-block", "203.0.113.5, 2001:db8::/48", "--config", path, "--data", dir)
	if code != 0 || !strings.Contains(out, "you decide whom to ban") {
		t.Fatalf("exit %d %q %q", code, out, errOut)
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.Use != "server" || cfg.Honeypot.Listen != "0.0.0.0:2222" {
		t.Fatalf("got %+v, %v", cfg, err)
	}
	if cfg.Actions.Firewall != firewallHere() || (firewallHere() != "none" && len(cfg.Actions.NeverBlocked()) != 2) || cfg.Honeypot.BlockHours != 0 {
		t.Fatalf("got %+v", cfg.Actions)
	}
	if strings.Contains(out, cfg.API.Token) {
		t.Error("the token is printed")
	}

	code, out, errOut = trapcat("setup", "--use", "app", "--port", "8443", "--config", path, "--data", dir)
	if code != 0 || !strings.Contains(out, "other settings in it were kept") || !strings.Contains(out, "--port had no effect") {
		t.Fatalf("exit %d %q %q", code, out, errOut)
	}
	again, err := config.Load(path)
	if err != nil || again.Use != "app" || again.API != cfg.API || again.Protect[0] != cfg.Protect[0] {
		t.Fatalf("got %+v, %v", again, err)
	}
}
