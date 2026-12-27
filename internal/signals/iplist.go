package signals

import (
	"context"
	"fmt"
	"net/netip"
	"sync/atomic"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/iplist"
)

// IPList is a Collector that reports when the connecting IP is on a list
// of ranges, such as VPN, datacenter or Tor exit addresses. The list can
// be replaced while trapcat runs, for example after an update.
type IPList struct {
	list   string
	weight int
	set    atomic.Pointer[iplist.Set]
}

// NewIPList returns a collector for the list called name. set may be nil
// until the list has been downloaded; an empty collector finds nothing.
func NewIPList(name string, weight int, set *iplist.Set) *IPList {
	l := &IPList{list: name, weight: weight}
	l.set.Store(set)
	return l
}

func (l *IPList) Name() string { return "list:" + l.list }

// List returns the list name, e.g. "vpn".
func (l *IPList) List() string { return l.list }

// Replace swaps in a new version of the list.
func (l *IPList) Replace(set *iplist.Set) { l.set.Store(set) }

// Contains reports whether ip is on the list.
func (l *IPList) Contains(ip netip.Addr) bool { return l.set.Load().Contains(ip) }

// Len returns the number of ranges currently loaded.
func (l *IPList) Len() int { return l.set.Load().Len() }

func listEvidence(list string) string {
	switch list {
	case "vpn":
		return "uses a VPN"
	case "tor":
		return "uses Tor"
	case "datacenter":
		return "uses a datacenter IP"
	default:
		return "on the " + list + " list"
	}
}

func (l *IPList) Collect(_ context.Context, ev event.Event) ([]Signal, error) {
	if !l.Contains(ev.IP) {
		return nil, nil
	}
	return []Signal{{
		Name:     l.list,
		Weight:   l.weight,
		Reason:   fmt.Sprintf("IP %s is on the %s list", ev.IP, l.list),
		Evidence: listEvidence(l.list),
	}}, nil
}
