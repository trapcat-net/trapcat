package main

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

func recordBlock(t *testing.T, cfgPath, name, account string) string {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	id, _ := identity.ParseClientID(account)
	code, err := s.RecordAttempt(ctx, store.Attempt{IP: netip.MustParseAddr("203.0.113.7"), Service: "a", Name: name, ClientID: id,
		Action: "block", Score: 85, Reasons: []string{"IP is on the vpn list"}, Last: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestAppealAndTrust(t *testing.T) {
	cfg := testConfig(t, "  banned_ip_blocks: true\n")
	run := func(wantCode int, want string, args ...string) {
		t.Helper()
		code, out, errOut := trapcat(append(args, "--config", cfg)...)
		if code != wantCode || !strings.Contains(out+errOut, want) {
			t.Fatalf("%v: got %d %q %q, want %d %q", args, code, out, errOut, wantCode, want)
		}
	}
	run(0, "no trusted users", "trusted")
	code := recordBlock(t, cfg, "Brother", "")
	run(0, "trapcat trust "+code, "appeal", strings.ToLower(code))
	run(0, "vpn list", "appeal", code)
	run(0, "recognized by this name on this IP", "trust", code, "--note", "Tom's brother")
	run(0, "Tom's brother", "trusted")
	run(0, "banned", "ban", "203.0.113.7")
	run(0, "ALLOW", "explain", "203.0.113.7", "--name", "Brother")
	run(0, "BLOCK", "explain", "203.0.113.7", "--name", "Tom")
	run(0, "no longer trusted", "untrust", "1")
	run(1, "no trusted user", "untrust", "1")
	run(0, "BLOCK", "explain", "203.0.113.7", "--name", "Brother")

	run(0, "trusted Anna", "trust", "--client-id", "7", "--name", "Anna")
	run(0, "ALLOW", "explain", "203.0.113.7", "--client-id", "7")

	// A banned user is not let in by trust, and the admin hears what to do.
	banned := recordBlock(t, cfg, "Tom", "66")
	run(0, "banned", "ban", "198.51.100.9", "--client-id", "66")
	run(0, "trapcat unban 198.51.100.9", "appeal", banned)
	run(1, "trapcat unban 198.51.100.9", "trust", banned)
	run(1, "trapcat unban 198.51.100.9", "trust", "--client-id", "66")

	run(1, "too little is known", "trust", recordBlock(t, cfg, "", ""))
	run(1, "no attempt has the code", "appeal", "222-222")
	run(1, "is not a number", "untrust", "Tom")
	run(2, "Usage", "trust")
	run(2, "Usage", "trust", code, "--name", "Tom")
	run(2, "Usage", "trust", code, "--client-id", "7")
}
