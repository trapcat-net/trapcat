// Command trapcat is the Trapcat agent: it protects your services from
// banned users who come back with a new IP or VPN.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/version"
)

const usage = `Trapcat: stops banned users from coming back.

Usage:
  trapcat run          [--config FILE]   start the agent
  trapcat check-config [--config FILE]   validate a config file and exit
  trapcat version                        print the version

Default config: ` + config.DefaultPath + "\n"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	switch os.Args[1] {
	case "version", "--version", "-v":
		fmt.Println(version.String())
	case "check-config":
		cfg := mustLoad(log, os.Args[2:])
		fmt.Printf("config OK: %d service(s) protected\n", len(cfg.Protect))
	case "run":
		cfg := mustLoad(log, os.Args[2:])
		if err := run(log, cfg); err != nil {
			log.Error("trapcat stopped with an error", "err", err)
			os.Exit(1)
		}
	case "help", "--help", "-h":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func mustLoad(log *slog.Logger, args []string) config.Config {
	fs := flag.NewFlagSet("trapcat", flag.ExitOnError)
	path := fs.String("config", config.DefaultPath, "path to the config file")
	_ = fs.Parse(args)
	cfg, err := config.Load(*path)
	if err != nil {
		log.Error("could not load config", "err", err)
		os.Exit(1)
	}
	return cfg
}

// run starts the agent and waits until it is told to stop.
// v0.1 only reports what it would protect; detection comes next.
func run(log *slog.Logger, cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("trapcat starting", "version", version.Version, "codename", version.Codename)
	for _, s := range cfg.Protect {
		log.Info("protecting service", "name", s.Name, "port", s.Port, "protocol", s.Protocol)
	}
	log.Info("thresholds", "flag_above", cfg.Scoring.FlagAbove, "block_above", cfg.Scoring.BlockAbove, "firewall", cfg.Actions.Firewall)

	<-ctx.Done()
	log.Info("trapcat stopping")
	return nil
}
