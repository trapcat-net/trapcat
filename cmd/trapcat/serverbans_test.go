package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/plugins/pawn"
)

func addToConfig(t *testing.T, cfg, text string) {
	t.Helper()
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, append(data, text...), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestServerBansCommand(t *testing.T) {
	cfg := testConfig(t)
	if code, _, errOut := trapcat("server-bans", "--config", cfg); code != 1 || !strings.Contains(errOut, "not set") {
		t.Fatalf("got %d %q", code, errOut)
	}
	file := filepath.Join(t.TempDir(), "x.ban")
	_ = os.WriteFile(file, []byte("203.0.113.7 [27/12/26 | 10:00:00] Tom - cheating\n203.0.113.* [27/12/26 | 10:00:00] A - x\n"), 0o600)
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(file, old, old)
	addToConfig(t, cfg, "server_bans: {file: '"+filepath.ToSlash(file)+"'}\n")
	code, out, errOut := trapcat("server-bans", "--config", cfg)
	if code != 0 || !strings.Contains(out, "1 active ban(s)") || !strings.Contains(out, "1 were skipped") || !strings.Contains(out, "Tom") {
		t.Fatalf("got %d %q %q", code, out, errOut)
	}
}

func TestInstallScript(t *testing.T) {
	cfg, dir := testConfig(t), t.TempDir()
	if code, _, errOut := trapcat("install-script", dir, "--config", cfg); code != 1 || !strings.Contains(errOut, "API is off") {
		t.Fatalf("got %d %q", code, errOut)
	}
	addToConfig(t, cfg, "api: {listen: '127.0.0.1:8787', token: 0123456789abcdef0123456789abcdef}\n")
	if code, _, errOut := trapcat("install-script", dir, "--config", cfg); code != 1 || !strings.Contains(errOut, "not the folder of a game server") {
		t.Fatalf("got %d %q", code, errOut)
	}
	if err := os.Mkdir(filepath.Join(dir, "filterscripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "config.json"), nil, 0o600)
	code, out, errOut := trapcat("install-script", dir, "--config", cfg)
	if code != 0 || !strings.Contains(out, "side_scripts") || strings.Contains(out, "server.cfg") || strings.Contains(out, "0123456789abcdef") {
		t.Fatalf("got %d %q %q", code, out, errOut)
	}
	ini := filepath.Join(dir, "scriptfiles", "trapcat.ini")
	if data, err := os.ReadFile(ini); err != nil || !strings.HasPrefix(string(data), "address = 127.0.0.1:8787\ntoken = 0123456789abcdef") {
		t.Fatalf("got %q %v", data, err)
	}
	_ = os.WriteFile(ini, []byte("mine"), 0o600)
	if code, out, _ := trapcat("install-script", dir, "--config", cfg); code != 0 || !strings.Contains(out, "kept:") {
		t.Fatalf("got %d %q", code, out)
	}
	if data, _ := os.ReadFile(ini); string(data) != "mine" {
		t.Error("existing settings must be kept")
	}
}

// The compiled script must be the right kind of file and have the functions
// that servers and gamemodes call.
func TestCompiledScript(t *testing.T) {
	s := pawn.Script
	if len(s) < 60 || int(binary.LittleEndian.Uint32(s)) != len(s) || binary.LittleEndian.Uint16(s[4:]) != 0xF1E0 {
		t.Fatal("not a compiled Pawn script")
	}
	for _, name := range []string{"OnFilterScriptInit", "OnPlayerConnect", "TrapcatLogin", "TrapcatBan", "Trapcat_OnAnswer", "HTTP", "CallRemoteFunction"} {
		if !strings.Contains(string(s), name+"\x00") {
			t.Errorf("%s is missing", name)
		}
	}
}
