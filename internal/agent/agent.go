// Package agent wires trapcat's pipeline together:
//
//	event → collectors → signals → scorer → decision → answer to the service + notifier
package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trapcat-net/trapcat/internal/api"
	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/console"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/honeypot"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/notify"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/serverbans"
	"github.com/trapcat-net/trapcat/internal/signals"
	"github.com/trapcat-net/trapcat/internal/store"
)

// Agent judges connections and acts on the result.
type Agent struct {
	Services   []config.Service
	Store      store.Store
	Collectors []signals.Collector
	Scorer     score.Scorer
	Notifier   notify.Notifier
	Log        *slog.Logger
	API        config.API      // served by Run if enabled
	Honeypot   config.Honeypot // decoy port, served by Run if enabled

	// KeepAttempts is how long flagged and blocked users are remembered.
	// Zero records nobody.
	KeepAttempts time.Duration
	// KeepSeen is how long hashed client IDs are remembered, to know who
	// is new. Zero remembers nobody.
	KeepSeen time.Duration

	// Trial only reports whom trapcat would block, and lets everybody in.
	Trial bool
	// Use tells the admin window what trapcat is used for.
	Use string
	// ServerBans follows the game server's own bans, or is nil.
	ServerBans *serverbans.Follower

	// FirewallState is the file where `trapcat firewall` tells how it is
	// going, or empty if actions.firewall is none.
	FirewallState string

	// Console carries out the commands of admins, or is nil.
	Console *console.Console

	localIP sync.Once // warns about users with a local IP

	networks networks       // who owns an address, for reports
	lists    []*watchedList // downloaded lists, reloaded when their files change
}

// New builds an agent from the configuration and opens its database.
// Call Close (or Run, which closes on exit) when done.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*Agent, error) {
	st, err := store.OpenSQLite(ctx, cfg.Storage.Path)
	if err != nil {
		return nil, fmt.Errorf("storage: %w", err)
	}
	banList := signals.BanList{Bans: st}
	if cfg.Detection.BannedIPBlocks {
		banList.Weight = signals.BannedIPBlockWeight
	}
	lists, watched := loadLists(cfg.Detection, log)
	providers, watchedProviders := loadProviders(cfg, log)
	watched = append(watched, watchedProviders...)
	a := &Agent{
		Services:   cfg.Protect,
		Store:      st,
		Collectors: []signals.Collector{banList, signals.NewIdentity(st, cfg.Detection.SimilarNames), signals.Trapped{Store: st}},
		Scorer:     score.Scorer{FlagAbove: cfg.Scoring.FlagAbove, BlockAbove: cfg.Scoring.BlockAbove},
		Notifier:   notify.New(cfg.Actions.Notify, log),
		Log:        log,
		API:        cfg.API,
		Honeypot:   cfg.Honeypot,

		KeepAttempts: time.Duration(cfg.Storage.KeepAttemptsDays) * 24 * time.Hour,
		KeepSeen:     time.Duration(cfg.Storage.KeepSeenDays) * 24 * time.Hour,
		Trial:        cfg.Actions.Trial,
		Use:          cfg.Use,
		networks:     networks{provider: providers, lists: lists},
		lists:        watched,
	}
	a.Console = console.New(st, log, console.Options{
		Admins: cfg.Commands.AdminIDs(), Trial: a.Trial, Describe: a.networks.describe,
	})
	if cfg.Actions.Firewall != config.FirewallNone {
		a.FirewallState = cfg.FirewallStatePath()
	}
	if cfg.ServerBans.Enabled() {
		a.ServerBans = serverbans.New(cfg.ServerBans, st, log)
	}
	for _, l := range lists {
		a.Collectors = append(a.Collectors, l)
	}
	a.Collectors = append(a.Collectors, signals.Neighbor{Bans: st, Listed: a.networks.listed})
	if a.KeepSeen > 0 {
		a.Collectors = append(a.Collectors, signals.Newcomer{Store: st, Provider: providers, Listed: a.networks.listed})
	}
	return a, nil
}

// Evaluate collects signals for ev and scores them, without blocking
// or notifying anyone. It is what `trapcat explain` shows.
//
// If a collector fails, the decision is made with the signals that the
// other collectors found, and the failure is logged. Trapcat stays
// available rather than blocking everyone when one signal source is down.
// The bans are the exception: without them the error is signals.ErrBans.
func (a *Agent) Evaluate(ctx context.Context, ev event.Event) (score.Decision, error) {
	d, _, err := a.evaluate(ctx, ev)
	return d, err
}

