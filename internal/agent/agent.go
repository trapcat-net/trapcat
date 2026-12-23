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

	lists []*watchedList // IP lists, reloaded when their files change
}

// New builds an agent from the configuration and opens its database.
// Call Close (or Run, which closes on exit) when done.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*Agent, error) {
	enf, err := enforce.New(cfg.Actions.Firewall, log)
	if err != nil {
		return nil, fmt.Errorf("actions.firewall: %w", err)
	}
	st, err := store.OpenSQLite(ctx, cfg.Storage.Path)
	if err != nil {
		return nil, fmt.Errorf("storage: %w", err)
	}
	a := &Agent{
		Services:   cfg.Protect,
		Store:      st,
		Collectors: []signals.Collector{signals.BanList{Bans: st}},
		Scorer:     score.Scorer{FlagAbove: cfg.Scoring.FlagAbove, BlockAbove: cfg.Scoring.BlockAbove},
		Enforcer:   enf,
		Notifier:   notify.New(cfg.Actions.Notify, log),
		Log:        log,
		lists:      loadLists(cfg.Detection, log),
	}
	for _, w := range a.lists {
		a.Collectors = append(a.Collectors, w.c)
	}
	return a, nil
}

// Evaluate collects signals for ev and scores them, without blocking
// or notifying anyone. It is what `trapcat explain` shows.
//
// If a collector fails, the decision is made with the signals that the
// other collectors found, and the failure is logged. Trapcat stays
// available rather than blocking everyone when one signal source is down.
func (a *Agent) Evaluate(ctx context.Context, ev event.Event) (score.Decision, error) {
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
	return a.Scorer.Score(sigs), nil
}

// Handle evaluates one connection and acts on the decision: it blocks
// and notifies as the decision says.
func (a *Agent) Handle(ctx context.Context, ev event.Event) (score.Decision, error) {
	d, err := a.Evaluate(ctx, ev)
	if err != nil {
		return d, err
	}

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

// Run starts the agent and blocks until ctx is canceled.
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

	a.watchLists(ctx, ListReloadInterval) // returns at once if there are no lists
	<-ctx.Done()
	if err := a.Close(); err != nil {
		return err
	}
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// Close releases the agent's resources, such as the database.
func (a *Agent) Close() error {
	if err := a.Store.Close(); err != nil {
		return fmt.Errorf("close store: %w", err)
	}
	return nil
}
