package agent

import (
	"compress/gzip"
	"log/slog"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/store"
)

func writeProviders(t *testing.T, path, table string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	_, _ = z.Write([]byte(table))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

// A banned user changes IP, name and client ID at once.
func TestCompletelyNewIdentityAfterBanIsFlagged(t *testing.T) {
	cfg := testConfig(t)
	cfg.Detection.ProvidersURL = config.DefaultProvidersURL
	writeProviders(t, cfg.Detection.ProvidersPath(), "203.0.113.0\t203.0.113.255\t64500\tAL\tHome Net\n")
	a, err := New(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	r := &recorder{}
	a.Enforcer, a.Notifier = r, r
	_ = a.Store.MarkSeen(ctx, "a regular", time.Now().Add(-30*24*time.Hour))
	_ = a.Store.AddBan(ctx, store.Ban{IP: banned, Names: []string{"Tom"}})

	evader := ev(netip.MustParseAddr("203.0.113.200"))
	evader.Identifiers = map[string]string{event.IDName: "Somebody Else", event.IDClientID: "fresh"}
	for range 2 { // reconnecting must not clear the suspicion
		if d, err := a.Handle(ctx, evader); err != nil || d.Action != score.Flag || d.Score != 55 {
			t.Fatalf("got %+v %v, want flag 55", d, err)
		}
	}
	regular := evader
	regular.Identifiers = map[string]string{event.IDClientID: "abc"}
	regular.Time = time.Now().Add(-48 * time.Hour)
	if _, err := a.Handle(ctx, regular); err != nil {
		t.Fatal(err)
	}
	regular.Time = time.Now()
	if d, _ := a.Handle(ctx, regular); d.Score != 0 {
		t.Fatalf("a regular on that provider: got %+v", d)
	}
}

func TestSeenUsersCanBeTurnedOff(t *testing.T) {
	a, _ := newTestAgent(t)
	a.KeepSeen = 0
	e := ev(clean)
	e.Identifiers = map[string]string{event.IDClientID: "a1b2c3"}
	_, _ = a.Handle(ctx, e)
	if _, err := a.Store.SeenSince(ctx); err == nil {
		t.Fatal("nobody should be remembered")
	}
}
