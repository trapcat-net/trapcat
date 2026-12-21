// Package agent wires trapcat's pipeline together:
//
//	event → collectors → signals → scorer → decision → enforcer + notifier
package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/enforce"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/notify"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
	"github.com/trapcat-net/trapcat/internal/store"
)

// Agent judges connections and acts on the result.
type Agent struct {
	Services   []config.Service
	Store      store.Store
	Collectors []signals.Collector
	Scorer     score.Scorer
	Enforcer   enforce.Enforcer
	Notifier   notify.Notifier
	Log        *slog.Logger
}

// New builds an agent from the configuration.
func New(cfg config.Config, log *slog.Logger) (*Agent, error) {
	enf, err := enforce.New(cfg.Actions.Firewall, log)
	if err != nil {
		return nil, fmt.Errorf("actions.firewall: %w", err)
	}
	// SQLite storage is planned; until then bans live in memory.
	st := store.NewMemory()
	return &Agent{
		Services:   cfg.Protect,
		Store:      st,
		Collectors: []signals.Collector{signals.BanList{Bans: st}},
		Scorer:     score.Scorer{FlagAbove: cfg.Scoring.FlagAbove, BlockAbove: cfg.Scoring.BlockAbove},
		Enforcer:   enf,
		Notifier:   notify.New(cfg.Actions.Notify, log),
		Log:        log,
	}, nil
}

// Handle runs one connection through the pipeline and returns the decision.
//
// If a collector fails, the decision is made with the signals that the
// other collectors found, and the failure is logged. Trapcat stays
// available rather than blocking everyone when one signal source is down.
func (a *Agent) Handle(ctx context.Context, ev event.Event) (score.Decision, error) {
	if err := ev.Validate(); err != nil {
		return score.Decision{}, err
	}
	sigs, err := signals.CollectAll(ctx, a.Collectors, ev)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return score.Decision{}, ctxErr
		}
		a.Log.WarnContext(ctx, "some signals could not be collected", "ip", ev.IP, "err", err)
	}
	d := a.Scorer.Score(sigs)

	switch d.Action {
	case score.Allow:
		a.Log.DebugContext(ctx, "allow", "ip", ev.IP, "service", ev.Service, "score", d.Score)
		return d, nil
	case score.Flag:
		a.Log.InfoContext(ctx, "flagged", "ip", ev.IP, "service", ev.Service, "score", d.Score, "reasons", d.Reasons())
	case score.Block:
		a.Log.WarnContext(ctx, "blocking", "ip", ev.IP, "service", ev.Service, "score", d.Score, "reasons", d.Reasons())
		if err := a.Enforcer.Block(ctx, ev, d); err != nil {
			return d, fmt.Errorf("block %s: %w", ev.IP, err)
		}
	}
	if err := a.Notifier.Notify(ctx, ev, d); err != nil {
		a.Log.WarnContext(ctx, "notification failed", "ip", ev.IP, "err", err)
	}
	return d, nil
}

// Run starts the agent and blocks until ctx is cancelled.
// Packet capture is not part of this build yet, so Run only reports
// what it protects and waits.
func (a *Agent) Run(ctx context.Context) error {
	for _, s := range a.Services {
		a.Log.Info("protecting service", "name", s.Name, "port", s.Port, "protocol", s.Protocol)
	}
	names := make([]string, 0, len(a.Collectors))
	for _, c := range a.Collectors {
		names = append(names, c.Name())
	}
	a.Log.Info("pipeline ready",
		"collectors", names, "enforcer", a.Enforcer.Name(),
		"flag_above", a.Scorer.FlagAbove, "block_above", a.Scorer.BlockAbove)

	<-ctx.Done()
	if err := a.Store.Close(); err != nil {
		return fmt.Errorf("close store: %w", err)
	}
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
