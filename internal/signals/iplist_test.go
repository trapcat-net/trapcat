package signals

import (
	"context"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/iplist"
)

func set(t *testing.T, list string) *iplist.Set {
	t.Helper()
	s, _, err := iplist.Parse(strings.NewReader(list))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestIPListCollector(t *testing.T) {
	ctx := context.Background()
	c := NewIPList("vpn", 25, set(t, "10.0.0.0/8\n"))
	if c.Name() != "list:vpn" || c.List() != "vpn" || c.Len() != 1 {
		t.Fatalf("unexpected collector: %s %s %d", c.Name(), c.List(), c.Len())
	}

	sigs, err := c.Collect(ctx, event.Event{IP: netip.MustParseAddr("10.1.2.3")})
	if err != nil {
		t.Fatal(err)
	}
	if len(sigs) != 1 || sigs[0].Name != "vpn" || sigs[0].Weight != 25 || !strings.Contains(sigs[0].Reason, "vpn list") {
		t.Fatalf("unexpected signals: %+v", sigs)
	}
	if sigs, _ := c.Collect(ctx, event.Event{IP: netip.MustParseAddr("192.0.2.1")}); len(sigs) != 0 {
		t.Fatalf("IP outside the list should give no signal, got %+v", sigs)
	}
}

func TestIPListWithoutDataFindsNothing(t *testing.T) {
	c := NewIPList("tor", 30, nil)
	if sigs, err := c.Collect(context.Background(), event.Event{IP: netip.MustParseAddr("10.1.2.3")}); err != nil || len(sigs) != 0 {
		t.Fatalf("missing list should find nothing, got %v %v", sigs, err)
	}
}

func TestIPListReplaceWhileCollecting(t *testing.T) {
	ctx := context.Background()
	c := NewIPList("vpn", 25, set(t, "10.0.0.0/8\n"))
	ip := netip.MustParseAddr("192.0.2.1")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 500 {
				_, _ = c.Collect(ctx, event.Event{IP: ip})
			}
		}()
	}
	c.Replace(set(t, "192.0.2.0/24\n"))
	wg.Wait()
	if sigs, _ := c.Collect(ctx, event.Event{IP: ip}); len(sigs) != 1 {
		t.Fatal("replaced list should be used")
	}
}
