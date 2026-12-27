package main

import (
	"context"
	"fmt"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/store"
)

// printReport shows a banned player who came back.
func printReport(e env, r back.Report, now time.Time) {
	fmt.Fprintln(e.stdout, safe(r.Title()))
	for _, l := range r.Lines(now) {
		fmt.Fprintln(e.stdout, safe(l))
	}
}

func result(a store.Attempt) string {
	switch a.Action {
	case "block":
		return "blocked"
	case store.ActionTrial:
		return "let in, because of trial mode"
	default:
		return "let in"
	}
}

func cmdBack(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "back")
	limit := fs.Int("limit", 20, "how many to show")
	fs.Usage = usageOf(e, fs, "Usage: trapcat back [--limit N] [--config FILE]",
		"Lists banned players who came back, the latest first.")
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	attempts, err := s.Attempts(ctx, store.MaxAttempts)
	if err != nil {
		return err
	}
	shown := 0
	for _, a := range attempts {
		if a.Back == nil {
			continue
		}
		if shown == *limit {
			break
		}
		shown++
		printReport(e, *a.Back, time.Now())
		fmt.Fprintf(e.stdout, "Last try: %s, %s", a.Last.Local().Format("2006-01-02 15:04"), result(a))
		if a.Code != "" && a.Action == "block" {
			fmt.Fprintf(e.stdout, ", appeal code %s", a.Code)
		}
		fmt.Fprint(e.stdout, "\n\n")
	}
	if shown == 0 {
		fmt.Fprintln(e.stdout, "no banned player came back")
	}
	return nil
}
