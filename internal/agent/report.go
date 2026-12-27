package agent

import (
	"net/netip"
	"slices"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/iplist"
	"github.com/trapcat-net/trapcat/internal/signals"
)

// networks knows who owns an address.
type networks struct {
	provider func(netip.Addr) (iplist.Provider, bool)
	lists    []*signals.IPList
}

// listed reports whether ip is on a VPN or similar list.
func (n networks) listed(ip netip.Addr) bool {
	return slices.ContainsFunc(n.lists, func(l *signals.IPList) bool { return l.Contains(ip) })
}

// describe returns what admins see about ip.
func (n networks) describe(ip netip.Addr) back.Network {
	out := back.Network{IP: identity.NetworkString(ip)}
	if p, ok := n.lookup(ip); ok {
		out.Provider, out.Country = p.Name, iplist.CountryName(p.Country)
	}
	for _, kind := range []struct{ list, name string }{{"vpn", "VPN"}, {"tor", "Tor"}, {"datacenter", "datacenter"}} {
		if slices.ContainsFunc(n.lists, func(l *signals.IPList) bool { return l.List() == kind.list && l.Contains(ip) }) {
			out.Kind = kind.name
			break
		}
	}
	return out
}

func (n networks) lookup(ip netip.Addr) (iplist.Provider, bool) {
	if n.provider == nil {
		return iplist.Provider{}, false
	}
	return n.provider(ip)
}

// report describes a banned user who came back, or returns nil if the
// evidence is not strong enough to say so.
func (a *Agent) report(ev event.Event, sigs []signals.Signal) *back.Report {
	name, _ := identity.ParseName(ev.Identifier(event.IDName))
	r, ok := signals.FindReturned(sigs, name)
	if !ok {
		return nil
	}
	out := &back.Report{
		Name: name, Banned: r.Names, Evidence: r.Evidence,
		Old: a.networks.describe(r.Ban.IP), New: a.networks.describe(ev.IP),
		BannedAt: r.Ban.Created, BannedBy: r.Ban.By, Reason: r.Ban.Reason,
	}
	out.New.IP = ev.IP.String() // the exact address, not the network
	// Worth showing even when it did not count for the score.
	theirs, ok1 := a.networks.lookup(r.Ban.IP)
	mine, ok2 := a.networks.lookup(ev.IP)
	if ok1 && ok2 && theirs.ASN == mine.ASN && !a.networks.listed(ev.IP) &&
		identity.Network(r.Ban.IP) != identity.Network(ev.IP) && !slices.Contains(out.Evidence, signals.SameProvider) {
		out.Evidence = append(out.Evidence, signals.SameProvider)
	}
	return out
}
