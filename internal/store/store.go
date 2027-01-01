// Package store keeps trapcat's local data: bans, attempts, and which client IDs were seen.
package store

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/identity"
)

// ErrNotFound is returned when a ban does not exist.
var ErrNotFound = errors.New("store: not found")

// ErrServerBan is returned when a ban cannot be lifted here, because it was
// made with the game server's own ban system.
var ErrServerBan = errors.New("this ban was made on your server, so unban it there")

// Ban is one banned address, and what is known about the person behind it.
// For IPv6 it covers the whole network of the address, see identity.Network,
// and stores return the first address of that network.
type Ban struct {
	IP      netip.Addr
	Reason  string
	Created time.Time // the start of 1970 if a ban from the server has no date
	Expires time.Time // zero means the ban never expires
	By      string    // the admin who banned, may be empty
	// Server says that the ban comes from the game server's own ban system.
	// It goes away when it is lifted there. The same IP can have such a ban
	// and one of trapcat's own.
	Server bool

	// Names and hashed client IDs that are banned too. When several people
	// were banned on one IP, theirs can end before the ban does.
	Names     []string
	ClientIDs []identity.ClientID
}

// BannedName is a name that belongs to an active ban.
type BannedName struct {
	Name    string
	IP      netip.Addr // the ban it belongs to
	Reason  string
	By      string
	Created time.Time
	Expires time.Time // zero means never
}

// Active reports whether the ban is still in force at time now.
func (b Ban) Active(now time.Time) bool {
	return b.Expires.IsZero() || now.Before(b.Expires)
}

// Range returns what the ban covers: an IP, or a /64 network for IPv6.
func (b Ban) Range() string { return identity.NetworkString(b.IP) }

// Outlasts reports whether b ends later than other. Two bans without an
// end do not outlast each other.
func (b Ban) Outlasts(other Ban) bool {
	if other.Expires.IsZero() {
		return false
	}
	return b.Expires.IsZero() || b.Expires.After(other.Expires)
}

// SameUser finds bans of one person on several IPs, by client ID. It
// returns the ranges of the other bans for the range of each ban.
func SameUser(bans []Ban) map[string][]string {
	byID := map[identity.ClientID][]string{}
	for _, b := range bans {
		for _, id := range b.ClientIDs {
			byID[id] = append(byID[id], b.Range())
		}
	}
	out := map[string][]string{}
	for _, ranges := range byID {
		for _, r := range ranges {
			for _, other := range ranges {
				if other != r && !slices.Contains(out[r], other) {
					out[r] = append(out[r], other)
				}
			}
		}
	}
	for _, others := range out {
		slices.Sort(others)
	}
	return out
}

// key returns the address that a ban on ip is stored under.
func key(ip netip.Addr) netip.Addr { return identity.Network(ip).Addr() }

// Attempt is a user who was flagged or blocked. The same user trying
// again from the same IP raises Tries instead of adding an attempt.
type Attempt struct {
	ID       int64
	IP       netip.Addr
	Service  string
	Name     string            // may be empty
	ClientID identity.ClientID // may be empty
	Action   string            // "flag", "block" or "trial", of the last try
	Score    int               // of the last try
	Reasons  []string          // of the last try
	First    time.Time
	Last     time.Time
	Tries    int
	Code     string       // for appeals, stays the same for the same user
	Back     *back.Report // set if the last try was a banned player coming back
}

// ActionTrial is the Action of a user who would have been refused if
// trapcat was not in trial mode.
const ActionTrial = "trial"

// actionBlock is the Action of a user who was refused, and may have been
// given the code.
const actionBlock = "block"

// MaxAttempts is how many attempts are kept. The oldest are dropped, so
// a flood of connections cannot fill the disk.
const MaxAttempts = 10_000

// sameVisit is how long after a check without a client ID a check with
// one still belongs to the same visit, because the user logged in.
const sameVisit = 10 * time.Minute

