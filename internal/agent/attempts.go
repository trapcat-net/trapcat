package agent

import (
	"context"
	"errors"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
	"github.com/trapcat-net/trapcat/internal/store"
)

// pruneInterval is how often old data is deleted.
const pruneInterval = time.Hour

// record remembers a flagged or blocked user for admins. Of users who are
// allowed, only a hashed client ID is kept, see markSeen. A failure is
// logged and does not change the decision. It returns the appeal code.
func (a *Agent) record(ctx context.Context, ev event.Event, d score.Decision) string {
	if a.KeepAttempts <= 0 {
		return ""
	}
	at := store.Attempt{
		IP: ev.IP, Service: ev.Service, Action: d.Action.String(), Score: d.Score, Reasons: d.Reasons(), Last: ev.Time, Back: d.Back,
	}
	if d.Trial {
		at.Action = store.ActionTrial
	}
	// Names and IDs that cannot be used are left out.
	if name, err := identity.ParseName(ev.Identifier(event.IDName)); err == nil {
		at.Name = name
	}
	if id, err := identity.ParseClientID(ev.Identifier(event.IDClientID)); err == nil {
		at.ClientID = id
	}
	code, err := a.Store.RecordAttempt(ctx, at)
	if err != nil {
		a.Log.WarnContext(ctx, "could not record the attempt", "ip", ev.IP, "err", err)
	}
	return code
}

// markSeen remembers the user's hashed client ID and nothing else, so that
// trapcat can tell new users from regulars.
func (a *Agent) markSeen(ctx context.Context, ev event.Event) {
	if a.KeepSeen <= 0 {
		return
	}
	id, err := identity.ParseClientID(ev.Identifier(event.IDClientID))
	if err != nil {
		return
	}
	if err := a.Store.MarkSeen(ctx, id, ev.Time); err != nil {
		a.Log.WarnContext(ctx, "could not remember the client ID", "ip", ev.IP, "err", err)
	}
}

// logLearning tells admins when the check for new users is not active yet.
func (a *Agent) logLearning(ctx context.Context) {
	if a.KeepSeen <= 0 {
		return
	}
	since, err := a.Store.SeenSince(ctx)
	if errors.Is(err, store.ErrNotFound) {
		a.Log.Info("new users are not checked yet: trapcat first learns for a week who your regulars are")
	} else if until := since.Add(signals.Learning); err == nil && time.Now().Before(until) {
		a.Log.Info("new users are not checked yet: trapcat is still learning who your regulars are", "until", until.Local().Format(time.DateTime))
	}
}

// prune deletes attempts older than KeepAttempts and client IDs not seen
// for KeepSeen, and expired honeypot hits, now and then every interval until ctx is done.
func (a *Agent) prune(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := a.Store.DeleteAttempts(ctx, time.Now().Add(-a.KeepAttempts)); err != nil && ctx.Err() == nil {
			a.Log.Warn("could not delete old attempts", "err", err)
		}
		if err := a.Store.DeleteSeen(ctx, time.Now().Add(-a.KeepSeen)); err != nil && ctx.Err() == nil {
			a.Log.Warn("could not delete old client IDs", "err", err)
		}
		if err := a.Store.DeleteTrapped(ctx); err != nil && ctx.Err() == nil {
			a.Log.Warn("could not delete old honeypot hits", "err", err)
		}
		if s, ok := a.Store.(*store.SQLite); ok {
			s.DeleteOldBackups()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
