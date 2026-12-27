// Package serverbans reads the bans that a game server makes with its own
// ban system, so that trapcat also recognizes those users when they come
// back. It never writes to the server's database or files.
package serverbans

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

// maxBans protects the memory from a query that returns the wrong table.
const maxBans = 500_000

// lastYear is the latest that a date can be.
const lastYear = 2200

// maxReason is how much of a reason is kept, in characters.
const maxReason = 200

// Result is what was read.
type Result struct {
	Bans    []store.Ban
	Skipped int // entries that have no usable IP address
}

// Source is where the bans are.
type Source interface {
	// Read returns all bans. changed is false if nothing can have changed
	// since the last call; the result is then empty.
	Read(ctx context.Context) (r Result, changed bool, err error)
	// String names the source for logs, without secrets.
	String() string
	Close() error
}

// Open returns the source that the config names.
func Open(cfg config.ServerBans) (Source, error) {
	if cfg.File != "" {
		return &file{path: cfg.File}, nil
	}
	return openMySQL(cfg.MySQL)
}

// Store is the part of store.Store that Follower needs.
type Store interface {
	SetServerBans(ctx context.Context, bans []store.Ban) error
}

// Follower keeps trapcat's copy of the server's bans up to date.
type Follower struct {
	open  func() (Source, error)
	every time.Duration
	store Store
	log   *slog.Logger
}

// New returns a follower. Call Run to start it.
func New(cfg config.ServerBans, st Store, log *slog.Logger) *Follower {
	return &Follower{
		open:  func() (Source, error) { return Open(cfg) },
		every: time.Duration(cfg.EverySeconds) * time.Second, store: st, log: log,
	}
}

// Run copies the bans whenever they change, until ctx is done. While they
// cannot be read, the last copy stays in force.
func (f *Follower) Run(ctx context.Context) {
	src, err := f.open()
	if err != nil {
		f.log.Error("cannot read the server's bans", "err", err)
		return
	}
	defer func() { _ = src.Close() }()
	t := time.NewTicker(f.every)
	defer t.Stop()
	var (
		seed   = maphash.MakeSeed()
		saved  uint64
		synced bool // whether saved is valid
		failed int
	)
	for {
		r, changed, err := src.Read(ctx)
		if sum := fingerprint(seed, r); err == nil && changed && (!synced || sum != saved) {
			if err = f.store.SetServerBans(ctx, r.Bans); err == nil {
				f.log.Info("the server's bans were read", "from", src.String(), "bans", len(r.Bans), "skipped_without_ip", r.Skipped)
				saved, synced = sum, true
			}
		}
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			// The first failure is often a file that is being written.
			if failed++; failed == 2 {
				f.log.Warn("cannot read the server's bans; the last copy stays in force", "from", src.String(), "err", err)
			}
		case failed >= 2:
			f.log.Info("the server's bans can be read again", "from", src.String())
			failed = 0
		default:
			failed = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func fingerprint(seed maphash.Seed, r Result) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
	for _, b := range r.Bans {
		_, _ = fmt.Fprintf(&h, "%s %d %d %q %q %q %q\n", b.IP, b.Created.Unix(), b.Expires.Unix(), b.Reason, b.By, b.Names, b.ClientIDs)
	}
	return h.Sum64()
}

// entry is one ban as the server has it.
type entry struct {
	ip, name, account, reason, by string
	created, expires              time.Time
}

var errNoIP = errors.New("no usable IP address")

// ban checks an entry. What cannot be used is left out, except the IP.
func (e entry) ban() (store.Ban, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(e.ip))
	// Servers write 0.0.0.0 or 255.255.255.255 when they do not know it.
	if err != nil || ip.Zone() != "" || ip.IsUnspecified() || ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return store.Ban{}, errNoIP
	}
	// A date like 9999-12-31 means forever, and cannot be stored.
	if e.expires.Year() > lastYear {
		e.expires = time.Time{}
	}
	if e.created.Year() > lastYear {
		e.created = time.Time{}
	}
	b := store.Ban{IP: ip.Unmap(), Reason: clean(e.reason), By: clean(e.by), Created: e.created, Expires: e.expires, Server: true}
	if name, err := identity.ParseName(clean(e.name)); err == nil {
		b.Names = []string{name}
	}
	if id, err := identity.ParseClientID(e.account); err == nil {
		b.ClientIDs = []identity.ClientID{id}
	}
	return b, nil
}

// clean makes text from the server safe to store and show.
func clean(s string) string {
	s = strings.ToValidUTF8(s, "?")
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !identity.Printable(string(r)) {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > maxReason {
		s = string(r[:maxReason])
	}
	return s
}

// add adds an entry to the result.
func (r *Result) add(e entry) error {
	if len(r.Bans)+r.Skipped >= maxBans {
		return fmt.Errorf("more than %d bans; is this the right table or file?", maxBans)
	}
	b, err := e.ban()
	if err != nil {
		r.Skipped++
		return nil
	}
	r.Bans = append(r.Bans, b)
	return nil
}
