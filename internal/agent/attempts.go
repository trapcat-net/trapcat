package agent

import (
	"context"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/store"
)

// pruneInterval is how often old attempts are deleted.
const pruneInterval = time.Hour

// record remembers a flagged or blocked user for admins. Users who are
// allowed are never recorded. A failure is logged and does not change
// the decision.
func (a *Agent) record(ctx context.Context, ev event.Event, d score.Decision) {
	if a.KeepAttempts <= 0 {
		return
	}
	at := store.Attempt{
		IP: ev.IP, Service: ev.Service, Action: d.Action.String(), Score: d.Score, Reasons: d.Reasons(), Last: ev.Time,
	}
	// Names and IDs that cannot be used are left out.
	if name, err := identity.ParseName(ev.Identifier(event.IDName)); err == nil {
		at.Name = name
	}
	if id, err := identity.ParseClientID(ev.Identifier(event.IDClientID)); err == nil {
		at.ClientID = id
	}
	if err := a.Store.RecordAttempt(ctx, at); err != nil {
		a.Log.WarnContext(ctx, "could not record the attempt", "ip", ev.IP, "err", err)
	}
}

// pruneAttempts deletes attempts older than KeepAttempts, now and then
// every interval until ctx is done.
func (a *Agent) pruneAttempts(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := a.Store.DeleteAttempts(ctx, time.Now().Add(-a.KeepAttempts)); err != nil && ctx.Err() == nil {
			a.Log.Warn("could not delete old attempts", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
