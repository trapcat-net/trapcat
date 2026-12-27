package signals

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
)

// TrappedWeight is low on purpose. A web page can make the browser of an
// honest user connect to the honeypot, so it must never flag on its own,
// nor block together with a banned IP. It only supports other signals.
const TrappedWeight = 20

// TrappedLookup is the part of store.Store that Trapped needs.
type TrappedLookup interface {
	Trapped(ctx context.Context, ip netip.Addr) (store.Trapped, error)
}

// Trapped is a Collector that reports addresses that connected to the
// honeypot.
type Trapped struct{ Store TrappedLookup }

// Name implements Collector.
func (Trapped) Name() string { return "honeypot" }

// Collect implements Collector.
func (c Trapped) Collect(ctx context.Context, ev event.Event) ([]Signal, error) {
	t, err := c.Store.Trapped(ctx, ev.IP)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []Signal{{
		Name: "honeypot", Weight: TrappedWeight,
		Evidence: "touched the honeypot",
		Reason:   "IP " + ev.IP.String() + " connected to the honeypot on " + t.Last.UTC().Format(time.DateOnly),
	}}, nil
}
