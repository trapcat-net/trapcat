package signals

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

// Weights of identity matches with the default thresholds in mind.
//
// A client ID belongs to one person, so a match blocks on its own. Names
// are shared by honest people, so a name match never even flags on its
// own; it blocks when the user also comes from a banned IP.
const (
	ClientIDWeight    = 90
	SameNameWeight    = 35
	SimilarNameWeight = 25
)

// BannedClientID is the name of the signal for a banned client ID.
const BannedClientID = "banned_client_id"

// IdentityLookup is the part of store.Store that Identity needs.
type IdentityLookup interface {
	BanByClientID(ctx context.Context, id identity.ClientID) (store.Ban, error)
	BannedNames(ctx context.Context) ([]store.BannedName, error)
	Revision(ctx context.Context) (int64, error)
}

// Identity is a Collector that compares the user's client ID and name
// with those of banned users.
type Identity struct {
	bans    IdentityLookup
	similar bool

	mu     sync.Mutex
	loaded bool
	rev    int64
	names  []preparedName // replaced, never changed, so readers need no lock
}

type preparedName struct {
	store.BannedName
	prepared identity.Name
}

// NewIdentity returns an identity collector. With similar off, names
// must be the same to match.
func NewIdentity(bans IdentityLookup, similar bool) *Identity {
	return &Identity{bans: bans, similar: similar}
}

// Name implements Collector.
func (c *Identity) Name() string { return "identity" }

// Collect implements Collector. If one of the two checks fails, the
// result of the other is still returned along with the error.
func (c *Identity) Collect(ctx context.Context, ev event.Event) ([]Signal, error) {
	byID, idErr := c.clientID(ctx, ev.Identifier(event.IDClientID))
	byName, nameErr := c.name(ctx, ev)
	err := errors.Join(idErr, nameErr)
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrBans, err)
	}
	return append(byID, byName...), err
}

func (c *Identity) clientID(ctx context.Context, raw string) ([]Signal, error) {
	id, err := identity.ParseClientID(raw)
	if err != nil {
		return nil, nil //nolint:nilerr // missing or placeholder IDs identify nobody
	}
	ban, err := c.bans.BanByClientID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []Signal{{
		Name: BannedClientID, Weight: ClientIDWeight,
		Reason:   "client ID belongs to a banned user, " + describeBan(ban.IP, ban.Reason),
		Evidence: "same account", Ban: &Match{Ban: ban},
	}}, nil
}

func (c *Identity) name(ctx context.Context, ev event.Event) ([]Signal, error) {
	raw, err := identity.ParseName(ev.Identifier(event.IDName))
	if err != nil {
		return nil, nil //nolint:nilerr // without a usable name there is nothing to compare
	}
	banned, err := c.bannedNames(ctx)
	if err != nil {
		return nil, err
	}
	name := identity.PrepareName(raw)
	best, found := identity.Different, store.BannedName{}
	for _, b := range banned {
		if !b.Expires.IsZero() && !ev.Time.Before(b.Expires) {
			continue
		}
		if m := identity.Compare(name, b.prepared); m > best {
			best, found = m, b.BannedName
			if m == identity.Same {
				break
			}
		}
	}
	where := describeBan(found.IP, found.Reason)
	match := &Match{Name: found.Name, Ban: store.Ban{
		IP: found.IP, Reason: found.Reason, By: found.By, Created: found.Created, Expires: found.Expires, Names: []string{found.Name},
	}}
	switch {
	case best == identity.Same:
		return []Signal{{
			Name: "banned_name", Weight: SameNameWeight,
			Reason:   fmt.Sprintf("name %q is the same as banned user %q, %s", raw, found.Name, where),
			Evidence: "same name", Ban: match,
		}}, nil
	case best == identity.Similar && c.similar:
		return []Signal{{
			Name: "similar_name", Weight: SimilarNameWeight,
			Reason:   fmt.Sprintf("name %q is similar to banned user %q, %s", raw, found.Name, where),
			Evidence: "similar name", Ban: match,
		}}, nil
	}
	return nil, nil
}

// describeBan names the ban by its IP, which is what `trapcat unban` needs.
func describeBan(addr netip.Addr, reason string) string {
	ip := identity.NetworkString(addr)
	if reason == "" {
		return "ban on " + ip
	}
	return fmt.Sprintf("ban on %s (%s)", ip, reason)
}

// bannedNames returns the prepared names, loading them again only when
// the bans changed.
func (c *Identity) bannedNames(ctx context.Context) ([]preparedName, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Read the revision before the names: if a ban is added in between,
	// the next call sees a newer revision and loads again.
	rev, err := c.bans.Revision(ctx)
	if err != nil {
		return nil, err
	}
	if c.loaded && rev == c.rev {
		return c.names, nil
	}
	names, err := c.bans.BannedNames(ctx)
	if err != nil {
		return nil, err
	}
	prepared := make([]preparedName, 0, len(names))
	for _, n := range names {
		prepared = append(prepared, preparedName{BannedName: n, prepared: identity.PrepareName(n.Name)})
	}
	c.names, c.rev, c.loaded = prepared, rev, true
	return prepared, nil
}
