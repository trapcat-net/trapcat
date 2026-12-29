// Package config loads and validates the trapcat configuration file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Config is the whole trapcat configuration.
type Config struct {
	Use       string    `yaml:"use"` // what the admin window is for: game, app or server
	Protect   []Service `yaml:"protect"`
	Detection Detection `yaml:"detection"`
	Scoring   Scoring   `yaml:"scoring"`
	Actions   Actions   `yaml:"actions"`
	Storage   Storage   `yaml:"storage"`
	API       API       `yaml:"api"`
	Honeypot  Honeypot  `yaml:"honeypot"`

	ServerBans ServerBans `yaml:"server_bans"`
	Commands   Commands   `yaml:"commands"`

	// Unknown lists settings in the file that trapcat does not know,
	// usually typing mistakes. They have no effect.
	Unknown []string `yaml:"-"`
}

// Service is one port that trapcat protects.
type Service struct {
	Name     string `yaml:"name"`
	Port     int    `yaml:"port"`
	Protocol string `yaml:"protocol"` // "tcp" or "udp"
}

// Detection switches individual signals on or off.
type Detection struct {
	VPNCheck       bool   `yaml:"vpn_check"` // use the IP lists below
	SimilarNames   bool   `yaml:"similar_names"`
	BannedIPBlocks bool   `yaml:"banned_ip_blocks"` // a banned IP blocks on its own instead of flagging
	ListsDir       string `yaml:"lists_dir"`        // where downloaded lists are kept
	Lists          []List `yaml:"lists"`
	ProvidersURL   string `yaml:"providers_url"` // which internet provider owns which IPs; empty turns it off
}

// List is one downloadable list of IP ranges, such as VPN or Tor exits.
type List struct {
	Name   string   `yaml:"name"`   // short name, also the file name
	Weight int      `yaml:"weight"` // added to the risk score on a match
	URLs   []string `yaml:"urls"`   // https sources, combined into one list
}

// Path returns where the list is stored inside dir.
func (l List) Path(dir string) string {
	return filepath.Join(dir, l.Name+".txt")
}

// ProvidersPath returns where the table of internet providers is stored.
func (d Detection) ProvidersPath() string {
	return filepath.Join(d.ListsDir, "providers.tsv.gz")
}

// DefaultProvidersURL is public domain data (PDDL) by iptoasn.com.
const DefaultProvidersURL = "https://iptoasn.com/data/ip2asn-combined.tsv.gz"

// DefaultLists are the public lists trapcat uses unless the config
// names its own. VPN and datacenter lists: X4BNet/lists_vpn (MIT),
// built from IPLocate.io ASN data (CC BY-SA 4.0). Tor exits: the Tor Project.
//
// No list blocks on its own: the weights stay below the flag threshold,
// so they only tip the score when another signal, such as a ban, agrees.
func DefaultLists() []List {
	const x4b = "https://raw.githubusercontent.com/X4BNet/lists_vpn/main/output/"
	return []List{
		{Name: "vpn", Weight: 25, URLs: []string{x4b + "vpn/ipv4.txt", x4b + "vpn/ipv6.txt"}},
		{Name: "datacenter", Weight: 20, URLs: []string{x4b + "datacenter/ipv4.txt", x4b + "datacenter/ipv6.txt"}},
		{Name: "tor", Weight: 30, URLs: []string{"https://check.torproject.org/torbulkexitlist"}},
	}
}

// Scoring sets the risk-score thresholds (0-100).
type Scoring struct {
	FlagAbove  int `yaml:"flag_above"`  // notify admins only
	BlockAbove int `yaml:"block_above"` // block automatically
}

// Actions decides what trapcat does when it blocks or flags someone.
type Actions struct {
	Trial    bool   `yaml:"trial"`    // only report whom trapcat would block, and let everybody in
	Firewall string `yaml:"firewall"` // FirewallNone, or what `trapcat firewall` blocks banned IPs with
	// NeverBlock are IPs and networks that the firewall never blocks.
	NeverBlock []string `yaml:"never_block"`
	Notify     Notify   `yaml:"notify"`
}

// The values of actions.firewall.
const (
	FirewallNone     = "none"
	FirewallNFTables = "nftables" // Linux
	FirewallWindows  = "windows"
)

