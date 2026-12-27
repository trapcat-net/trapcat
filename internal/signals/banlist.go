package signals

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
)

// BannedIPWeight is the default weight of a direct ban-list match. It is
// kept below the default block threshold on purpose: IPs are shared
// (CGNAT, mobile networks), so an IP match alone flags but never blocks.
const BannedIPWeight = 60

// BannedIPBlockWeight makes a ban-list match block on its own, for admins
// who prefer that (detection.banned_ip_blocks).
const BannedIPBlockWeight = 100

// ErrBans means that the bans could not be read. Without them trapcat
// cannot tell who is banned, so an "allow" would mean nothing.
var ErrBans = errors.New("cannot read the bans")

// BanLookup is the part of store.Store that BanList needs.
type BanLookup interface {
	Ban(ctx context.Context, ip netip.Addr) (store.Ban, error)
}

// BanList is a Collector that checks the connecting IP against the ban list.
type BanList struct {
	Bans   BanLookup
	Weight int // 0 means BannedIPWeight
}

func (b BanList) Name() string { return "banlist" }

func (b BanList) Collect(ctx context.Context, ev event.Event) ([]Signal, error) {
	ban, err := b.Bans.Ban(ctx, ev.IP)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBans, err)
	}
	w := b.Weight
	if w == 0 {
		w = BannedIPWeight
	}
	reason := fmt.Sprintf("IP %s is on the ban list", ev.IP)
	if r := ban.Range(); r != ban.IP.String() {
		reason = fmt.Sprintf("IP %s is in the banned network %s", ev.IP, r)
	}
	if ban.Reason != "" {
		reason += " (" + ban.Reason + ")"
	}
	return []Signal{{Name: "banned_ip", Weight: w, Reason: reason, Evidence: "same IP", Ban: &Match{Ban: ban}}}, nil
}
