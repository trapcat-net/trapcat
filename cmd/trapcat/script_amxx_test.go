package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallAMXXPlugin(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	if code, _, errOut := trapcat("setup", "--use", "game", "--config", config, "--data", dir); code != 0 {
		t.Fatal(errOut)
	}
	home := filepath.Join(dir, "game", "addons", "amxmodx")
	for _, d := range []string{"plugins", "configs"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"restart the game server", "kept:"} {
		if code, out, errOut := trapcat("install-script", "--config", config, dir); code != 0 || !strings.Contains(out, want) {
			t.Fatalf("exit %d %q %q, want %q", code, out, errOut, want)
		}
	}
	ini, err := os.ReadFile(filepath.Join(home, "configs", "trapcat.ini"))
	if err != nil || !strings.Contains(string(ini), "\nservice = game-server\n") || strings.Contains(string(ini), "\ntoken = \n") {
		t.Errorf("got %s, %v", ini, err)
	}
	for _, name := range []string{"plugins/trapcat.amxx", "configs/plugins-trapcat.ini"} {
		if data, err := os.ReadFile(filepath.Join(home, name)); err != nil || len(data) == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