// NeverBlocked returns NeverBlock as networks. Validate reports what is
// not one.
func (a Actions) NeverBlocked() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range a.NeverBlock {
		if p, err := parseNetwork(s); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func parseNetwork(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	ip, err := netip.ParseAddr(s)
	if err != nil || ip.Zone() != "" {
		return netip.Prefix{}, errors.New("not an IP")
	}
	return netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()), nil
}

func (a Actions) validate() []error {
	var errs []error
	switch a.Firewall {
	case FirewallNone, FirewallNFTables, FirewallWindows:
	default:
		errs = append(errs, fmt.Errorf("actions.firewall must be nftables, windows or none, got %q", a.Firewall))
	}
	for _, s := range a.NeverBlock {
		if _, err := parseNetwork(s); err != nil {
			errs = append(errs, fmt.Errorf("actions.never_block: %q must be an IP or a network such as 203.0.113.0/24", s))
		}
	}
	return errs
}

// FirewallStatePath is where `trapcat firewall` tells the agent how it is going.
func (c Config) FirewallStatePath() string {
	return filepath.Join(filepath.Dir(c.Storage.Path), "firewall.json")
}

// Notify holds optional notification targets.
type Notify struct {
	DiscordWebhook string `yaml:"discord_webhook"`
}

// discordHosts are the hosts Discord serves webhooks from.
var discordHosts = map[string]bool{
	"discord.com": true, "discordapp.com": true, "ptb.discord.com": true, "canary.discord.com": true,
}

func (n Notify) validate() []error {
	if n.DiscordWebhook == "" {
		return nil
	}
	// Never include the URL in the error: it holds the webhook's secret token.
	u, err := url.Parse(n.DiscordWebhook)
	if err != nil || u.Scheme != "https" || !discordHosts[u.Host] || !strings.HasPrefix(u.Path, "/api/webhooks/") {
		return []error{errors.New("actions.notify.discord_webhook must be a Discord webhook URL (https://discord.com/api/webhooks/...)")}
	}
	return nil
}

// Storage is where trapcat keeps its local database.
type Storage struct {
	Path             string `yaml:"path"`
	KeepAttemptsDays int    `yaml:"keep_attempts_days"` // flagged and blocked users; 0 records none
	KeepSeenDays     int    `yaml:"keep_seen_days"`     // hashed client IDs, to recognize new users; 0 turns this off
}

// MinKeepSeenDays keeps users known for much longer than trapcat needs to
// learn who is a regular.
const MinKeepSeenDays = 30

// UseProviders reports whether the table of internet providers is needed.
func (c Config) UseProviders() bool {
	return c.Detection.ProvidersURL != ""
}

// Honeypot is a decoy port. Anyone who connects to it is recorded and,
// by default, remembered as suspicious. That is not a ban; the names of
// the settings are older than that.
type Honeypot struct {
	Listen  string `yaml:"listen"`   // IP:port, e.g. "0.0.0.0:2222"; empty turns it off
	Ban     bool   `yaml:"ban"`      // remember addresses that connect
	BanDays int    `yaml:"ban_days"` // how long; 0 means forever
	Banner  string `yaml:"banner"`   // optional text sent to make the port look real
	// BlockHours is how long the firewall blocks an address that connects. 0 is not at all.
	BlockHours int `yaml:"block_hours"`
}

// MaxBlockHours is the longest block that nobody decided on: 30 days.
const MaxBlockHours = 720

// BlockFor returns BlockHours as a duration, or 0 if the honeypot is off.
func (h Honeypot) BlockFor() time.Duration {
	if !h.Enabled() {
		return 0
	}
	return time.Duration(h.BlockHours) * time.Hour
}

// Enabled reports whether the honeypot should be served.
func (h Honeypot) Enabled() bool { return h.Listen != "" }

func (h Honeypot) validate() []error {
	if !h.Enabled() {
		return nil
	}
	var errs []error
	if ap, err := netip.ParseAddrPort(h.Listen); err != nil || ap.Port() == 0 {
		errs = append(errs, fmt.Errorf("honeypot.listen: %q must be IP:port, for example 0.0.0.0:2222", h.Listen))
	}
	if h.BanDays < 0 || h.BanDays > 3650 {
		errs = append(errs, fmt.Errorf("honeypot.ban_days: %d is out of range 0-3650", h.BanDays))
	}
	switch {
	case h.BlockHours < 0 || h.BlockHours > MaxBlockHours:
		errs = append(errs, fmt.Errorf("honeypot.block_hours: %d is out of range 0-%d", h.BlockHours, MaxBlockHours))
	case h.BlockHours > 0 && !h.Ban:
		errs = append(errs, errors.New("honeypot.block_hours needs honeypot.ban: true, which remembers the addresses"))
	case h.BanDays > 0 && h.BlockHours > h.BanDays*24:
		errs = append(errs, fmt.Errorf("honeypot.block_hours: %d is longer than ban_days, after which the address is forgotten", h.BlockHours))
	}
	if len(h.Banner) > 512 || !utf8.ValidString(h.Banner) {
		errs = append(errs, errors.New("honeypot.banner: must be text of at most 512 bytes"))
	}
	return errs
}

