package signals

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/iplist"
	"github.com/trapcat-net/trapcat/internal/store"
)

// Weights for users who were never seen before. A banned user who
// changes IP, name and client ID at once looks like one. Honest new
// users do too, so together these flag but never block.
const (
	NewUserWeight      = 5
	AfterBanWeight     = 25
	SameProviderWeight = 25
)

// SameProvider is the evidence that a user has the internet provider of a
// banned one.
const SameProvider = "same provider"

const (
	// newFor is how long after the first visit a user counts as new, so
	// connecting a second time does not clear the suspicion.
	newFor = 24 * time.Hour
	// afterBan is how soon after a ban a first visit is suspicious.
	afterBan = 30 * time.Minute
	// providerWindow is how long the provider of a banned user is watched.
	providerWindow = 24 * time.Hour
	// Learning is how long trapcat must have known users before it
	// calls anyone new. Until then every regular would look new.
	Learning = 7 * 24 * time.Hour
)

// SeenLookup is the part of store.Store that Newcomer needs.
type SeenLookup interface {
	FirstSeen(ctx context.Context, id identity.ClientID) (time.Time, error)
	SeenSince(ctx context.Context) (time.Time, error)
	UserBansSince(ctx context.Context, since time.Time) ([]store.Ban, error)
	NearLookup
}

// Newcomer is a Collector that looks at users whose client ID is new:
// did they appear right after a ban, or from a banned user's provider?
// It says nothing about users without a client ID.
type Newcomer struct {
	Store    SeenLookup
	Provider func(netip.Addr) (iplist.Provider, bool)
	// Listed reports whether an IP is on a VPN or similar list. Its
	// provider then says nothing about the person.
	Listed func(netip.Addr) bool
}

// Name implements Collector.
func (Newcomer) Name() string { return "newcomer" }

// Collect implements Collector.
func (c Newcomer) Collect(ctx context.Context, ev event.Event) ([]Signal, error) {
	id, err := identity.ParseClientID(ev.Identifier(event.IDClientID))
	if err != nil {
		return nil, nil //nolint:nilerr // without an ID nobody can be recognized as new
	}
	first, err := c.Store.FirstSeen(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		first = ev.Time
	} else if err != nil {
		return nil, err
	}
	if ev.Time.Sub(first) >= newFor {
		return nil, nil
	}
	since, err := c.Store.SeenSince(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if first.Sub(since) < Learning {
		return nil, nil
	}

	sigs := []Signal{{Name: "new_user", Weight: NewUserWeight, Reason: "client ID was never seen before today", Evidence: "new account"}}
	bans, err := c.Store.UserBansSince(ctx, first.Add(-providerWindow))
	if err != nil {
		return sigs, err
	}
	if s, ok := joinedAfter(first, bans); ok {
		sigs = append(sigs, s)
	}
	// Next to a banned network the provider is the same anyway, and
	// counting it twice would block an honest new user.
	if _, err := c.Store.BanNear(ctx, ev.IP); !errors.Is(err, store.ErrNotFound) {
		return sigs, err
	}
	if s, ok := c.sameProvider(ev.IP, first, bans); ok {
		sigs = append(sigs, s)
	}
	return sigs, nil
}

// joinedAfter looks for the last ban before the first visit.
func joinedAfter(first time.Time, bans []store.Ban) (Signal, bool) {
	var last store.Ban
	for _, b := range bans {
		if !b.Created.After(first) && b.Created.After(last.Created) {
			last = b
		}
	}
	gap := first.Sub(last.Created)
	if last.Created.IsZero() || gap > afterBan {
		return Signal{}, false
	}
	return Signal{
		Name: "joined_after_ban", Weight: AfterBanWeight,
		Reason:   fmt.Sprintf("first seen %d min after the %s", int(gap.Minutes()), describeBan(last.IP, last.Reason)),
		Evidence: "joined right after the ban", Ban: &Match{Ban: last},
	}, true
}

func (c Newcomer) sameProvider(ip netip.Addr, first time.Time, bans []store.Ban) (Signal, bool) {
	if c.Listed(ip) {
		return Signal{}, false
	}
	mine, ok := c.Provider(ip)
	if !ok {
		return Signal{}, false
	}
	for _, b := range bans {
		// The same network is what the ban list looks at already.
		if b.Created.After(first) || identity.Network(b.IP) == identity.Network(ip) {
			continue
		}
		if theirs, ok := c.Provider(b.IP); ok && theirs.ASN == mine.ASN {
			return Signal{
				Name: "same_provider", Weight: SameProviderWeight,
				Reason: fmt.Sprintf("new user on the same internet provider (%s, AS%d) as a recent %s",
					mine.Name, mine.ASN, describeBan(b.IP, b.Reason)),
				Evidence: SameProvider, Ban: &Match{Ban: b},
			}, true
		}
	}
	return Signal{}, false
}
