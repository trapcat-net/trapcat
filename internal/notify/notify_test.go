package notify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
)

type recorder struct {
	calls int
	err   error
}

func (r *recorder) Notify(context.Context, event.Event, score.Decision) error {
	r.calls++
	return r.err
}

func TestNewWithoutTargets(t *testing.T) {
	if _, ok := New(config.Notify{}, slog.New(slog.DiscardHandler)).(Nop); !ok {
		t.Fatal("no targets should give Nop")
	}
}

func TestNewWarnsForUnavailableDiscord(t *testing.T) {
	var buf bytes.Buffer
	n := New(config.Notify{DiscordWebhook: "https://example.invalid/hook"}, slog.New(slog.NewTextHandler(&buf, nil)))
	if _, ok := n.(Nop); !ok {
		t.Fatal("unavailable target should fall back to Nop")
	}
	if !strings.Contains(buf.String(), "not available") {
		t.Fatalf("expected a warning, got %q", buf.String())
	}
}

func TestMulti(t *testing.T) {
	boom := errors.New("boom")
	a, b := &recorder{err: boom}, &recorder{}
	err := Multi{a, b}.Notify(context.Background(), event.Event{}, score.Decision{})
	if !errors.Is(err, boom) {
		t.Fatalf("want boom, got %v", err)
	}
	if a.calls != 1 || b.calls != 1 {
		t.Fatal("every notifier should be called even if one fails")
	}
}
