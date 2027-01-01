// Package setup writes a first config file for what trapcat is used for.
package setup

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/trapcat-net/trapcat/internal/config"
)

// Options are the choices of the person who sets trapcat up.
type Options struct {
	Use       string // config.UseGame, UseApp or UseServer
	Port      int    // of the service to protect; 0 is the usual one
	Protocol  string // "tcp" or "udp"; empty is the usual one
	DecoyPort int    // of the honeypot; 0 is off
	Lists     bool   // check VPN, datacenter and Tor lists
	Trial     bool   // only report
	Listen    string // of the API; empty is a free port on this computer only
	DataDir   string // for the database and the lists

	Firewall   string   // config.FirewallNone if empty
	NeverBlock []string // IPs that the firewall never blocks
}

// services are what is usually protected.
var services = map[string]config.Service{
	config.UseGame:   {Name: "game-server", Port: 40000, Protocol: "udp"},
	config.UseApp:    {Name: "website", Port: 443, Protocol: "tcp"},
	config.UseServer: {Name: "ssh", Port: 22, Protocol: "tcp"},
}

// Create writes a new config file with a new API token. It never replaces
// a file: the error is then os.ErrExist.
func Create(path string, o Options) error {
	if err := config.ValidUse(o.Use); err != nil {
		return err
	}
	svc := services[o.Use]
	if o.Port != 0 {
		svc.Port = o.Port
	}
	if o.Protocol != "" {
		svc.Protocol = o.Protocol
	}
	if o.DecoyPort < 0 || o.DecoyPort > 65535 {
		return fmt.Errorf("the decoy port %d is out of range 1-65535", o.DecoyPort)
	}
	if o.DecoyPort != 0 && o.DecoyPort == svc.Port && svc.Protocol == "tcp" {
		return fmt.Errorf("port %d is what you protect, so it cannot be the decoy port", svc.Port)
	}
	if o.Listen == "" {
		port, err := freePort(8787)
		if err != nil {
			return err
		}
		o.Listen = fmt.Sprintf("127.0.0.1:%d", port)
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // never fails

	text := render(o, svc, hex.EncodeToString(secret))
	cfg := config.Default()
	if err := yaml.Unmarshal([]byte(text), &cfg); err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	for _, dir := range []string{filepath.Dir(path), o.DataDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: the admin chooses the config path on purpose
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// freePort finds a port for the API on this computer, starting at first.
func freePort(first int) (int, error) {
	for port := first; port < first+10; port++ {
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))) //nolint:noctx // returns at once
		if err == nil {
			return port, ln.Close()
		}
	}
	return 0, fmt.Errorf("ports %d to %d are all in use, so there is none for the API", first, first+9)
}

func render(o Options, svc config.Service, token string) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("# Trapcat configuration, made by trapcat setup. Restart Trapcat after a change.")
	line("# All settings: https://github.com/trapcat-net/trapcat/blob/main/configs/trapcat.example.yaml")
	line("")
	line("use: %s", o.Use)
	line("")
	line("protect:")
	line("  - name: %s", svc.Name)
	line("    port: %d", svc.Port)
	line("    protocol: %s", svc.Protocol)
	line("")
	line("detection:")
	line("  vpn_check: %t       # check VPN, datacenter and Tor lists", o.Lists)
	line("  lists_dir: %s", quote(filepath.Join(o.DataDir, "lists")))
	line("")
	line("actions:")
	line("  trial: %t          # true: only report whom trapcat would block, and let everybody in", o.Trial)
	if o.Firewall != "" && o.Firewall != config.FirewallNone {
		line("  firewall: %s  # a ban blocks the IP on the whole computer; none turns it off", o.Firewall)
		quoted := make([]string, len(o.NeverBlock))
		for i, ip := range o.NeverBlock {
			quoted[i] = quote(ip)
		}
		line("  never_block: [%s]  # put your own IP here, so that you never lock yourself out", strings.Join(quoted, ", "))
	}
	line("")
	line("storage:")
	line("  path: %s", quote(filepath.Join(o.DataDir, "trapcat.db")))
	line("")
	line("# Your service and the admin window talk to Trapcat here. Keep the token secret.")
	line("api:")
	line("  listen: %s", quote(o.Listen))
	line("  token: %s", token)
	if o.DecoyPort != 0 {
		line("")
		line("# Decoy port: whoever connects is recorded, and counts as suspicious.")
		line("honeypot:")
		line("  listen: \"0.0.0.0:%d\"", o.DecoyPort)
		if o.Firewall != "" && o.Firewall != config.FirewallNone {
			line("  block_hours: 0     # for example 24: also block whoever connects for that long")
		}
	}
	return b.String()
}

// quote makes a YAML string. Backslashes stay as they are in single quotes.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

var useLine = regexp.MustCompile(`(?m)^use:[^\r\n]*`)

// SetUse changes what an existing config is used for and nothing else in it.
func SetUse(path, use string) error {
	if err := config.ValidUse(use); err != nil {
		return err
	}
	old, err := os.ReadFile(path) //nolint:gosec // G304: the admin chooses the config path on purpose
	if err != nil {
		return err
	}
	text := string(old)
	if at := useLine.FindStringIndex(text); at != nil {
		text = text[:at[0]] + "use: " + use + text[at[1]:]
	} else {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += "\nuse: " + use + "\n"
	}
	cfg := config.Default()
	if err := yaml.Unmarshal([]byte(text), &cfg); err != nil || cfg.Use != use {
		return fmt.Errorf("could not change %s; write \"use: %s\" into it yourself", path, use)
	}
	if text == string(old) {
		return nil
	}
	// Written in place, so that the file keeps its owner and permissions.
	return os.WriteFile(path, []byte(text), 0o600) //nolint:gosec // G703: see above
}
