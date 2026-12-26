// Package watch tells admins when the trapcat agent stops answering. It
// runs as a process of its own, because a stopped agent cannot report
// itself, and services let everyone in while it is down.
package watch

import (
	"context"
	"log/slog"
	"time"
)

// Defaults for Watcher.
const (
	DefaultInterval = 10 * time.Second
	DefaultFailures = 3
)

// Watcher checks the agent and raises an alert when it goes down and
// when it comes back.
type Watcher struct {
	Check    func(ctx context.Context) error                           // nil means the agent answers
	Alert    func(ctx context.Context, up bool, d time.Duration) error // d is how long it has been, or was, down
	Interval time.Duration
	Failures int // failed checks in a row that count as down, so a restart raises no alert
	Log      *slog.Logger

	failed  int       // failed checks in a row
	since   time.Time // first failed check of the current outage
	alerted bool      // admins were told that the agent is down
}

// Run checks until ctx is done.
func (w *Watcher) Run(ctx context.Context) {
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	for {
		w.tick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// tick runs one check. An alert that could not be sent is tried again on
// the next tick.
func (w *Watcher) tick(ctx context.Context, now time.Time) {
	err := w.Check(ctx)
	if ctx.Err() != nil {
		return // stopping: the check was cut short
	}
	if err != nil {
		w.failed++
		if w.failed == 1 && !w.alerted {
			w.since = now
		}
		w.Log.WarnContext(ctx, "trapcat does not answer", "checks_failed", w.failed, "err", err)
	} else {
		w.failed = 0
	}

	switch {
	case !w.alerted && w.failed >= w.Failures:
		w.alerted = w.alert(ctx, false, now)
	case w.alerted && w.failed == 0:
		w.alerted = !w.alert(ctx, true, now)
	}
}

func (w *Watcher) alert(ctx context.Context, up bool, now time.Time) bool {
	if err := w.Alert(ctx, up, now.Sub(w.since)); err != nil {
		w.Log.WarnContext(ctx, "alert not sent, trying again", "err", err)
		return false
	}
	w.Log.InfoContext(ctx, "alert sent", "up", up)
	return true
}
