package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadExample(t *testing.T) {
	cfg, err := Load(filepath.Join("..", "..", "configs", "trapcat.example.yaml"))
	if err != nil {
		t.Fatalf("example config should load: %v", err)
	}
	if len(cfg.Protect) == 0 {
		t.Fatal("example config should protect at least one service")
	}
}

func TestDefaultsApply(t *testing.T) {
	p := writeFile(t, "protect:\n  - name: game-server\n    port: 40000\n    protocol: udp\n")
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Scoring.BlockAbove != 80 || cfg.Actions.Firewall != "none" {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
}

func TestValidateErrors(t *testing.T) {
	cases := map[string]string{
		"no services":    "protect: []\n",
		"bad port":       "protect:\n  - {name: a, port: 70000, protocol: udp}\n",
		"bad protocol":   "protect:\n  - {name: a, port: 7777, protocol: icmp}\n",
		"duplicate":      "protect:\n  - {name: a, port: 7777, protocol: udp}\n  - {name: b, port: 7777, protocol: udp}\n",
		"bad thresholds": "protect:\n  - {name: a, port: 7777, protocol: udp}\nscoring: {flag_above: 90, block_above: 80}\n",
		"bad firewall":   "protect:\n  - {name: a, port: 7777, protocol: udp}\nactions: {firewall: iptables}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeFile(t, body)); err == nil {
				t.Fatalf("expected an error for %q", strings.TrimSpace(body))
			}
		})
	}
}
