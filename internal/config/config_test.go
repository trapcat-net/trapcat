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
		"no services":        "protect: []\n",
		"bad port":           "protect:\n  - {name: a, port: 70000, protocol: udp}\n",
		"bad protocol":       "protect:\n  - {name: a, port: 40000, protocol: icmp}\n",
		"duplicate":          "protect:\n  - {name: a, port: 40000, protocol: udp}\n  - {name: b, port: 40000, protocol: udp}\n",
		"bad thresholds":     "protect:\n  - {name: a, port: 40000, protocol: udp}\nscoring: {flag_above: 90, block_above: 80}\n",
		"bad honeypot addr":  "protect:\n  - {name: a, port: 40000, protocol: udp}\nhoneypot: {listen: nope}\n",
		"bad honeypot days":  "protect:\n  - {name: a, port: 40000, protocol: udp}\nhoneypot: {listen: '0.0.0.0:2222', ban_days: 9999}\n",
		"discord not https":  "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {notify: {discord_webhook: 'http://discord.com/api/webhooks/1/secret'}}\n",
		"discord other host": "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {notify: {discord_webhook: 'https://evil.example/api/webhooks/1/secret'}}\n",
		"bad retention":      "protect:\n  - {name: a, port: 40000, protocol: udp}\nstorage: {keep_attempts_days: -1}\n",
		"bad never_block":    "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {never_block: [home]}\n",
		"block_hours alone":  "protect:\n  - {name: a, port: 40000, protocol: udp}\nhoneypot: {listen: '0.0.0.0:2222', block_hours: 24}\n",
		"block too long":     "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {firewall: nftables}\nhoneypot: {listen: '0.0.0.0:2222', block_hours: 200}\n",
		"bad firewall":       "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {firewall: iptables}\n",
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

func TestAPIValidation(t *testing.T) {
	base := "protect:\n  - {name: a, port: 40000, protocol: udp}\n"
	token := strings.Repeat("x", MinTokenLength)
	cases := map[string]struct {
		api string
		ok  bool
	}{
		"off by default": {"", true},
		"valid":          {"api: {listen: '127.0.0.1:8787', token: " + token + "}\n", true},
		"valid ipv6":     {"api: {listen: '[::1]:8787', token: " + token + "}\n", true},
		"no token":       {"api: {listen: '127.0.0.1:8787'}\n", false},
		"short token":    {"api: {listen: '127.0.0.1:8787', token: hunter2}\n", false},
		"no address":     {"api: {listen: ':8787', token: " + token + "}\n", false},
		"no port":        {"api: {listen: '127.0.0.1', token: " + token + "}\n", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeFile(t, base+c.api))
			if (err == nil) != c.ok {
				t.Fatalf("got error %v, want ok=%v", err, c.ok)
			}
			if err != nil && strings.Contains(err.Error(), "hunter2") {
				t.Fatal("the error must not contain the token")
			}
		})
	}
}

func TestDiscordWebhook(t *testing.T) {
	ok := "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {notify: {discord_webhook: 'https://discord.com/api/webhooks/123/abc'}}\n"
	if _, err := Load(writeFile(t, ok)); err != nil {
		t.Fatalf("valid webhook refused: %v", err)
	}
	bad := "protect:\n  - {name: a, port: 40000, protocol: udp}\nactions: {notify: {discord_webhook: 'https://evil.example/api/webhooks/1/topsecret'}}\n"
	_, err := Load(writeFile(t, bad))
	if err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("want an error without the token, got %v", err)
	}
}

func TestBannedIPBlocksNeedsAReachableThreshold(t *testing.T) {
	cfg := "protect:\n  - {name: a, port: 40000, protocol: udp}\ndetection: {banned_ip_blocks: true}\n"
	if _, err := Load(writeFile(t, cfg)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(writeFile(t, cfg+"scoring: {block_above: 100}\n")); err == nil {
		t.Fatal("block_above 100 never blocks, so this should be refused")
	}
}

func TestLocalAddr(t *testing.T) {
	for listen, want := range map[string]string{"127.0.0.1:1": "127.0.0.1:1", "0.0.0.0:1": "127.0.0.1:1", "[::]:1": "[::1]:1"} {
		if got, err := (API{Listen: listen}).LocalAddr(); err != nil || got != want {
			t.Errorf("%s: got %s %v, want %s", listen, got, err, want)
		}
	}
}

func TestNewUserSettings(t *testing.T) {
	base := "protect:\n  - {name: a, port: 40000, protocol: udp}\n"
	cases := map[string]bool{
		"":                               true,
		"storage: {keep_seen_days: 0}\n": true,
		"storage: {keep_seen_days: 7}\n": false,
		"detection: {providers_url: 'http://plain.example/x.gz'}\n": false,
		"detection: {providers_url: ''}\n":                          true,
		"detection: {tcp_fingerprint: true}\n":                      true, // removed setting in an old config
	}
	for extra, ok := range cases {
		if _, err := Load(writeFile(t, base+extra)); (err == nil) != ok {
			t.Errorf("%q: got %v, want ok=%v", extra, err, ok)
		}
	}
}

func TestServerBans(t *testing.T) {
	base := "protect:\n  - {name: a, port: 40000, protocol: udp}\nserver_bans:\n"
	mysql := "  mysql: {user: trapcat, database: game, query: "
	for extra, want := range map[string]string{
		"  every_seconds: 0\n":                                           "", // nothing to read, so off
		"  file: ./x.ban\n":                                              "",
		mysql + "'\n select ip from bans'}\n":                            "",
		mysql + "'DELETE FROM bans'}\n":                                  "must be a SELECT",
		mysql + "''}\n":                                                  "must be a SELECT",
		"  mysql: {user: trapcat, query: SELECT 1}\n":                    "user and database",
		"  file: x\n" + mysql + "'SELECT 1'}\n":                          "not both",
		"  file: x\n  every_seconds: 0\n":                                "every_seconds",
		"  mysql: {address: x, user: a, database: b, query: SELECT 1}\n": "host:port",
	} {
		_, err := Load(writeFile(t, base+extra))
		if (err == nil) != (want == "") || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: got %v, want %q", extra, err, want)
		}
	}
}

func TestCommandAdmins(t *testing.T) {
	base := "protect: [{name: g, port: 40000, protocol: udp}]\n"
	cfg, err := Load(writeFile(t, base+"commands: {admins: [77, \"78\"]}\n"))
	if err != nil || len(cfg.Commands.AdminIDs()) != 2 || cfg.Commands.Admins[0] != "77" {
		t.Fatalf("got %+v %v", cfg.Commands, err)
	}
	if _, err := Load(writeFile(t, base+"commands: {admins: [0]}\n")); err == nil {
		t.Fatal("0 is what a player without an account has")
	}
}

func TestUnknownSettings(t *testing.T) {
	base := "protect:\n  - {name: a, port: 40000, protocol: udp}\n"
	cfg, err := Load(writeFile(t, base+"detection:\n  banned_ip_block: true\n  tcp_fingerprint: true\nscorring:\n  flag_above: 1\n"))
	if err != nil || len(cfg.Unknown) != 2 || cfg.Unknown[0] != "line 4: banned_ip_block" || cfg.Unknown[1] != "line 6: scorring" {
		t.Fatalf("got %q %v", cfg.Unknown, err)
	}
	if cfg, err := Load(filepath.Join("..", "..", "configs", "trapcat.example.yaml")); err != nil || len(cfg.Unknown) != 0 {
		t.Fatalf("example: got %q %v", cfg.Unknown, err)
	}
}
