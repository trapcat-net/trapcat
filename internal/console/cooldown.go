package console

import (
	"net/netip"
	"slices"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

const (
	defaultCooldown = 5 * time.Minute
	maxCooldown     = 24 * time.Hour
	maxCooldowns    = 10_000
)

// Cooldown keeps a player out for a short time. It is not a ban: it says
// nothing about whether the player comes back later, and a restart of
// trapcat ends it.
type Cooldown struct {
	IP       netip.Addr // for IPv6 the first address of the network
	ClientID identity.ClientID
	Name     string
	By       string
	Reason   string
	Until    time.Time
}

// Cooldown returns the cooldown of a user. Their account or their IP is
// enough; byAccount says which one it was.
func (c *Console) Cooldown(ip netip.Addr, id identity.ClientID) (cd Cooldown, byAccount, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for _, cd := range c.cooldowns {
		if now.Before(cd.Until) && id != "" && cd.ClientID == id {
			return cd, true, true
		}
	}
	for _, cd := range c.cooldowns {
		if now.Before(cd.Until) && cd.IP == networkAddr(ip) {
			return cd, false, true
		}
	}
	return Cooldown{}, false, false
}

// cool adds a cooldown. It replaces an earlier one of the same player.
func (c *Console) cool(cd Cooldown) {
	cd.IP = networkAddr(cd.IP)
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.cooldowns = slices.DeleteFunc(c.cooldowns, func(o Cooldown) bool {
		return !now.Before(o.Until) || (o.IP == cd.IP && o.Name == cd.Name) || (cd.ClientID != "" && o.ClientID == cd.ClientID)
	})
	if len(c.cooldowns) >= maxCooldowns {
		c.cooldowns = c.cooldowns[1:]
	}
	c.cooldowns = append(c.cooldowns, cd)
}

// endCooldowns ends those that match and returns how many there were.
func (c *Console) endCooldowns(match func(Cooldown) bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	now, n := c.now(), 0
	c.cooldowns = slices.DeleteFunc(c.cooldowns, func(cd Cooldown) bool {
		active, end := now.Before(cd.Until), match(cd)
		if active && end {
			n++
		}
		return !active || end
	})
	return n
}

func networkAddr(ip netip.Addr) netip.Addr { return identity.Network(ip).Addr() }
