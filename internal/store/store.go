// Package store keeps trapcat's local data: bans now, fingerprints later.
package store

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

// ErrNotFound is returned when a ban does not exist.
var ErrNotFound = errors.New("store: not found")

// Ban is one banned address.
type Ban struct {
	IP      netip.Addr
	Reason  string
	Created time.Time
	Expires time.Time // zero means the ban never expires
}

// Active reports whether the ban is still in force at time now.
func (b Ban) Active(now time.Time) bool {
	return b.Expires.IsZero() || now.Before(b.Expires)
}

// Store is where trapcat keeps its data. Implementations must be safe
// for concurrent use.
type Store interface {
	// AddBan creates or replaces the ban for b.IP.
	AddBan(ctx context.Context, b Ban) error
	// RemoveBan lifts the ban for ip. It returns ErrNotFound if there is none.
	RemoveBan(ctx context.Context, ip netip.Addr) error
	// Ban returns the active ban for ip, or ErrNotFound.
	Ban(ctx context.Context, ip netip.Addr) (Ban, error)
	// Bans returns all active bans.
	Bans(ctx context.Context) ([]Ban, error)
	// Close releases the store's resources.
	Close() error
}
