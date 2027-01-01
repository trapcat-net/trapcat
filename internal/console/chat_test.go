package console

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/trapcat-net/trapcat/internal/store"
)

func TestPanelInChat(t *testing.T) {
	f := newFixture(t, Options{})
	f.wantInGame(false, 0, "/tc 1", "not open")
	f.wantInGame(true, 0, "/tc", "1. Players online (5)\n2. Banned players who came back (0)\n3. Bans (0)\nType /tc NUMBER")
	f.wantInGame(false, 0, "/tc 4", "a number from 1 to 3")
	f.wantInGame(false, 0, "/tc back", "a number from 1 to 3")
	f.wantInGame(true, 0, "/tc 1", "2. Tom (player 1) - VPN")
	f.wantInGame(true, 0, "/tc 2", "--- Tom (player 1) ---\n1. Info\n2. Kick")
	f.wantInGame(true, 0, "/tc 1", "Provider: VPN Company")
	f.wantInGame(false, 0, "/tc 1", "Type /tc back")
	f.wantInGame(true, 0, "/tc back", "2. Kick")
	f.wantInGame(true, 0, "/tc 2", "or /tc back")
	f.wantInGame(true, 0, "/tc back", "2. Kick")
	f.wantInGame(true, 0, "/tc 5", "Ban Tom (player 1) forever?")
	f.wantInGame(true, 0, "/tc 7 warnings", "Banned Tom (player 1) forever. Reason: 7 warnings")
	if k := f.kicks(); len(k) != 1 || k[0].ID != 1 {
		t.Fatalf("got %+v", k)
	}
	f.wantInGame(true, 0, "/tc back", "Players online")
	f.wantInGame(true, 0, "/TC 3", "Tommy")
	f.wantInGame(true, 0, "/tc 2", "Kick Tommy")
	f.wantInGame(true, 0, "/tc -", "Kicked Tommy (player 2).")

	f.wantInGame(true, 0, "/tc", "3. Bans (1)")
	f.wantInGame(true, 0, "/tc 3", "1. Tom")
	f.wantInGame(true, 0, "/tc 1", "Type /tc ok to unban, or /tc back")
	f.wantInGame(false, 0, "/tc yes", "/tc ok")
	f.wantInGame(true, 0, "/tc ok", "Unbanned 198.51.100.20")
	if _, err := f.store.Ban(context.Background(), netip.MustParseAddr("198.51.100.20")); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}

	f.wantInGame(false, 3, "/tc", "You may not use this command.")
	f.want(false, "tc", "only in the game")
	// Another player with the same number does not get the open panel.
	f.wantInGame(true, 0, "/tc", "Players")
	f.Sync("game", f.session, []Player{{ID: 0, Serial: 2, Name: "New", IP: netip.MustParseAddr("192.0.2.50")}}, nil)
	if got, ok := f.RunInGame(context.Background(), f.session, 0, 2, true, "/tc 1"); ok || got != "The panel is not open. Type /tc first." {
		t.Fatalf("got %q", got)
	}
}
