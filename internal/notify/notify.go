// Package notify tells admins about flagged and blocked connections.
package notify

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
)

// Notifier sends a message about a decision to admins.
type Notifier interface {
	Notify(ctx context.Context, ev event.Event, d score.Decision) error
}

// Runner is a Notifier that sends in the background. The agent runs it
// for as long as it protects.
type Runner interface {
	Run(ctx context.Context)
}

// New returns the notifiers enabled in cfg.
func New(cfg config.Notify, log *slog.Logger) Notifier {
	var ns Multi
	if cfg.DiscordWebhook != "" {
		ns = append(ns, NewDiscord(cfg.DiscordWebhook, log))
	}
	switch len(ns) {
	case 0:
		return Nop{}
	case 1:
		return ns[0]
	}
	return ns
}

// Nop is a Notifier that does nothing.
type Nop struct{}

func (Nop) Notify(context.Context, event.Event, score.Decision) error { return nil }

// Multi sends every notification to all of its notifiers.
type Multi []Notifier

// Run runs every notifier that sends in the background, until ctx is done.
func (m Multi) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, n := range m {
		if r, ok := n.(Runner); ok {
			wg.Go(func() { r.Run(ctx) })
		}
	}
	wg.Wait()
}

func (m Multi) Notify(ctx context.Context, ev event.Event, d score.Decision) error {
	var errs []error
	for _, n := range m {
		if err := n.Notify(ctx, ev, d); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
