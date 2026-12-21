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
		return nil, err
	}
	w := b.Weight
	if w == 0 {
		w = BannedIPWeight
	}
	reason := fmt.Sprintf("IP %s is on the ban list", ev.IP)
	if ban.Reason != "" {
		reason += " (" + ban.Reason + ")"
	}
	return []Signal{{Name: "banned_ip", Weight: w, Reason: reason}}, nil
}
