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
		"bad protocol":   "protect:\n  - {name: a, port: 40000, protocol: icmp}\n",
		"duplicate":      "protect:\n  - {name: a, port: 40000, protocol: udp}\n  - {name: b, port: 40000, protocol: udp}\n",
		"bad thresholds": "protect:\n  - {name: a, port: 40000, protocol: udp}\nscoring: {flag_above: 90, block_above: 80}\n",
		"bad firewall":   "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {firewall: iptables}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeFile(t, body)); err == nil {
				t.Fatalf("expected an error for %q", strings.TrimSpace(body))
			}
		})
	}
}

func TestDefaultListsApply(t *testing.T) {
	cfg, err := Load(writeFile(t, "protect:\n  - {name: a, port: 40000, protocol: udp}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Detection.Lists) != 3 || cfg.Detection.ListsDir == "" {
		t.Fatalf("default lists not applied: %+v", cfg.Detection)
	}
	for _, l := range cfg.Detection.Lists {
		if l.Weight >= cfg.Scoring.FlagAbove {
			t.Fatalf("list %s alone (weight %d) must stay below the flag threshold", l.Name, l.Weight)
		}
	}
}

func TestCustomListsReplaceDefaults(t *testing.T) {
	cfg, err := Load(writeFile(t, `protect:
  - {name: a, port: 40000, protocol: udp}
detection:
  vpn_check: true
  lists:
    - name: my-vpns
      weight: 90
      urls: [https://example.com/vpn.txt]
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Detection.Lists) != 1 || cfg.Detection.Lists[0].Name != "my-vpns" {
		t.Fatalf("custom lists should replace the defaults: %+v", cfg.Detection.Lists)
	}
	if got := cfg.Detection.Lists[0].Path("/data"); filepath.ToSlash(got) != "/data/my-vpns.txt" {
		t.Fatalf("Path = %q", got)
	}
}

func TestListValidation(t *testing.T) {
	base := "protect:\n  - {name: a, port: 40000, protocol: udp}\ndetection:\n  vpn_check: true\n  lists:\n"
	cases := map[string]string{
		"path in name": "    - {name: ../etc, weight: 10, urls: [https://example.com/a]}\n",
		"duplicate":    "    - {name: a, weight: 10, urls: [https://example.com/a]}\n    - {name: a, weight: 10, urls: [https://example.com/b]}\n",
		"weight":       "    - {name: a, weight: 500, urls: [https://example.com/a]}\n",
		"no urls":      "    - {name: a, weight: 10}\n",
		"plain http":   "    - {name: a, weight: 10, urls: [http://example.com/a]}\n",
	}
	for name, lists := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeFile(t, base+lists)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	off := "protect:\n  - {name: a, port: 40000, protocol: udp}\ndetection:\n  vpn_check: false\n  lists:\n" + cases["plain http"]
	if _, err := Load(writeFile(t, off)); err != nil {
		t.Fatalf("lists are not checked when vpn_check is off: %v", err)
	}
}
