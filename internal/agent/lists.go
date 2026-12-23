package agent

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/iplist"
	"github.com/trapcat-net/trapcat/internal/signals"
)

// ListReloadInterval is how often the agent checks whether a list file
// changed on disk, for example after `trapcat lists update`.
const ListReloadInterval = time.Minute

// watchedList is a list collector together with the file it came from.
type watchedList struct {
	c    *signals.IPList
	path string
	mod  time.Time // modification time of the loaded file; zero if none
}

// loadLists builds one collector per configured list. A list that has
// not been downloaded yet is skipped with a warning, so a fresh install
// still starts and protects with the signals it has.
func loadLists(cfg config.Detection, log *slog.Logger) []*watchedList {
	if !cfg.VPNCheck {
		return nil
	}
	out := make([]*watchedList, 0, len(cfg.Lists))
	for _, l := range cfg.Lists {
		w := &watchedList{c: signals.NewIPList(l.Name, l.Weight, nil), path: l.Path(cfg.ListsDir)}
		w.reload(log)
		if w.mod.IsZero() {
			log.Warn("IP list not downloaded yet; run `trapcat lists update`", "list", l.Name, "path", w.path)
		}
		out = append(out, w)
	}
	return out
}

// reload loads the file again if it changed since the last load.
// It reports whether a new version was loaded.
func (w *watchedList) reload(log *slog.Logger) bool {
	info, err := os.Stat(w.path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Warn("cannot read IP list", "list", w.c.List(), "err", err)
		}
		return false
	}
	if info.ModTime().Equal(w.mod) {
		return false
	}
	set, st, err := iplist.LoadFile(w.path)
	if err != nil {
		// Keep using the version already loaded.
		log.Warn("cannot load IP list; keeping the previous version", "list", w.c.List(), "err", err)
		return false
	}
	w.c.Replace(set)
	w.mod = info.ModTime()
	log.Info("IP list loaded", "list", w.c.List(), "ranges", st.Ranges, "skipped_lines", st.Skipped)
	return true
}

// ReloadLists picks up list files that changed on disk.
func (a *Agent) ReloadLists() {
	for _, w := range a.lists {
		w.reload(a.Log)
	}
}

// watchLists calls ReloadLists every interval until ctx is done.
func (a *Agent) watchLists(ctx context.Context, interval time.Duration) {
	if len(a.lists) == 0 {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.ReloadLists()
		}
	}
}
