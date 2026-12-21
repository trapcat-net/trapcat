// Package notify tells admins about flagged and blocked connections.
package notify

import (
	"context"
	"errors"
	"log/slog"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
)

// Notifier sends a message about a decision to admins.
type Notifier interface {
	Notify(ctx context.Context, ev event.Event, d score.Decision) error
}

// New returns the notifiers enabled in cfg. Targets that are configured
// but not part of this build are skipped with a warning, so a missing
// notification channel never stops trapcat from protecting.
func New(cfg config.Notify, log *slog.Logger) Notifier {
	var ns Multi
	if cfg.DiscordWebhook != "" {
		log.Warn("notify: discord_webhook is set but Discord is not available in this build yet; skipping")
	}
	if len(ns) == 0 {
		return Nop{}
	}
	return ns
}

// Nop is a Notifier that does nothing.
type Nop struct{}

func (Nop) Notify(context.Context, event.Event, score.Decision) error { return nil }

// Multi sends every notification to all of its notifiers.
type Multi []Notifier

func (m Multi) Notify(ctx context.Context, ev event.Event, d score.Decision) error {
	var errs []error
	for _, n := range m {
		if err := n.Notify(ctx, ev, d); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
