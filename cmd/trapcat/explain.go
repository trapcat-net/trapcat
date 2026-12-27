package main

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/trapcat-net/trapcat/internal/agent"
	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
)

func cmdExplain(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "explain")
	service := fs.String("service", "", "service name from the config (default: the first one)")
	who := addIdentityFlags(fs)
	fs.Usage = func() {
		fmt.Fprintln(e.stderr, "Usage: trapcat explain [--service NAME] [--name NAME] [--client-id ID] [--config FILE] IP")
		fmt.Fprintln(e.stderr, "Shows the risk score and decision for IP, without blocking anything.")
		fs.PrintDefaults()
	}
	cfg, pos, err := loadConfig(fs, path, args, 1)
	if err != nil {
		return err
	}
	ip, err := parseIP(pos[0])
	if err != nil {
		return err
	}
	svc, err := findService(cfg, *service)
	if err != nil {
		return err
	}

	a, err := agent.New(ctx, cfg, e.log)
	if err != nil {
		return err
	}
	defer func() { _ = a.Close() }()

	d, err := a.Evaluate(ctx, event.Event{
		Time:     time.Now(),
		IP:       ip,
		Port:     svc.Port,
		Protocol: event.Protocol(strings.ToLower(svc.Protocol)),
		Service:  svc.Name,

		Identifiers: who.identifiers(),
	})
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "IP:\t%s\n", ip)
	fmt.Fprintf(w, "Service:\t%s (%s/%d)\n", svc.Name, strings.ToLower(svc.Protocol), svc.Port)
	fmt.Fprintf(w, "Score:\t%d / 100\n", d.Score)
	action := strings.ToUpper(d.Action.String())
	if d.Trial {
		action = "BLOCK, but let in because of trial mode"
	}
	fmt.Fprintf(w, "Decision:\t%s\t(flag above %d, block above %d)\n",
		action, cfg.Scoring.FlagAbove, cfg.Scoring.BlockAbove)
	if err := w.Flush(); err != nil {
		return err
	}

	if d.Back != nil {
		fmt.Fprintln(e.stdout)
		printReport(e, *d.Back, time.Now())
	}
	fmt.Fprintln(e.stdout, "\nSignals:")
	if len(d.Signals) == 0 {
		fmt.Fprintln(e.stdout, "  none")
		return nil
	}
	w = tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	for _, s := range d.Signals {
		fmt.Fprintf(w, "  %+d\t%s\t%s\n", s.Weight, s.Name, safe(s.Reason))
	}
	return w.Flush()
}

// findService returns the service called name, or the first one if name is empty.
func findService(cfg config.Config, name string) (config.Service, error) {
	if name == "" {
		return cfg.Protect[0], nil // Validate guarantees at least one
	}
	for _, s := range cfg.Protect {
		if s.Name == name {
			return s, nil
		}
	}
	return config.Service{}, fmt.Errorf("no service named %q in the config", name)
}
