package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

// openStore opens the database at dbPath (storage.path in the config).
func openStore(ctx context.Context, dbPath string) (*store.SQLite, error) {
	return store.OpenSQLite(ctx, dbPath)
}

// parseIP accepts an IPv4 or IPv6 address.
func parseIP(s string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%q is not an IP address", s)
	}
	return ip.Unmap(), nil
}

// maxBan is the longest ban with an end, 100 years. The API has the same limit.
const maxBan = 100 * 365 * 24 * time.Hour

func errTooLong(s string) error {
	return fmt.Errorf("duration %q is too long; leave out --for to ban forever", s)
}

// parseDuration is time.ParseDuration plus a "d" suffix for days,
// so "7d" and "36h" both work. An empty string means forever (0).
// Longer than maxBan is refused: such an end cannot be stored.
func parseDuration(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		if n > int(maxBan/(24*time.Hour)) {
			return 0, errTooLong(s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q (use e.g. 30m, 12h or 7d)", s)
	}
	if d > maxBan {
		return 0, errTooLong(s)
	}
	return d, nil
}

func formatExpiry(b store.Ban) string {
	if b.Expires.IsZero() {
		return "never"
	}
	return b.Expires.UTC().Format("2006-01-02 15:04 UTC")
}

func formatCreated(b store.Ban) string {
	if b.Created.Unix() <= 0 {
		return "unknown"
	}
	return b.Created.UTC().Format(dateFormat)
}

func cmdBan(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "ban")
	reason := fs.String("reason", "", "why the user is banned")
	by := fs.String("by", "", "the admin who bans, shown to other admins")
	forDur := fs.String("for", "", "ban duration, e.g. 12h or 7d (default: forever)")
	who := addIdentityFlags(fs)
	fs.Usage = func() {
		fmt.Fprintln(e.stderr, "Usage: trapcat ban [--name NAME] [--client-id ID] [--reason TEXT] [--by ADMIN] [--for DURATION] [--config FILE] IP")
		fmt.Fprintln(e.stderr, "With a name or client ID, the user is also recognized on another IP.")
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
	d, err := parseDuration(*forDur)
	if err != nil {
		return err
	}
	b := store.Ban{IP: ip, Reason: *reason, By: *by, Created: time.Now()}
	if d > 0 {
		b.Expires = b.Created.Add(d)
	}
	if err := who.addTo(&b); err != nil {
		return err
	}

	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.AddBan(ctx, b); err != nil {
		return err
	}
	saved, err := s.Ban(ctx, ip)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "banned %s, expires: %s\n", saved.Range(), formatExpiry(saved))
	if saved.Outlasts(b) {
		fmt.Fprintln(e.stdout, "This IP was already banned for longer. To shorten a ban, unban it first.")
	}
	return nil
}

func cmdUnban(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "unban")
	fs.Usage = func() {
		fmt.Fprintln(e.stderr, "Usage: trapcat unban [--config FILE] IP")
		fs.PrintDefaults()
	}
	cfg, pos, err := loadConfig(fs, path, args, 1)
	if err != nil {
		return err
	}
	// Accept the "/64" that `trapcat bans` shows behind IPv6 networks.
	ip, err := parseIP(strings.TrimSuffix(pos[0], "/64"))
	if err != nil {
		return err
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	bans, err := s.Bans(ctx)
	if err != nil {
		return err
	}
	if err := s.RemoveBan(ctx, ip); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("%s is not banned", ip)
		}
		if errors.Is(err, store.ErrServerBan) {
			return fmt.Errorf("%s: %w", ip, err)
		}
		return err
	}
	fmt.Fprintf(e.stdout, "unbanned %s\n", identity.NetworkString(ip))
	if b, err := s.Ban(ctx, ip); err == nil && b.Server {
		fmt.Fprintln(e.stdout, "This IP is also banned on your server. Unban it there too.")
	}
	if others := store.SameUser(bans)[identity.NetworkString(ip)]; len(others) > 0 {
		fmt.Fprintf(e.stdout, "The same user is still banned on: %s\n", strings.Join(others, ", "))
	}
	return nil
}

func cmdBans(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "bans")
	fs.Usage = func() {
		fmt.Fprintln(e.stderr, "Usage: trapcat bans [--config FILE]")
		fs.PrintDefaults()
	}
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	bans, err := s.Bans(ctx)
	if err != nil {
		return err
	}
	if len(bans) == 0 {
		fmt.Fprintln(e.stdout, "no active bans")
		return nil
	}
	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "IP\tNAMES\tCLIENT IDS\tBANNED\tBY\tEXPIRES\tFROM\tREASON")
	for _, b := range bans {
		from := "Trapcat"
		if b.Server {
			from = "server"
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n", b.Range(), safe(strings.Join(b.Names, ", ")), len(b.ClientIDs),
			formatCreated(b), safe(b.By), formatExpiry(b), from, safe(b.Reason))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "\n%d active ban(s)\n", len(bans))
	return nil
}
