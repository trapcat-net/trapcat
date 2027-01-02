package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// cmdBackup copies the database while the agent is running.
func cmdBackup(ctx context.Context, e env, args []string) error {
	flagSet, path := flags(e, "backup")
	flagSet.Usage = func() {
		fmt.Fprintln(e.stderr, "Usage: trapcat backup [--config FILE] FILE")
		fmt.Fprintln(e.stderr, "Copies all bans, trusted users and attempts to a new file. The agent can keep running.")
		flagSet.PrintDefaults()
	}
	cfg, pos, err := loadConfig(flagSet, path, args, 1)
	if err != nil {
		return err
	}
	// Opening would make an empty database, and a copy of that helps nobody.
	if _, err := os.Stat(cfg.Storage.Path); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("there is no database at %s yet; is this the right config?", cfg.Storage.Path)
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.BackupTo(ctx, pos[0]); err != nil {
		return err
	}
	bans, err := s.Bans(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "saved to %s, with %d active ban(s). It holds data about your users, so keep it safe.\n", pos[0], len(bans))
	return nil
}
