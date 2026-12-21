// Package enforce carries out block decisions, for example in the firewall.
package enforce

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
)

// ErrNotAvailable is returned for an enforcer that exists in the config
// but is not part of this build yet.
var ErrNotAvailable = errors.New("not available in this build")

// Enforcer blocks connections that trapcat decided to block.
type Enforcer interface {
	Name() string
	Block(ctx context.Context, ev event.Event, d score.Decision) error
}

// New returns the enforcer for the config value actions.firewall.
func New(firewall string, log *slog.Logger) (Enforcer, error) {
	switch firewall {
	case "none":
		return LogOnly{Log: log}, nil
	case "nftables":
		return nil, fmt.Errorf("firewall %q: %w", firewall, ErrNotAvailable)
	default:
		return nil, fmt.Errorf("unknown firewall %q", firewall)
	}
}

// LogOnly is an Enforcer that only logs what it would block. It is used
// with actions.firewall: none, and is safe for trying trapcat out.
type LogOnly struct {
	Log *slog.Logger
}

func (LogOnly) Name() string { return "log-only" }

func (l LogOnly) Block(ctx context.Context, ev event.Event, d score.Decision) error {
	l.Log.WarnContext(ctx, "would block (firewall: none)",
		"ip", ev.IP, "service", ev.Service, "score", d.Score, "reasons", d.Reasons())
	return nil
}
