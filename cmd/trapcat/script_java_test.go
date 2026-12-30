package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/trapcat-net/trapcat/internal/config"
)

func TestInstallJavaPlugin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if code, _, errOut := trapcat("setup", "--use", "game", "--config", path, "--data", dir); code != 0 {
		t.Fatal(errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := trapcat("install-script", "--config", path, dir); code != 1 || !strings.Contains(errOut, "no plugins folder") {
		t.Fatalf("a server without plugins: exit %d %q", code, errOut)
	}
	if err := os.Mkdir(filepath.Join(dir, "plugins"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"restart the game server", "kept:"} { // the second time it is an update
		if code, out, errOut := trapcat("install-script", "--config", path, dir); code != 0 || !strings.Contains(out, want) {
			t.Fatalf("exit %d %q %q, want %q", code, out, errOut, want)
		}
	}
	if jar, err := os.ReadFile(filepath.Join(dir, "plugins", "trapcat.jar")); err != nil || !strings.HasPrefix(string(jar), "PK") {
		t.Errorf("no plugin: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "plugins", "*.new")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "plugins", "Trapcat", "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Address, Token, Service, Message string }
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if addr, _ := cfg.API.LocalAddr(); got.Address != addr || got.Token != cfg.API.Token || got.Token == "" || got.Service != "game-server" || got.Message == "" {
		t.Errorf("got %+v", got)
	}
}
