package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallLuaScript(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	if code, _, errOut := trapcat("setup", "--use", "game", "--config", config, "--data", dir); code != 0 {
		t.Fatal(errOut)
	}
	if code, _, errOut := trapcat("install-script", "--config", config, dir); code != 1 || !strings.Contains(errOut, "resources") {
		t.Fatalf("not a game server: exit %d %q", code, errOut)
	}
	if err := os.Mkdir(filepath.Join(dir, "resources"), 0o750); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := trapcat("install-script", "--config", config, dir)
	if code != 0 || !strings.Contains(out, "exec trapcat.cfg") {
		t.Fatalf("exit %d %q %q", code, out, errOut)
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "trapcat.cfg"))
	if err != nil || !strings.Contains(string(cfg), `set trapcat_service "game-server"`) || strings.Contains(string(cfg), `trapcat_token ""`) {
		t.Fatalf("got %s, %v", cfg, err)
	}
	for _, name := range []string{"fxmanifest.lua", "server.lua"} {
		if data, err := os.ReadFile(filepath.Join(dir, "resources", "trapcat", name)); err != nil || len(data) == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "trapcat.cfg"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := trapcat("install-script", "--config", config, dir); !strings.Contains(out, "kept:") {
		t.Errorf("settings are replaced: %q", out)
	}
}

func TestFirewallShow(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	run := func(want string, args ...string) {
		t.Helper()
		if code, out, errOut := trapcat(append(args, "--config", config)...); code != 0 || !strings.Contains(out, want) {
			t.Fatalf("%v: exit %d %q %q, want %q", args, code, out, errOut, want)
		}
	}
	run("", "setup", "--use", "app", "--data", dir)
	run("", "ban", "203.0.113.7", "--for", "7d")
	run("", "ban", "10.0.0.1")
	run("The firewall is off", "firewall", "--show")
	run("203.0.113.7  until ", "firewall", "--show")
	run("it is a local address", "firewall", "--show")
	if code, _, errOut := trapcat("firewall", "--config", config); code != 1 || !strings.Contains(errOut, "nothing to do") {
		t.Fatalf("exit %d %q", code, errOut)
	}
}
