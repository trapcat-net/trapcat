// Package firewall blocks banned IPs on the whole computer. It follows the
// ban list, so a ban blocks and an unban opens again, wherever they are made.
//
// It runs as a program of its own (trapcat firewall), because changing the
// firewall needs rights that the agent, which talks to the network, should
// not have.
package firewall

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

const (
	// interval is how often the ban list is looked at. An unchanged one
	// costs almost nothing.
	interval = time.Second
	// checkInterval is how often to look whether the blocks are still there:
	// other programs may empty the firewall.
	checkInterval = 10 * time.Second
	// reportInterval is how often the state is written without a change.
	reportInterval = 20 * time.Second
	// stopTime is how long opening everything again may take at the end.
	stopTime = 30 * time.Second
)

// ErrOtherSystem is returned for a firewall that this system does not have.
var ErrOtherSystem = errors.New("this firewall is not for this system")

// Blocks are the networks to block, and until when. A zero time is forever.
type Blocks map[netip.Prefix]time.Time

// Backend is the firewall of the system.
type Backend interface {
	// Apply blocks exactly these and opens everything else that it blocked before.
	Apply(ctx context.Context, b Blocks) error
	// Working returns an error if what Apply did has no effect any more.
	Working(ctx context.Context) error
	// Clear opens everything again.
	Clear(ctx context.Context) error
}

// Store is where the bans are read from.
type Store interface {
	Revision(ctx context.Context) (int64, error)
	Bans(ctx context.Context) ([]store.Ban, error)
	TrappedSince(ctx context.Context, since time.Time) ([]store.Trapped, error)
	TrustedUsers(ctx context.Context) ([]store.Trusted, error)
}

// Follower keeps the firewall the same as the ban list.
type Follower struct {
	Store   Store
	Backend Backend
	// DecoyFor is how long somebody who touched the decoy port is blocked. 0 is not at all.
	DecoyFor time.Duration
	// Never are the networks an admin never wants to be blocked.
	Never []netip.Prefix
	// Trial blocks nobody.
	Trial bool
	// StatePath is the file that tells the agent how it is going.
	StatePath string
	Log       *slog.Logger

	bans     []store.Ban
	revision int64
	read     bool                    // whether bans were read
	admins   map[netip.Addr]struct{} // who was logged in on the server
	applied  Blocks                  // nil until the firewall was set
	logged   Blocks                  // what the log says is blocked
	broken   error                   // why what was applied has no effect
	refused  map[netip.Prefix]string // what is not blocked, and why
	problem  string

	loggedIn func() []netip.Addr // for tests; nil asks the system
	own      func() []netip.Addr
}

