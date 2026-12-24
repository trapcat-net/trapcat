// Package store keeps trapcat's local data: bans now, fingerprints later.
package store

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

// ErrNotFound is returned when a ban does not exist.
var ErrNotFound = errors.New("store: not found")

// Ban is one banned address, and what is known about the person behind it.
type Ban struct {
	IP      netip.Addr
	Reason  string
	Created time.Time
	Expires time.Time // zero means the ban never expires

	Names     []string            // names the banned user was seen with
	ClientIDs []identity.ClientID // hashed client IDs of the banned user
}

// BannedName is a name that belongs to an active ban.
type BannedName struct {
	Name    string
	IP      netip.Addr // the ban it belongs to
	Reason  string
	Expires time.Time // zero means never
}

// Active reports whether the ban is still in force at time now.
func (b Ban) Active(now time.Time) bool {
	return b.Expires.IsZero() || now.Before(b.Expires)
}

// Store is where trapcat keeps its data. Implementations must be safe
// for concurrent use.
type Store interface {
	// AddBan creates or replaces the ban for b.IP. Names and client IDs
	// already known for an active ban are kept, and those in b are added.
	// It also deletes expired bans, so their data is not kept forever.
	AddBan(ctx context.Context, b Ban) error
	// RemoveBan lifts the ban for ip. It returns ErrNotFound if there is none.
	RemoveBan(ctx context.Context, ip netip.Addr) error
	// Ban returns the active ban for ip, or ErrNotFound.
	Ban(ctx context.Context, ip netip.Addr) (Ban, error)
	// BanByClientID returns the newest active ban with that client ID,
	// or ErrNotFound.
	BanByClientID(ctx context.Context, id identity.ClientID) (Ban, error)
	// BannedNames returns the names of all active bans.
	BannedNames(ctx context.Context) ([]BannedName, error)
	// Revision returns a number that changes whenever a ban is added or
	// removed, also by another process, so callers can cache bans.
	Revision(ctx context.Context) (int64, error)
	// Bans returns all active bans.
	Bans(ctx context.Context) ([]Ban, error)
	// Close releases the store's resources.
	Close() error
}
