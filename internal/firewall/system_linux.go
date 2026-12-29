package firewall

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// New returns the firewall for the config value actions.firewall.
func New(kind string) (Backend, error) {
	if kind != "nftables" {
		return nil, fmt.Errorf("actions.firewall: %s: %w; on Linux use nftables", kind, ErrOtherSystem)
	}
	nft, err := exec.LookPath("nft")
	if err != nil {
		return nil, errors.New("the program nft is missing; install the package nftables")
	}
	return nftables{nft}, nil
}

type nftables struct{ nft string }

func (n nftables) run(ctx context.Context, script string, args ...string) error {
	cmd := exec.CommandContext(ctx, n.nft, args...) //nolint:gosec // G204: the arguments are fixed
	cmd.Stdin = strings.NewReader(script)
	var out bytes.Buffer
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
		return fmt.Errorf("nft: %w: %s", err, first)
	}
	return nil
}

func (n nftables) Apply(ctx context.Context, b Blocks) error {
	return n.run(ctx, nftScript(b, time.Now()), "-f", "-")
}

func (n nftables) Working(ctx context.Context) error {
	return n.run(ctx, "", "list", "chain", "inet", "trapcat", "incoming")
}

func (n nftables) Clear(ctx context.Context) error { return n.run(ctx, nftClear, "-f", "-") }

// sessions is where systemd keeps who is logged in.
var sessions = "/run/systemd/sessions"

// loggedIn returns where people are logged in from, for example with SSH.
// Whoever only tries passwords is not among them.
func loggedIn() []netip.Addr {
	files, _ := filepath.Glob(filepath.Join(sessions, "*"))
	var out []netip.Addr
	for _, name := range files {
		f, err := os.Open(name) //nolint:gosec // G304: files of the system
		if err != nil {
			continue // logged out meanwhile
		}
		for sc := bufio.NewScanner(f); sc.Scan(); {
			if host, ok := strings.CutPrefix(sc.Text(), "REMOTE_HOST="); ok {
				if ip, err := netip.ParseAddr(strings.Trim(host, `"`)); err == nil {
					out = append(out, ip)
				}
			}
		}
		_ = f.Close()
	}
	return out
}
