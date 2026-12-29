package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/firewall"
	"github.com/trapcat-net/trapcat/internal/store"
)

// cmdFirewall blocks banned IPs on the whole computer until it is told to stop.
func cmdFirewall(ctx context.Context, e env, args []string) error {
	if asService() {
		return runService(e, firewallLog, func(ctx context.Context, e env) error { return runFirewall(ctx, e, args) })
	}
	return runFirewall(ctx, e, args)
}

func runFirewall(ctx context.Context, e env, args []string) error {
	flagSet, path := flags(e, "firewall")
	show := flagSet.Bool("show", false, "only show what it blocks, and change nothing")
	flagSet.Usage = usageOf(e, flagSet, "Usage: trapcat firewall [--show] [--config FILE]",
		"Blocks banned IPs on the whole computer, and opens them again after an unban. Needs actions.firewall in the config.",
		"It runs next to the agent, and needs the rights to change the firewall.")
	cfg, _, err := loadConfig(flagSet, path, args, 0)
	if err != nil {
		return err
	}
	if cfg.Actions.Firewall == config.FirewallNone && !*show {
		return errors.New("actions.firewall is none in the config, so there is nothing to do")
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	f := &firewall.Follower{
		DecoyFor: cfg.Honeypot.BlockFor(), Never: cfg.Actions.NeverBlocked(), Trial: cfg.Actions.Trial,
		StatePath: cfg.FirewallStatePath(), Log: e.log,
	}
	if !*show {
		if f.Backend, err = firewall.New(cfg.Actions.Firewall); err != nil {
			_ = firewall.WriteState(f.StatePath, firewall.State{At: time.Now(), Problem: err.Error()})
			return err
		}
		if err := waitFor(ctx, e, cfg.Storage.Path); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	st, err := store.OpenSQLite(ctx, cfg.Storage.Path)
	if err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	defer func() { _ = st.Close() }()
	f.Store = st
	if *show {
		return showFirewall(ctx, e, cfg, f)
	}
	return f.Run(ctx)
}

// waitFor waits until the agent has made the database.
func waitFor(ctx context.Context, e env, path string) error {
	said := false
	for ctx.Err() == nil {
		_, err := os.Stat(path)
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if !said {
			said = true
			e.log.Info("waiting for the agent to make the database", "path", path)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	return nil
}

func showFirewall(ctx context.Context, e env, cfg config.Config, f *firewall.Follower) error {
	blocks, open, err := f.Plan(ctx)
	if err != nil {
		return err
	}
	name := func(p netip.Prefix) string {
		if p.IsSingleIP() {
			return p.Addr().String()
		}
		return p.String()
	}
	order := func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) }
	switch state := firewall.ReadState(cfg.FirewallStatePath()); {
	case cfg.Actions.Firewall == config.FirewallNone:
		fmt.Fprintln(e.stdout, "The firewall is off: actions.firewall is none in the config. Turned on, it would block:")
	case cfg.Actions.Trial:
		fmt.Fprintln(e.stdout, "Trial mode is on, so the firewall blocks nobody. Without it, it would block:")
	case state.Problem != "":
		fmt.Fprintln(e.stdout, "The firewall does NOT work:", safe(state.Problem))
		fmt.Fprintln(e.stdout, "It should block:")
	default:
		fmt.Fprintln(e.stdout, "Blocked on the firewall:")
	}
	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	for _, p := range slices.SortedFunc(maps.Keys(blocks), order) {
		until := "forever"
		if t := blocks[p]; !t.IsZero() {
			until = "until " + t.UTC().Format("2006-01-02 15:04 UTC")
		}
		fmt.Fprintf(w, "  %s\t%s\n", name(p), until)
	}
	if len(blocks) == 0 {
		fmt.Fprintln(w, "  nobody")
	}
	if len(open) > 0 {
		fmt.Fprintln(w, "Banned, but open on the firewall:")
	}
	for _, p := range slices.SortedFunc(maps.Keys(open), order) {
		fmt.Fprintf(w, "  %s\t%s\n", name(p), open[p])
	}
	return w.Flush()
}
