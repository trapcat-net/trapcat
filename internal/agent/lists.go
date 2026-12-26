package agent

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"sync/atomic"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/iplist"
	"github.com/trapcat-net/trapcat/internal/signals"
	"github.com/trapcat-net/trapcat/internal/store"
)

// ListReloadInterval is how often the agent checks whether a list file
// changed on disk, for example after `trapcat lists update`.
const ListReloadInterval = time.Minute

// watchedList is a downloaded file that is loaded again when it changes.
type watchedList struct {
	name string
	path string
	load func(path string) (iplist.Stats, error) // reads the file and starts using it
	mod  time.Time                               // modification time of the loaded file; zero if none
}

// loadLists builds one collector per configured list. A list that has
// not been downloaded yet is skipped with a warning, so a fresh install
// still starts and protects with the signals it has.
func loadLists(cfg config.Detection, log *slog.Logger) ([]*signals.IPList, []*watchedList) {
	if !cfg.VPNCheck {
		return nil, nil
	}
	lists, watched := []*signals.IPList{}, []*watchedList{}
	for _, l := range cfg.Lists {
		c := signals.NewIPList(l.Name, l.Weight, nil)
		lists = append(lists, c)
		watched = append(watched, watch(l.Name, l.Path(cfg.ListsDir), log, func(path string) (iplist.Stats, error) {
			set, st, err := iplist.LoadFile(path)
			if err == nil {
				c.Replace(set)
			}
			return st, err
		}))
	}
	return lists, watched
}

// newcomer returns the collector for users who were never seen before,
// and the provider table it uses, if that is on.
func newcomer(cfg config.Config, st store.Store, lists []*signals.IPList, log *slog.Logger) (signals.Newcomer, []*watchedList) {
	var table atomic.Pointer[iplist.Providers]
	c := signals.Newcomer{
		Store:    st,
		Provider: func(ip netip.Addr) (iplist.Provider, bool) { return table.Load().Lookup(ip) },
		Listed: func(ip netip.Addr) bool {
			return slices.ContainsFunc(lists, func(l *signals.IPList) bool { return l.Contains(ip) })
		},
	}
	if !cfg.UseProviders() {
		return c, nil
	}
	return c, []*watchedList{watch("providers", cfg.Detection.ProvidersPath(), log, func(path string) (iplist.Stats, error) {
		p, st, err := iplist.LoadProviders(path)
		if err == nil {
			table.Store(p)
		}
		return st, err
	})}
}

// watch loads the file at path for the first time.
func watch(name, path string, log *slog.Logger, load func(string) (iplist.Stats, error)) *watchedList {
	w := &watchedList{name: name, path: path, load: load}
	w.reload(log)
	if w.mod.IsZero() {
		log.Warn("IP list not downloaded yet; run `trapcat lists update`", "list", name, "path", path)
	}
	return w
}

// reload loads the file again if it changed since the last load.
func (w *watchedList) reload(log *slog.Logger) {
	info, err := os.Stat(w.path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Warn("cannot read IP list", "list", w.name, "err", err)
		}
		return
	}
	if info.ModTime().Equal(w.mod) {
		return
	}
	st, err := w.load(w.path)
	if err != nil {
		// Keep using the version already loaded.
		log.Warn("cannot load IP list; keeping the previous version", "list", w.name, "err", err)
		return
	}
	w.mod = info.ModTime()
	log.Info("IP list loaded", "list", w.name, "ranges", st.Ranges, "skipped_lines", st.Skipped)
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
