package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	cases := map[string]time.Duration{
		"":    0,
		"30m": 30 * time.Minute,
		"12h": 12 * time.Hour,
		"7d":  7 * 24 * time.Hour,
	}
	for in, want := range cases {
		if got, err := parseDuration(in); err != nil || got != want {
			t.Fatalf("parseDuration(%q) = %v %v, want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"x", "0d", "-1d", "-5h", "d", "200000d", "2500000h"} {
		if _, err := parseDuration(bad); err == nil {
			t.Fatalf("parseDuration(%q) should fail", bad)
		}
	}
}

func TestBan(t *testing.T) {
	cfg := testConfig(t)
	code, out, errOut := trapcat("ban", "203.0.113.7", "--reason", "cheating", "--config", cfg)
	if code != 0 || !strings.Contains(out, "banned 203.0.113.7, expires: never") {
		t.Fatalf("got %d %q %q", code, out, errOut)
	}
	code, out, _ = trapcat("ban", "--for", "7d", "--config", cfg, "2001:db8::1")
	if code != 0 || strings.Contains(out, "never") {
		t.Fatalf("timed ban: got %d %q", code, out)
	}
}

func TestBanErrors(t *testing.T) {
	cfg := testConfig(t)
	if code, _, _ := trapcat("ban", "--config", cfg); code != 2 {
		t.Fatalf("missing IP: exit %d, want 2", code)
	}
	if code, _, errOut := trapcat("ban", "not-an-ip", "--config", cfg); code != 1 || !strings.Contains(errOut, "not an IP") {
		t.Fatalf("bad IP: exit %d %q", code, errOut)
	}
	if code, _, _ := trapcat("ban", "203.0.113.7", "--for", "soon", "--config", cfg); code != 1 {
		t.Fatalf("bad duration: exit %d, want 1", code)
	}
}

func TestUnban(t *testing.T) {
	cfg := testConfig(t)
	trapcat("ban", "203.0.113.7", "--config", cfg)
	if code, out, _ := trapcat("unban", "203.0.113.7", "--config", cfg); code != 0 || out != "unbanned 203.0.113.7\n" {
		t.Fatalf("got %d %q", code, out)
	}
	code, _, errOut := trapcat("unban", "203.0.113.7", "--config", cfg)
	if code != 1 || !strings.Contains(errOut, "is not banned") {
		t.Fatalf("second unban: exit %d %q", code, errOut)
	}
}

func TestBansList(t *testing.T) {
	cfg := testConfig(t)
	if code, out, _ := trapcat("bans", "--config", cfg); code != 0 || out != "no active bans\n" {
		t.Fatalf("empty: got %d %q", code, out)
	}
	trapcat("ban", "203.0.113.7", "--reason", "cheating", "--config", cfg)
	trapcat("ban", "198.51.100.1", "--for", "1d", "--config", cfg)
	code, out, _ := trapcat("bans", "--config", cfg)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"IP", "203.0.113.7", "cheating", "198.51.100.1", "2 active ban(s)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

func TestIPv6BanCoversTheNetwork(t *testing.T) {
	cfg := testConfig(t, "  banned_ip_blocks: true\n")
	if _, out, _ := trapcat("ban", "2001:db8:1:2::1", "--config", cfg); !strings.Contains(out, "banned 2001:db8:1:2::/64") {
		t.Fatalf("ban: %q", out)
	}
	if _, out, _ := trapcat("explain", "2001:db8:1:2::99", "--config", cfg); !strings.Contains(out, "BLOCK") {
		t.Fatalf("explain: %q", out)
	}
	if code, out, errOut := trapcat("unban", "2001:db8:1:2::/64", "--config", cfg); code != 0 {
		t.Fatalf("unban: %q %q", out, errOut)
	}
	if _, out, _ := trapcat("explain", "2001:db8:1:2::99", "--config", cfg); !strings.Contains(out, "ALLOW") {
		t.Fatalf("explain after unban: %q", out)
	}
}

func TestShorterBanDoesNotReplaceALongerOne(t *testing.T) {
	cfg := testConfig(t)
	trapcat("ban", "203.0.113.7", "--config", cfg)
	if _, out, _ := trapcat("ban", "203.0.113.7", "--for", "1d", "--config", cfg); !strings.Contains(out, "expires: never") || !strings.Contains(out, "already banned for longer") {
		t.Fatalf("got %q", out)
	}
}

func TestUnbanNamesOtherBansOfTheUser(t *testing.T) {
	cfg := testConfig(t)
	trapcat("ban", "203.0.113.7", "--client-id", "a1b2c3", "--config", cfg)
	trapcat("ban", "198.51.100.1", "--client-id", "a1b2c3", "--config", cfg)
	if _, out, _ := trapcat("unban", "203.0.113.7", "--config", cfg); !strings.Contains(out, "still banned on: 198.51.100.1") {
		t.Fatalf("got %q", out)
	}
}

func TestTypoInConfigIsReported(t *testing.T) {
	cfg := testConfig(t, "  banned_ip_block: true\n")
	if code, _, errOut := trapcat("check-config", "--config", cfg); code != 0 || !strings.Contains(errOut, "banned_ip_block is not a setting") {
		t.Fatalf("got %d %q", code, errOut)
	}
}
