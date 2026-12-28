package setup

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/config"
)

func TestCreate(t *testing.T) {
	for _, tc := range []struct {
		o       Options
		service config.Service
	}{
		{Options{Use: "game", Lists: true}, config.Service{Name: "game-server", Port: 40000, Protocol: "udp"}},
		{Options{Use: "app", Port: 8443, Trial: true}, config.Service{Name: "website", Port: 8443, Protocol: "tcp"}},
		{Options{Use: "server", DecoyPort: 2222, Lists: true}, config.Service{Name: "ssh", Port: 22, Protocol: "tcp"}},
		{Options{Use: "game", Protocol: "tcp"}, config.Service{Name: "game-server", Port: 40000, Protocol: "tcp"}},
	} {
		dir := filepath.Join(t.TempDir(), "it's a folder")
		tc.o.DataDir = filepath.Join(dir, "data")
		path := filepath.Join(dir, "config.yaml")
		if err := Create(path, tc.o); err != nil {
			t.Fatalf("%+v: %v", tc.o, err)
		}
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Use != tc.o.Use || cfg.Protect[0] != tc.service || cfg.Actions.Trial != tc.o.Trial || cfg.Detection.VPNCheck != tc.o.Lists ||
			cfg.Honeypot.Enabled() != (tc.o.DecoyPort != 0) || !cfg.API.Enabled() || len(cfg.Unknown) > 0 ||
			cfg.Storage.Path != filepath.Join(tc.o.DataDir, "trapcat.db") {
			t.Errorf("%+v became %+v", tc.o, cfg)
		}

		before, _ := os.ReadFile(path)
		if err := Create(path, tc.o); !errors.Is(err, os.ErrExist) {
			t.Errorf("a second setup: %v", err)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Error("a second setup changed the config")
		}
	}
}

func TestCreateRefuses(t *testing.T) {
	for _, o := range []Options{
		{Use: "database"},
		{Use: "app", Port: 70000},
		{Use: "app", Protocol: "icmp"},
		{Use: "app", DecoyPort: 443},
		{Use: "app", DecoyPort: -1},
	} {
		dir := t.TempDir()
		o.DataDir = dir
		path := filepath.Join(dir, "config.yaml")
		if err := Create(path, o); err == nil {
			t.Errorf("%+v was accepted", o)
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%+v left a file behind", o)
		}
	}
}

func TestFreePort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	used := ln.Addr().(*net.TCPAddr).Port
	if used > 65000 {
		t.Skip("no room above the port")
	}
	if got, err := freePort(used); err != nil || got == used {
		t.Errorf("got port %d, %v; %d is in use", got, err, used)
	}
}

func TestSetUse(t *testing.T) {
	for _, tc := range []struct{ old, want string }{
		{"# mine\nuse: game  # x\nprotect: []\n", "# mine\nuse: app\nprotect: []\n"},
		{"use: game\r\nprotect: []\r\n", "use: app\r\nprotect: []\r\n"},
		{"protect: []", "protect: []\n\nuse: app\n"},
		{"# use: game\nprotect: []\n", "# use: game\nprotect: []\n\nuse: app\n"},
	} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(tc.old), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := SetUse(path, "app"); err != nil {
			t.Errorf("%q: %v", tc.old, err)
		}
		if got, _ := os.ReadFile(path); string(got) != tc.want {
			t.Errorf("%q became %q", tc.old, got)
		}
		if err := SetUse(path, "database"); err == nil || !strings.Contains(err.Error(), "database") {
			t.Errorf("an unknown use: %v", err)
		}
	}
}
