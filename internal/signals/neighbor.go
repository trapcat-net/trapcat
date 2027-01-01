package signals

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
)

// NeighborWeight is for an IPv6 address next to a banned network. A router
// that asks for a new network often gets one from the same block, but the
// block can also belong to several homes, so this alone does nothing.
const NeighborWeight = 30

// NearLookup is the part of store.Store that Neighbor needs.
type NearLookup interface {
	BanLookup
	BanNear(ctx context.Context, ip netip.Addr) (store.Ban, error)
}

// Neighbor is a Collector that looks for bans in the same IPv6 block.
type Neighbor struct {
	Bans NearLookup
	// Listed reports whether an IP is on a VPN or similar list. Strangers
	// share the networks there.
	Listed func(netip.Addr) bool
}

// Name implements Collector.
func (Neighbor) Name() string { return "neighbor" }

// Collect implements Collector.
func (c Neighbor) Collect(ctx context.Context, ev event.Event) ([]Signal, error) {
	if c.Listed(ev.IP) {
		return nil, nil
	}
	// On a banned network this would add to the ban itself, and an IP alone
	// must not block.
	if _, err := c.Bans.Ban(ctx, ev.IP); !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	ban, err := c.Bans.BanNear(ctx, ev.IP)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []Signal{{
		Name: "near_banned_ip", Weight: NeighborWeight,
		Reason:   fmt.Sprintf("IP %s is next to the %s", ev.IP, describeBan(ban.IP, ban.Reason)),
		Evidence: "IP next to the banned one", Ban: &Match{Ban: ban},
	}}, nil
}