// API is the local HTTP API that services call when someone connects.
type API struct {
	Listen string `yaml:"listen"` // IP:port, e.g. "127.0.0.1:8787"; empty turns the API off
	Token  string `yaml:"token"`  // secret that callers send as a bearer token
}

// MinTokenLength is the shortest API token accepted.
const MinTokenLength = 32

// Enabled reports whether the API should be served.
func (a API) Enabled() bool { return a.Listen != "" }

// LocalAddr returns the IP:port that programs on this computer reach the
// API at. It differs from Listen for 0.0.0.0, which means every address.
func (a API) LocalAddr() (string, error) {
	ap, err := netip.ParseAddrPort(a.Listen)
	if err != nil {
		return "", err
	}
	if ap.Addr().IsUnspecified() {
		local := netip.AddrFrom4([4]byte{127, 0, 0, 1})
		if ap.Addr().Is6() {
			local = netip.IPv6Loopback()
		}
		ap = netip.AddrPortFrom(local, ap.Port())
	}
	return ap.String(), nil
}

func (a API) validate() []error {
	if !a.Enabled() {
		return nil
	}
	var errs []error
	if ap, err := netip.ParseAddrPort(a.Listen); err != nil || ap.Port() == 0 {
		errs = append(errs, fmt.Errorf("api.listen: %q must be IP:port, for example 127.0.0.1:8787", a.Listen))
	}
	// Never include the token itself in an error: errors end up in logs.
	if len(a.Token) < MinTokenLength {
		errs = append(errs, fmt.Errorf("api.token must be at least %d characters; create one with `openssl rand -hex 32`", MinTokenLength))
	}
	return errs
}

// Default returns a configuration with safe defaults.
func Default() Config {
	return Config{
		Use: UseGame,
		Detection: Detection{
			VPNCheck: true, SimilarNames: true,
			ListsDir: filepath.Join(DataDir, "lists"),
			Lists:    DefaultLists(),

			ProvidersURL: DefaultProvidersURL,
		},
		Scoring:  Scoring{FlagAbove: 50, BlockAbove: 80},
		Actions:  Actions{Firewall: FirewallNone},
		Honeypot: Honeypot{Ban: true, BanDays: 7},

		ServerBans: ServerBans{EverySeconds: 5, MySQL: MySQL{Address: "127.0.0.1:3306"}},

		Storage: Storage{Path: filepath.Join(DataDir, "trapcat.db"), KeepAttemptsDays: 30, KeepSeenDays: 180},
	}
}

