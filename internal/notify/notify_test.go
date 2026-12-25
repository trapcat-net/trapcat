package notify

import (
	"context"
	"errors"
	"log/slog"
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

func TestNewWithDiscord(t *testing.T) {
	n := New(config.Notify{DiscordWebhook: "https://discord.com/api/webhooks/1/x"}, slog.New(slog.DiscardHandler))
	if _, ok := n.(*Discord); !ok {
		t.Fatalf("want *Discord, got %T", n)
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
