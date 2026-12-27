package signals

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestTrapped(t *testing.T) {
	m, ctx, ip := store.NewMemory(), context.Background(), netip.MustParseAddr("203.0.113.7")
	c := Trapped{Store: m}
	if sigs, err := c.Collect(ctx, event.Event{IP: ip}); err != nil || len(sigs) != 0 {
		t.Fatalf("got %+v %v", sigs, err)
	}
	_ = m.AddTrapped(ctx, store.Trapped{IP: ip, Last: time.Now()})
	sigs, err := c.Collect(ctx, event.Event{IP: ip})
	if err != nil || len(sigs) != 1 || sigs[0].Weight != TrappedWeight {
		t.Fatalf("got %+v %v", sigs, err)
	}
	if TrappedWeight > 50 || TrappedWeight+BannedIPWeight > 80 {
		t.Fatal("with the default thresholds it must not flag alone, or block with a shared IP")
	}
}
