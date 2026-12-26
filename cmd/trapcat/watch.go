package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/notify"
	"github.com/trapcat-net/trapcat/internal/watch"
)

// checkTimeout is how long the agent may take to answer a health check.
const checkTimeout = 3 * time.Second

// cmdWatch checks the running agent and tells Discord when it stops
// answering, until it is told to stop.
func cmdWatch(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "watch")
	fs.Usage = func() {
		fmt.Fprintln(e.stderr, "Usage: trapcat watch [--config FILE]")
		fmt.Fprintln(e.stderr, "Posts to Discord when the running agent stops answering, and when it is back.")
		fs.PrintDefaults()
	}
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	if !cfg.API.Enabled() {
		return errors.New("watch needs the API: set api.listen and api.token")
	}
	if cfg.Actions.Notify.DiscordWebhook == "" {
		return errors.New("watch needs somewhere to report: set actions.notify.discord_webhook")
	}
	addr, err := cfg.API.LocalAddr()
	if err != nil {
		return err
	}
	c, err := client.New(addr, cfg.API.Token)
	if err != nil {
		return err
	}
	discord := notify.NewDiscord(cfg.Actions.Notify.DiscordWebhook, e.log)

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	w := &watch.Watcher{
		Check: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, checkTimeout)
			defer cancel()
			return c.Health(ctx)
		},
		Alert:    discord.AgentStatus,
		Interval: watch.DefaultInterval,
		Failures: watch.DefaultFailures,
		Log:      e.log,
	}
	e.log.Info("watching trapcat", "addr", addr)
	w.Run(ctx)
	return nil
}
