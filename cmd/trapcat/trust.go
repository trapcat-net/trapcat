package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

const dateFormat = "2006-01-02 15:04 UTC"

func usageOf(e env, fs *flag.FlagSet, lines ...string) func() {
	return func() {
		for _, l := range lines {
			fmt.Fprintln(e.stderr, l)
		}
		fs.PrintDefaults()
	}
}

// findCode returns the attempt with an appeal code.
func findCode(ctx context.Context, s store.Store, code string) (store.Attempt, error) {
	a, err := s.AttemptByCode(ctx, code)
	if errors.Is(err, store.ErrNotFound) {
		return a, fmt.Errorf("no attempt has the code %s; it may be mistyped or too old", safe(code))
	}
	return a, err
}

// ownBan returns the ban on the user's own client ID, or false.
func ownBan(ctx context.Context, s store.Store, id identity.ClientID) (store.Ban, bool, error) {
	if id == "" {
		return store.Ban{}, false, nil
	}
	b, err := s.BanByClientID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return b, false, nil
	}
	return b, err == nil, err
}

func howToUnban(b store.Ban) string {
	if b.Server {
		return "unban " + b.IP.String() + " on your server"
	}
	return "trapcat unban " + b.IP.String()
}

func cmdAppeal(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "appeal")
	fs.Usage = usageOf(e, fs, "Usage: trapcat appeal [--config FILE] CODE",
		"Shows why the user with this appeal code was blocked.")
	cfg, pos, err := loadConfig(fs, path, args, 1)
	if err != nil {
		return err
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	a, err := findCode(ctx, s, pos[0])
	if err != nil {
		return err
	}
	ban, banned, err := ownBan(ctx, s, a.ClientID)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	name := "unknown"
	if a.Name != "" {
		name = safe(a.Name)
	}
	fmt.Fprintf(w, "Name:\t%s\n", name)
	fmt.Fprintf(w, "IP:\t%s\n", a.IP)
	fmt.Fprintf(w, "Service:\t%s\n", safe(a.Service))
	fmt.Fprintf(w, "Decision:\t%s, %d / 100\n", strings.ToUpper(a.Action), a.Score)
	fmt.Fprintf(w, "Tries:\t%d, last on %s\n", a.Tries, a.Last.UTC().Format(dateFormat))
	if err := w.Flush(); err != nil {
		return err
	}
	if a.Back != nil {
		fmt.Fprintln(e.stdout)
		printReport(e, *a.Back, time.Now())
	}
	fmt.Fprintln(e.stdout, "\nReasons:")
	for _, r := range a.Reasons {
		fmt.Fprintf(e.stdout, "  %s\n", safe(r))
	}
	if banned {
		fmt.Fprintf(e.stdout, "\nThis user is banned themselves. To let them in: %s\n", howToUnban(ban))
	} else {
		fmt.Fprintf(e.stdout, "\nTo let them in from now on: trapcat trust %s\n", a.Code)
	}
	return nil
}

func cmdTrust(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "trust")
	note := fs.String("note", "", "why the user is trusted")
	who := addIdentityFlags(fs)
	fs.Usage = usageOf(e, fs, "Usage: trapcat trust [--note TEXT] [--config FILE] CODE",
		"       trapcat trust --client-id ID [--name NAME] [--note TEXT] [--config FILE]",
		"Lets a user in from now on, unless they are banned themselves.")
	want := 1
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if *who.clientID != "" {
		want = 0
	}
	if len(pos) != want || (want == 1 && *who.name != "") {
		fs.Usage()
		return errUsage
	}
	cfg, _, err := loadConfig(fs, path, nil, 0)
	if err != nil {
		return err
	}
	t := store.Trusted{Note: *note, Created: time.Now()}
	if want == 0 {
		var b store.Ban
		if err := who.addTo(&b); err != nil {
			return err
		}
		t.ClientID = b.ClientIDs[0]
		if len(b.Names) > 0 {
			t.Name = b.Names[0]
		}
	}

	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if want == 1 {
		a, err := findCode(ctx, s, pos[0])
		if err != nil {
			return err
		}
		t.ClientID, t.IP, t.Name = a.ClientID, a.IP, a.Name
	}
	ban, banned, err := ownBan(ctx, s, t.ClientID)
	if err != nil {
		return err
	}
	if banned {
		return fmt.Errorf("this user is banned themselves; to let them in: %s", howToUnban(ban))
	}
	if err := s.AddTrusted(ctx, t); err != nil {
		if errors.Is(err, store.ErrNotIdentified) {
			return errors.New("too little is known about this user: a client ID or a name is needed")
		}
		return err
	}
	if t.Name != "" {
		fmt.Fprintf(e.stdout, "trusted %s\n", safe(t.Name))
	} else {
		fmt.Fprintln(e.stdout, "trusted this user")
	}
	if t.ClientID == "" {
		fmt.Fprintln(e.stdout, "Their client ID is not known yet. Until Trapcat sees it, they are recognized by this name on this IP.")
	}
	return nil
}

func cmdTrusted(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "trusted")
	fs.Usage = usageOf(e, fs, "Usage: trapcat trusted [--config FILE]")
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	users, err := s.TrustedUsers(ctx)
	if err != nil {
		return err
	}
	if len(users) == 0 {
		fmt.Fprintln(e.stdout, "no trusted users")
		return nil
	}
	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tIP\tCLIENT ID\tSINCE\tNOTE")
	for _, t := range users {
		ip, known := "", "not known yet"
		if t.IP.IsValid() {
			ip = identity.NetworkString(t.IP)
		}
		if t.ClientID != "" {
			known = "known"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\n", t.ID, safe(t.Name), ip, known, t.Created.UTC().Format(dateFormat), safe(t.Note))
	}
	return w.Flush()
}

func cmdUntrust(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "untrust")
	fs.Usage = usageOf(e, fs, "Usage: trapcat untrust [--config FILE] ID", "ID is the number that trapcat trusted shows.")
	cfg, pos, err := loadConfig(fs, path, args, 1)
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil {
		return fmt.Errorf("%s is not a number from trapcat trusted", safe(pos[0]))
	}
	s, err := openStore(ctx, cfg.Storage.Path)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.RemoveTrusted(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("there is no trusted user with the ID %d", id)
		}
		return err
	}
	fmt.Fprintf(e.stdout, "no longer trusted: %d\n", id)
	return nil
}
