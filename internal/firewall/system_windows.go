package firewall

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// New returns the firewall for the config value actions.firewall.
func New(kind string) (Backend, error) {
	if kind != "windows" {
		return nil, fmt.Errorf("actions.firewall: %s: %w; on Windows use windows", kind, ErrOtherSystem)
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	exe := filepath.Join(dir, "netsh.exe") // the full path, so no other program can take its place
	return &netsh{state: firewallOn, run: func(ctx context.Context, args ...string) error {
		cmd := exec.CommandContext(ctx, exe, append([]string{"advfirewall", "firewall"}, args...)...) //nolint:gosec // G204: fixed words and IPs
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("netsh %s: %w: %s", args[0], err, strings.Join(strings.Fields(string(out)), " "))
		}
		return nil
	}}, nil
}

// firewallOn returns an error if Windows ignores firewall rules on one of
// its kinds of networks.
func firewallOn() error {
	for _, profile := range []string{"PublicProfile", "StandardProfile", "DomainProfile"} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE,
			`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\`+profile, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		on, _, err := k.GetIntegerValue("EnableFirewall")
		_ = k.Close()
		if err == nil && on == 0 {
			return errors.New("the Windows firewall is turned off, so bans do not block; turn it on in Windows Security")
		}
	}
	return nil
}

// loggedIn returns nothing: Windows only knows the address that a remote
// desktop has in its own network.
func loggedIn() []netip.Addr { return nil }
