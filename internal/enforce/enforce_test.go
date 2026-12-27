package enforce

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
)

func TestNew(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	if e, err := New("none", log); err != nil || e.Name() != "log-only" {
		t.Fatalf("none: got %v, %v", e, err)
	}
	if _, err := New("nftables", log); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("nftables: want ErrNotAvailable, got %v", err)
	}
	if _, err := New("iptables", log); err == nil {
		t.Fatal("unknown firewall should fail")
	}
}

func TestLogOnlyLogs(t *testing.T) {
	var buf bytes.Buffer
	e := LogOnly{Log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	ev := event.Event{IP: netip.MustParseAddr("203.0.113.7"), Service: "web"}
	if err := e.Block(context.Background(), ev, score.Decision{Score: 90}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "firewall not changed") || !strings.Contains(out, "203.0.113.7") {
		t.Fatalf("unexpected log output: %s", out)
	}
}
