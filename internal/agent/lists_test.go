package agent

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/store"
)

// listConfig returns a config with one "vpn" list stored in a temp dir.
func listConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := testConfig(t)
	cfg.Detection.ListsDir = t.TempDir()
	cfg.Detection.Lists = []config.List{{Name: "vpn", Weight: 25, URLs: []string{"https://example.com/vpn.txt"}}}
	return cfg
}

func writeList(t *testing.T, cfg config.Config, body string, mod time.Time) {
	t.Helper()
	p := cfg.Detection.Lists[0].Path(cfg.Detection.ListsDir)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestBannedUserOnVPNIsBlocked(t *testing.T) {
	cfg := listConfig(t)
	writeList(t, cfg, banned.String()+"\n", time.Now())
	a, err := New(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()

	d, _ := a.Evaluate(ctx, ev(banned))
	if d.Action != score.Allow || d.Score != 25 {
		t.Fatalf("VPN alone: got %s %d, want allow 25", d.Action, d.Score)
	}
	_ = a.Store.AddBan(ctx, store.Ban{IP: banned})
	d, _ = a.Evaluate(ctx, ev(banned))
	if d.Action != score.Block || d.Score != 85 {
		t.Fatalf("banned + VPN: got %s %d, want block 85", d.Action, d.Score)
	}
}

func TestMissingListWarnsAndStarts(t *testing.T) {
	cfg := listConfig(t)
	var buf bytes.Buffer
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(&buf, nil)))
	if err != nil {
		t.Fatalf("a missing list must not stop trapcat: %v", err)
	}
	defer func() { _ = a.Close() }()
	if !strings.Contains(buf.String(), "trapcat lists update") {
		t.Fatalf("expected a hint to download lists, got %q", buf.String())
	}
	if d, _ := a.Evaluate(ctx, ev(banned)); d.Score != 0 {
		t.Fatalf("empty list should add nothing, got %d", d.Score)
	}
}

func TestReloadPicksUpChangedList(t *testing.T) {
	cfg := listConfig(t)
	old := time.Now().Add(-time.Hour)
	writeList(t, cfg, "198.51.100.0/24\n", old)
	a, err := New(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if d, _ := a.Evaluate(ctx, ev(banned)); d.Score != 0 {
		t.Fatalf("before update: score %d, want 0", d.Score)
	}

	writeList(t, cfg, banned.String()+"\n", time.Now())
	a.ReloadLists()
	if d, _ := a.Evaluate(ctx, ev(banned)); d.Score != 25 {
		t.Fatalf("after update: score %d, want 25", d.Score)
	}
}

func TestBrokenListKeepsPreviousVersion(t *testing.T) {
	cfg := listConfig(t)
	writeList(t, cfg, banned.String()+"\n", time.Now().Add(-time.Hour))
	a, err := New(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()

	// Replace the file with a directory: loading it fails.
	p := cfg.Detection.Lists[0].Path(cfg.Detection.ListsDir)
	_ = os.Remove(p)
	if err := os.Mkdir(p, 0o750); err != nil {
		t.Fatal(err)
	}
	a.ReloadLists()
	if d, _ := a.Evaluate(ctx, ev(banned)); d.Score != 25 {
		t.Fatalf("a failed reload must keep the old list, score %d", d.Score)
	}
}

func TestListsOffWhenVPNCheckDisabled(t *testing.T) {
	cfg := listConfig(t)
	cfg.Detection.VPNCheck = false
	writeList(t, cfg, banned.String()+"\n", time.Now())
	a, err := New(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if len(a.lists) != 0 || len(a.Collectors) != 2 {
		t.Fatalf("lists should be off: %d lists, %d collectors", len(a.lists), len(a.Collectors))
	}
}