// evaluate also returns the entry of a user whom an admin trusts.
func (a *Agent) evaluate(ctx context.Context, ev event.Event) (score.Decision, *store.Trusted, error) {
	if err := ev.Validate(); err != nil {
		return score.Decision{}, nil, err
	}
	sigs, err := signals.CollectAll(ctx, a.Collectors, ev)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return score.Decision{}, nil, ctxErr
		}
		if errors.Is(err, signals.ErrBans) {
			d := a.Scorer.Score(sigs)
			if a.Trial {
				d.Action = score.Allow // the error decides, and nobody is refused
			}
			return d, nil, err
		}
		a.Log.WarnContext(ctx, "some signals could not be collected", "ip", ev.IP, "err", err)
	}
	trusted := a.trusted(ctx, ev, sigs)
	if trusted != nil && len(sigs) > 0 {
		sigs = []signals.Signal{{Name: "trusted", Reason: "trusted by an admin, so nothing else counts"}}
	}
	d := a.Scorer.Score(sigs)
	if a.Trial && d.Action == score.Block {
		d.Action, d.Trial = score.Flag, true
	}
	if d.Action != score.Allow {
		d.Back = a.report(ev, sigs)
	}
	return d, trusted, nil
}

// trusted returns the entry if an admin trusts the user, or nil. A ban on
// the user's own client ID is stronger than trust.
func (a *Agent) trusted(ctx context.Context, ev event.Event, sigs []signals.Signal) *store.Trusted {
	if slices.ContainsFunc(sigs, func(s signals.Signal) bool { return s.Name == signals.BannedClientID }) {
		return nil
	}
	id, _ := identity.ParseClientID(ev.Identifier(event.IDClientID))
	name, _ := identity.ParseName(ev.Identifier(event.IDName))
	t, err := a.Store.FindTrusted(ctx, id, ev.IP, name)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			a.Log.WarnContext(ctx, "could not look up trusted users", "ip", ev.IP, "err", err)
		}
		return nil
	}
	return &t
}

// learnClientID completes the entry of a user who was trusted before the
// first login, so that from then on the client ID decides.
func (a *Agent) learnClientID(ctx context.Context, ev event.Event, t *store.Trusted) {
	id, err := identity.ParseClientID(ev.Identifier(event.IDClientID))
	if err != nil || t == nil || t.ClientID != "" {
		return
	}
	if err := a.Store.SetTrustedClientID(ctx, t.ID, id); err != nil {
		a.Log.WarnContext(ctx, "could not complete the trusted user", "ip", ev.IP, "err", err)
	}
}

// Handle evaluates one connection, records and notifies as the decision
// says. The service that asked refuses the user. If the bans could not be read and
// nothing else is enough to block, it returns an error instead of letting
// the user in, so that the service uses its own copy of the ban list.
func (a *Agent) Handle(ctx context.Context, ev event.Event) (score.Decision, error) {
	if ev.IP.IsLoopback() || ev.IP.Unmap().IsPrivate() {
		a.localIP.Do(func() {
			a.Log.WarnContext(ctx, "a user has a local IP. If your service is behind a proxy, it must send the IP of the visitor and not of the proxy", "ip", ev.IP, "service", ev.Service)
		})
	}
	if d, ok := a.cooldown(ctx, ev); ok {
		return d, nil
	}
	d, trusted, err := a.evaluate(ctx, ev)
	if err != nil && d.Action != score.Block {
		return d, err
	}

	a.learnClientID(ctx, ev, trusted)
	a.markSeen(ctx, ev)
	if d.Action != score.Allow {
		code := a.record(ctx, ev, d)
		if d.Action == score.Block {
			d.Code = code
		}
	}
	a.log(ctx, ev, d)
	if d.Action == score.Allow {
		return d, nil
	}
	if err := a.Notifier.Notify(ctx, ev, d); err != nil {
		a.Log.WarnContext(ctx, "notification failed", "ip", ev.IP, "err", err)
	}
	return d, nil
}

// log writes the decision to the log.
func (a *Agent) log(ctx context.Context, ev event.Event, d score.Decision) {
	what, level := "allow", slog.LevelDebug
	switch {
	case d.Trial:
		what, level = "would block, but let in because of trial mode", slog.LevelWarn
	case d.Action == score.Flag:
		what, level = "flagged", slog.LevelInfo
	case d.Action == score.Block:
		what, level = "blocking", slog.LevelWarn
	}
	if r := d.Back; r != nil {
		result := "let in"
		if d.Action == score.Block {
			result = "blocked"
		} else if d.Trial {
			result = "let in because of trial mode"
		}
		a.Log.WarnContext(ctx, r.Title(), "old_ip", r.Old.String(), "new_ip", r.New.String(),
			"banned", r.Ban(time.Now()), "evidence", strings.Join(r.Evidence, ", "),
			"result", result, "service", ev.Service, "score", d.Score)
		return
	}
	a.Log.Log(ctx, level, what, "ip", ev.IP, "service", ev.Service, "score", d.Score, "reasons", d.Reasons())
}