// Store is where trapcat keeps its data. Implementations must be safe
// for concurrent use.
type Store interface {
	// AddBan adds one of trapcat's own bans, so it ignores b.Server.
	// It bans b.IP and the names and client IDs in b until b.Expires.
	// It never shortens a ban that is there: the later end counts, for
	// the IP and for each name and client ID on its own. Reason and
	// creation time are replaced. It also deletes expired bans, so their
	// data is not kept forever. Users it bans by client ID, or by IP and
	// name, are no longer trusted.
	AddBan(ctx context.Context, b Ban) error
	// RemoveBan lifts the ban for ip, and forgets that it connected to the
	// honeypot. It returns ErrNotFound if there is neither, or ErrServerBan
	// if there is only a ban from the game server.
	RemoveBan(ctx context.Context, ip netip.Addr) error
	// SetServerBans replaces all bans from the game server's own ban system.
	SetServerBans(ctx context.Context, bans []Ban) error
	// Ban returns the active ban for ip, or ErrNotFound. Trapcat's own ban
	// comes before one from the game server.
	Ban(ctx context.Context, ip netip.Addr) (Ban, error)
	// BanNear returns the newest active ban on one of identity.Neighbors,
	// or ErrNotFound.
	BanNear(ctx context.Context, ip netip.Addr) (Ban, error)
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
	// RecordAttempt saves an attempt made at a.Last and returns its code.
	// ID, First, Tries and Code are worked out by the store.
	RecordAttempt(ctx context.Context, a Attempt) (code string, err error)
	// Attempts returns the latest attempts, newest first.
	Attempts(ctx context.Context, limit int) ([]Attempt, error)
	// Attempt returns one attempt, or ErrNotFound.
	Attempt(ctx context.Context, id int64) (Attempt, error)
	// AttemptByCode returns the attempt with an appeal code as somebody
	// typed it, or ErrNotFound.
	AttemptByCode(ctx context.Context, code string) (Attempt, error)
	// DeleteAttempts forgets attempts last made before the given time.
	DeleteAttempts(ctx context.Context, before time.Time) error
	// FirstSeen returns when a client ID was first seen, or ErrNotFound.
	FirstSeen(ctx context.Context, id identity.ClientID) (time.Time, error)
	// MarkSeen remembers that a client ID was seen.
	MarkSeen(ctx context.Context, id identity.ClientID, at time.Time) error
	// SeenSince returns the oldest first visit, or ErrNotFound.
	SeenSince(ctx context.Context) (time.Time, error)
	// DeleteSeen forgets client IDs last seen before the given time.
	DeleteSeen(ctx context.Context, before time.Time) error
	// UserBansSince returns active bans made since then on a user whose
	// name or client ID is known. SQLite leaves out those two fields.
	UserBansSince(ctx context.Context, since time.Time) ([]Ban, error)
	// AddTrusted trusts a user. It returns ErrNotIdentified if too little
	// is known about them.
	AddTrusted(ctx context.Context, t Trusted) error
	// FindTrusted returns the entry for a user, or ErrNotFound. Everything
	// but the IP may be empty.
	FindTrusted(ctx context.Context, id identity.ClientID, ip netip.Addr, name string) (Trusted, error)
	// TrustedUsers returns all trusted users, newest first.
	TrustedUsers(ctx context.Context) ([]Trusted, error)
	// SetTrustedClientID adds the client ID to an entry that has none.
	SetTrustedClientID(ctx context.Context, id int64, client identity.ClientID) error
	// RemoveTrusted stops trusting a user. It returns ErrNotFound if there
	// is no such entry.
	RemoveTrusted(ctx context.Context, id int64) error
	// AddTrapped remembers an address that connected to the honeypot.
	AddTrapped(ctx context.Context, t Trapped) error
	// Trapped returns what is remembered about ip, or ErrNotFound.
	Trapped(ctx context.Context, ip netip.Addr) (Trapped, error)
	// TrappedSince returns who connected to the honeypot since then, newest
	// first, and at most 20,000 of them.
	TrappedSince(ctx context.Context, since time.Time) ([]Trapped, error)
	// DeleteTrapped forgets addresses that expired.
	DeleteTrapped(ctx context.Context) error
	// Close releases the store's resources.
	Close() error
}
