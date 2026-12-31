package store

import (
	"net/netip"

	"github.com/trapcat-net/trapcat/internal/identity"
)

const (
	// fairShare is how many attempts one network keeps when there are too
	// many. Somebody who tries thousands of names must not push out the
	// attempts, and appeal codes, of everybody else.
	fairShare = 100
	// dropAtOnce is how many attempts go when there are too many, so that
	// not every new one has to look through the whole list.
	dropAtOnce = 100
)

// crowded returns which n of the attempts to drop, by index. ips are their
// addresses, oldest attempt first.
func crowded(ips []netip.Addr, n int) map[int]bool {
	networks := make([]netip.Prefix, len(ips))
	count := map[netip.Prefix]int{}
	for i, ip := range ips {
		networks[i] = identity.Network(ip)
		count[networks[i]]++
	}
	drop := map[int]bool{}
	for i, network := range networks {
		if len(drop) < n && count[network] > fairShare {
			drop[i] = true
			count[network]--
		}
	}
	for i := range ips {
		if len(drop) < n {
			drop[i] = true
		}
	}
	return drop
}