// Run starts the agent, serves the API if it is enabled, and blocks
// until ctx is canceled or the API fails. It closes the agent.
func (a *Agent) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	for _, s := range a.Services {
		a.Log.Info("protecting service", "name", s.Name, "port", s.Port, "protocol", s.Protocol)
	}
	names := make([]string, 0, len(a.Collectors))
	for _, c := range a.Collectors {
		names = append(names, c.Name())
	}
	a.Log.Info("pipeline ready",
		"collectors", names, "firewall", a.FirewallState != "",
		"flag_above", a.Scorer.FlagAbove, "block_above", a.Scorer.BlockAbove)

	if a.Trial {
		a.Log.Warn("trial mode: trapcat only reports and lets everybody in; set actions.trial to false to block")
	}

	var wg sync.WaitGroup
	if a.ServerBans != nil {
		wg.Go(func() { a.ServerBans.Run(ctx) })
	} else if err := a.forgetServerBans(ctx); err != nil {
		a.Log.Warn("could not remove the old bans from the server", "err", err)
	}
	if a.API.Enabled() {
		ln, err := a.listenAPI(ctx)
		if err != nil {
			return errors.Join(err, a.Close())
		}
		srv := &api.Server{Judge: a, Store: a.Store, Services: a.Services, Token: a.API.Token, Trial: a.Trial, Use: a.Use, Console: a.Console, Log: a.Log}
		if a.FirewallState != "" {
			srv.Firewall = a.firewall
		}
		wg.Go(func() {
			if err := srv.Serve(ctx, ln); err != nil {
				cancel(fmt.Errorf("api: %w", err))
			}
		})
	} else {
		a.Log.Warn("no connections to judge: the API is off; set api.listen and api.token to use it")
	}

	if a.Honeypot.Enabled() {
		ln, err := a.listen(ctx, a.Honeypot.Listen, "honeypot")
		if err != nil {
			return errors.Join(err, a.Close())
		}
		hp := &honeypot.Server{
			Store:       a.Store,
			Remember:    a.Honeypot.Ban,
			RememberFor: time.Duration(a.Honeypot.BanDays) * 24 * time.Hour,
			Banner:      a.Honeypot.Banner,
			Log:         a.Log,
		}
		wg.Go(func() {
			if err := hp.Serve(ctx, ln); err != nil {
				cancel(fmt.Errorf("honeypot: %w", err))
			}
		})
	}

	if a.FirewallState != "" {
		wg.Go(func() { a.watchFirewall(ctx, time.Minute) })
	}
	if r, ok := a.Notifier.(notify.Runner); ok {
		wg.Go(func() { r.Run(ctx) })
	}
	a.logLearning(ctx)
	wg.Go(func() { a.prune(ctx, pruneInterval) })
	a.watchLists(ctx, ListReloadInterval) // returns at once if there are no lists
	<-ctx.Done()
	wg.Wait() // requests still running need the store
	if err := a.Close(); err != nil {
		return err
	}
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// forgetServerBans removes bans that were read from the game server before
// server_bans was taken out of the config. Nobody would lift them otherwise.
func (a *Agent) forgetServerBans(ctx context.Context) error {
	bans, err := a.Store.Bans(ctx)
	if err != nil || !slices.ContainsFunc(bans, func(b store.Ban) bool { return b.Server }) {
		return err
	}
	return a.Store.SetServerBans(ctx, nil)
}

func (a *Agent) listenAPI(ctx context.Context) (net.Listener, error) {
	ln, err := a.listen(ctx, a.API.Listen, "api")
	if err != nil {
		return nil, err
	}
	a.Log.Info("API listening", "addr", ln.Addr().String())
	if ap, err := netip.ParseAddrPort(ln.Addr().String()); err == nil && !ap.Addr().IsLoopback() {
		a.Log.Warn("the API is reachable from other machines and is not encrypted; restrict it with a firewall", "addr", ap.String())
	}
	return ln, nil
}

// listen opens a TCP listener, labeling errors with what it is for.
func (a *Agent) listen(ctx context.Context, addr, what string) (net.Listener, error) {
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if what == "honeypot" {
		a.Log.Info("honeypot listening", "addr", ln.Addr().String())
	}
	return ln, nil
}

// Close releases the agent's resources, such as the database.
func (a *Agent) Close() error {
	if err := a.Store.Close(); err != nil {
		return fmt.Errorf("close store: %w", err)
	}
	return nil
}
