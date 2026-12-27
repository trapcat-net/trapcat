package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/trapcat-net/trapcat/internal/serverbans"
	"github.com/trapcat-net/trapcat/internal/store"
)

// shownBans is how many bans the test shows.
const shownBans = 10

// cmdServerBans lets an admin check server_bans in the config. It changes
// nothing, not even trapcat's own database.
func cmdServerBans(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "server-bans")
	fs.Usage = usageOf(e, fs, "Usage: trapcat server-bans [--config FILE]",
		"Reads the bans of your game server once and shows the newest, to test server_bans in the config.")
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	if !cfg.ServerBans.Enabled() {
		return errors.New("server_bans is not set in the config; see docs/server-bans.md")
	}
	src, err := serverbans.Open(cfg.ServerBans)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	r, _, err := src.Read(ctx)
	if err != nil {
		return fmt.Errorf("cannot read the bans from %s: %w", src, err)
	}

	now := time.Now()
	active := slices.DeleteFunc(r.Bans, func(b store.Ban) bool { return !b.Active(now) })
	ended := len(r.Bans) - len(active)
	accounts := 0
	for _, b := range active {
		accounts += len(b.ClientIDs)
	}
	slices.SortStableFunc(active, func(a, b store.Ban) int { return b.Created.Compare(a.Created) })
	fmt.Fprintf(e.stdout, "%d active ban(s) in %s, %d with an account\n", len(active), src, accounts)
	if ended > 0 {
		fmt.Fprintf(e.stdout, "%d more have ended\n", ended)
	}
	if r.Skipped > 0 {
		fmt.Fprintf(e.stdout, "%d were skipped because they have no usable IP address\n", r.Skipped)
	}
	if len(active) == 0 {
		return nil
	}
	fmt.Fprintln(e.stdout, "\nThe newest:")
	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "IP\tNAME\tACCOUNT\tBANNED\tBY\tEXPIRES\tREASON")
	for _, b := range active[:min(len(active), shownBans)] {
		account := "-"
		if len(b.ClientIDs) > 0 {
			account = "known"
		}
		if b.Created.IsZero() {
			b.Created = time.Unix(0, 0)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", b.IP, safe(strings.Join(b.Names, ", ")), account,
			formatCreated(b), safe(b.By), formatExpiry(b), safe(b.Reason))
	}
	return w.Flush()
}