// Plan returns what to block now, and what is banned but must stay open.
func (f *Follower) Plan(ctx context.Context) (Blocks, map[netip.Prefix]string, error) {
	rev, err := f.Store.Revision(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !f.read || rev != f.revision {
		bans, err := f.Store.Bans(ctx)
		if err != nil {
			return nil, nil, err
		}
		f.bans, f.revision, f.read = bans, rev, true
	}
	now := time.Now()
	var trapped []store.Trapped
	if f.DecoyFor > 0 {
		if trapped, err = f.Store.TrappedSince(ctx, now.Add(-f.DecoyFor)); err != nil {
			return nil, nil, err
		}
	}
	trusted, err := f.Store.TrustedUsers(ctx)
	if err != nil {
		return nil, nil, err
	}
	keep := f.open(trusted)

	blocks, refused := Blocks{}, map[netip.Prefix]string{}
	add := func(ip netip.Addr, until time.Time) {
		n := identity.Network(ip)
		if why := keep.why(n); why != "" {
			refused[n] = why
			return
		}
		if old, ok := blocks[n]; ok && (old.IsZero() || !until.IsZero() && until.Before(old)) {
			return // the longer one counts
		}
		blocks[n] = until
	}
	for _, b := range f.bans {
		if b.Active(now) {
			add(b.IP, b.Expires)
		}
	}
	for _, t := range trapped {
		until := t.Last.Add(f.DecoyFor)
		if !t.Expires.IsZero() && t.Expires.Before(until) {
			until = t.Expires
		}
		if now.Before(until) {
			add(t.IP, until)
		}
	}
	return blocks, refused, nil
}

// open returns what must never be blocked.
func (f *Follower) open(trusted []store.Trusted) openList {
	if f.loggedIn == nil {
		f.loggedIn = loggedIn
	}
	if f.own == nil {
		f.own = ownAddresses
	}
	if f.admins == nil {
		f.admins = map[netip.Addr]struct{}{}
	}
	for _, ip := range f.loggedIn() {
		f.admins[ip.Unmap().WithZone("")] = struct{}{} // also after they log out
	}
	var l openList
	for _, p := range f.Never {
		l.add(p, "it is in actions.never_block")
	}
	for ip := range f.admins {
		l.add(netip.PrefixFrom(ip, ip.BitLen()), "an admin is or was logged in on the server from there")
	}
	for _, t := range trusted {
		if t.IP.IsValid() {
			l.add(identity.Network(t.IP), "a trusted user has it")
		}
	}
	for _, ip := range f.own() {
		ip = ip.Unmap().WithZone("")
		l.add(netip.PrefixFrom(ip, ip.BitLen()), "it is this computer")
	}
	return l
}

// Run follows the ban list until ctx is done, and then opens everything.
func (f *Follower) Run(ctx context.Context) error {
	if len(f.Never) == 0 {
		f.Log.Warn("actions.never_block is empty: put your own IP there, so that you can never lock yourself out")
	}
	if f.Trial {
		f.Log.Warn("trial mode: the firewall blocks nobody")
	}
	var checked, reported time.Time
	t := time.NewTicker(interval)
	defer t.Stop()
	for ctx.Err() == nil {
		check := time.Since(checked) >= checkInterval
		if check {
			checked = time.Now()
		}
		changed, err := f.sync(ctx, check)
		if ctx.Err() != nil {
			break
		}
		if problem := text(err); problem != f.problem {
			if changed = true; err != nil {
				f.Log.Error("the firewall does not work", "err", err)
			} else {
				f.Log.Info("the firewall works again")
			}
			f.problem = problem
		}
		if changed || time.Since(reported) >= reportInterval {
			reported = time.Now()
			f.report()
		}
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTime)
	defer cancel()
	err := f.Backend.Clear(stop)
	f.applied, f.logged, f.problem = nil, nil, "it is stopped"
	f.report()
	if err == nil {
		f.Log.Info("the firewall is open again for everybody")
	}
	return err
}

// sync brings the firewall up to date. It reports whether something changed.
func (f *Follower) sync(ctx context.Context, check bool) (bool, error) {
	blocks, refused, err := f.Plan(ctx)
	if err != nil {
		return false, err
	}
	for n, why := range refused {
		if f.refused[n] != why {
			f.Log.Warn("not blocked on the firewall", "ip", show(n), "why", why)
		}
	}
	f.refused = refused
	if f.Trial {
		blocks = Blocks{}
	}
	again := false
	if check && f.applied != nil {
		if err := f.Backend.Working(ctx); err != nil {
			f.applied, again = nil, true
		} else {
			f.broken = nil
		}
	}
	if f.applied != nil && maps.EqualFunc(f.applied, blocks, time.Time.Equal) {
		return false, f.broken
	}
	if err := f.Backend.Apply(ctx, blocks); err != nil {
		f.applied = nil // try again
		return false, err
	}
	f.logChange(blocks)
	wasBroken := f.broken != nil
	f.applied, f.broken = blocks, f.Backend.Working(ctx)
	if again && !wasBroken && f.broken == nil {
		f.Log.Warn("another program removed the blocks from the firewall; they are back")
	}
	return true, f.broken
}

func (f *Follower) logChange(now Blocks) {
	const most = 20 // lines for one change
	n := 0
	line := func(what string, p netip.Prefix, attrs ...any) {
		if n++; n <= most {
			f.Log.Info(what, append([]any{"ip", show(p)}, attrs...)...)
		}
	}
	for _, p := range now.sorted() {
		if until, ok := f.logged[p]; !ok || !until.Equal(now[p]) {
			line("blocked on the firewall", p, "until", untilText(now[p]))
		}
	}
	for _, p := range f.logged.sorted() {
		if _, ok := now[p]; !ok {
			line("open again on the firewall", p)
		}
	}
	if n > most {
		f.Log.Info("and more on the firewall", "changes", n-most)
	}
	f.logged = now
}

func (b Blocks) sorted() []netip.Prefix {
	return slices.SortedFunc(maps.Keys(b), func(a, c netip.Prefix) int { return a.Addr().Compare(c.Addr()) })
}

func untilText(t time.Time) string {
	if t.IsZero() {
		return "forever"
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

func show(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
