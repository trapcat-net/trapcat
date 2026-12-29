//go:build !linux && !windows

package firewall

import (
	"fmt"
	"net/netip"
)

// New returns the firewall for the config value actions.firewall.
func New(kind string) (Backend, error) {
	return nil, fmt.Errorf("actions.firewall: %s: %w; only Linux and Windows have one", kind, ErrOtherSystem)
}

func loggedIn() []netip.Addr { return nil }