// Load reads the YAML file at path on top of the defaults and validates it.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path) //nolint:gosec // G304: the admin chooses the config path on purpose
	if err != nil {
		return cfg, fmt.Errorf("read config: %w", err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.Unknown = unknownSettings(data)
	if err := cfg.Validate(); err != nil {
		return cfg, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return cfg, nil
}

// unknownField is how the YAML package reports a setting it cannot place.
var unknownField = regexp.MustCompile(`^(line \d+): field (.+) not found in type `)

// unknownSettings finds settings that do not exist, such as "line 12: flag_abvoe".
// They are not errors, because a config may be older than this build.
func unknownSettings(data []byte) []string {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var typeErr *yaml.TypeError
	if !errors.As(dec.Decode(new(Config)), &typeErr) {
		return nil
	}
	var out []string
	for _, e := range typeErr.Errors {
		// tcp_fingerprint was in the example config before Build 10.
		if m := unknownField.FindStringSubmatch(e); m != nil && m[2] != "tcp_fingerprint" {
			out = append(out, m[1]+": "+m[2])
		}
	}
	return out
}

// Validate checks that the configuration makes sense.
func (c Config) Validate() error {
	var errs []error
	if err := ValidUse(c.Use); err != nil {
		errs = append(errs, err)
	}
	if len(c.Protect) == 0 {
		errs = append(errs, errors.New("protect: list at least one service"))
	}
	seen := map[string]bool{}
	for i, s := range c.Protect {
		where := fmt.Sprintf("protect[%d]", i)
		if s.Name == "" {
			errs = append(errs, fmt.Errorf("%s: name is required", where))
		}
		if s.Port < 1 || s.Port > 65535 {
			errs = append(errs, fmt.Errorf("%s: port %d is out of range 1-65535", where, s.Port))
		}
		p := strings.ToLower(s.Protocol)
		if p != "tcp" && p != "udp" {
			errs = append(errs, fmt.Errorf("%s: protocol must be tcp or udp, got %q", where, s.Protocol))
		}
		key := fmt.Sprintf("%s/%d", p, s.Port)
		if seen[key] {
			errs = append(errs, fmt.Errorf("%s: %s is listed twice", where, key))
		}
		seen[key] = true
	}
	errs = append(errs, c.Detection.validate()...)
	sc := c.Scoring
	if sc.FlagAbove < 0 || sc.BlockAbove > 100 || sc.FlagAbove >= sc.BlockAbove {
		errs = append(errs, fmt.Errorf("scoring: need 0 <= flag_above < block_above <= 100, got %d and %d", sc.FlagAbove, sc.BlockAbove))
	}
	if c.Detection.BannedIPBlocks && sc.BlockAbove >= 100 {
		errs = append(errs, errors.New("detection.banned_ip_blocks: nothing can block while scoring.block_above is 100"))
	}
	errs = append(errs, c.Actions.validate()...)
	if c.Honeypot.BlockHours > 0 && c.Actions.Firewall == FirewallNone {
		errs = append(errs, errors.New("honeypot.block_hours needs actions.firewall"))
	}
	if c.Storage.Path == "" {
		errs = append(errs, errors.New("storage.path is required"))
	}
	if d := c.Storage.KeepAttemptsDays; d < 0 || d > 3650 {
		errs = append(errs, fmt.Errorf("storage.keep_attempts_days: %d is out of range 0-3650", d))
	}
	if d := c.Storage.KeepSeenDays; d != 0 && (d < MinKeepSeenDays || d > 3650) {
		errs = append(errs, fmt.Errorf("storage.keep_seen_days: %d must be 0 (off) or %d-3650", d, MinKeepSeenDays))
	}
	if c.UseProviders() {
		if u, err := url.Parse(c.Detection.ProvidersURL); err != nil || u.Scheme != "https" || u.Host == "" {
			errs = append(errs, fmt.Errorf("detection.providers_url: %q must be an https:// URL", c.Detection.ProvidersURL))
		}
		if c.Detection.ListsDir == "" {
			errs = append(errs, errors.New("detection.lists_dir is required for detection.providers_url"))
		}
	}
	errs = append(errs, c.Actions.Notify.validate()...)
	errs = append(errs, c.API.validate()...)
	errs = append(errs, c.Honeypot.validate()...)
	errs = append(errs, c.ServerBans.validate()...)
	errs = append(errs, c.Commands.validate()...)
	return errors.Join(errs...)
}

// listName keeps list names safe to use as file names.
var listName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func (d Detection) validate() []error {
	if !d.VPNCheck {
		return nil
	}
	var errs []error
	if d.ListsDir == "" {
		errs = append(errs, errors.New("detection.lists_dir is required when vpn_check is on"))
	}
	seen := map[string]bool{}
	for i, l := range d.Lists {
		where := fmt.Sprintf("detection.lists[%d]", i)
		if !listName.MatchString(l.Name) {
			errs = append(errs, fmt.Errorf("%s: name %q must be lowercase letters, digits, - or _", where, l.Name))
		}
		if seen[l.Name] {
			errs = append(errs, fmt.Errorf("%s: list %q is defined twice", where, l.Name))
		}
		seen[l.Name] = true
		if l.Weight < -100 || l.Weight > 100 {
			errs = append(errs, fmt.Errorf("%s: weight %d is out of range -100..100", where, l.Weight))
		}
		if len(l.URLs) == 0 {
			errs = append(errs, fmt.Errorf("%s: list at least one URL", where))
		}
		for _, raw := range l.URLs {
			if u, err := url.Parse(raw); err != nil || u.Scheme != "https" || u.Host == "" {
				errs = append(errs, fmt.Errorf("%s: %q must be an https:// URL", where, raw))
			}
		}
	}
	return errs
}
