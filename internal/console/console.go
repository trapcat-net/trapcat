// Package console carries out the commands that admins type in the game, in
// the admin window or in a terminal, such as "tcban Tom cheating". It knows
// who is on the game servers, because their scripts report it.
package console

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

// Store is the part of store.Store that commands need.
type Store interface {
	AddBan(ctx context.Context, b store.Ban) error
	RemoveBan(ctx context.Context, ip netip.Addr) error
	Ban(ctx context.Context, ip netip.Addr) (store.Ban, error)
	BanByClientID(ctx context.Context, id identity.ClientID) (store.Ban, error)
	Bans(ctx context.Context) ([]store.Ban, error)
	Attempts(ctx context.Context, limit int) ([]store.Attempt, error)
	FindTrusted(ctx context.Context, id identity.ClientID, ip netip.Addr, name string) (store.Trusted, error)
}

// Console is safe for concurrent use.
type Console struct {
	store    Store
	log      *slog.Logger
	admins   []identity.ClientID
	trial    bool
	describe func(netip.Addr) back.Network
	now      func() time.Time

	mu        sync.Mutex
	sessions  map[string]*session
	cooldowns []Cooldown
	dialogs   int // number of the last dialog of a panel
}

// Options are the settings of a Console.
type Options struct {
	Admins   []identity.ClientID           // accounts that may use commands in the game
	Trial    bool                          // trapcat refuses nobody, so commands say so
	Describe func(netip.Addr) back.Network // who owns an address
}

// New returns a console without any players.
func New(st Store, log *slog.Logger, opts Options) *Console {
	return &Console{
		store: st, log: log, admins: opts.Admins, trial: opts.Trial, describe: opts.Describe,
		now: time.Now, sessions: map[string]*session{},
	}
}

// refusal is an error that the admin who typed the command should read.
type refusal string

func (r refusal) Error() string { return string(r) }

// caller is who typed a command.
type caller struct {
	by      string  // shown to other admins
	session string  // the game server they play on, or "" for a terminal
	player  *Player // themselves in the game, or nil
}

// Run carries out a command from a terminal and returns the answer, and
// whether it worked.
func (c *Console) Run(ctx context.Context, line string) (string, bool) {
	return c.run(ctx, caller{by: "terminal"}, line)
}

// RunInGame carries out a command that a player typed. The game server can
// vouch that they are an admin; otherwise their account must be in the config.
func (c *Console) RunInGame(ctx context.Context, sessionID string, id, serial int, vouched bool, line string) (string, bool) {
	from, refused := c.inGame(ctx, sessionID, id, serial, vouched, line)
	if refused != "" {
		return refused, false
	}
	if word, rest := cut(line); strings.EqualFold(strings.TrimPrefix(word, "/"), "tc") {
		return c.panelInChat(ctx, sessionID, id, serial, vouched, rest)
	}
	return c.run(ctx, from, line)
}

// inGame returns the player who typed a command, or why they may not.
func (c *Console) inGame(ctx context.Context, sessionID string, id, serial int, vouched bool, line string) (from caller, refused string) {
	p, ok := c.player(sessionID, id, serial)
	if !ok {
		return caller{}, "Trapcat does not know you yet. Try again in a few seconds."
	}
	if !vouched && !c.isAdmin(p.ClientID) {
		c.log.WarnContext(ctx, "command refused: not an admin", "by", p.Name, "ip", p.IP, "command", line)
		return caller{}, "You may not use this command."
	}
	return caller{by: p.Name, session: sessionID, player: &p}, ""
}

func (c *Console) isAdmin(id identity.ClientID) bool {
	return id != "" && slices.Contains(c.admins, id)
}

func (c *Console) run(ctx context.Context, from caller, line string) (string, bool) {
	if !identity.Printable(line) {
		return "The command contains characters that are not text.", false
	}
	word, rest := cut(line)
	name := strings.ToLower(strings.TrimPrefix(word, "/"))
	i := slices.IndexFunc(commands, func(cmd command) bool { return cmd.name == name })
	if name == "tc" {
		return "The panel works only in the game.", false
	}
	if i < 0 {
		return "Unknown command. Type tchelp to see all commands.", false
	}
	cmd := commands[i]
	if cmd.terminal && from.player != nil {
		return "This command works only in the terminal.", false
	}
	answer, err := cmd.do(ctx, c, from, rest)
	return c.finish(ctx, from, line, answer, err)
}

// finish writes a command to the log and returns what to tell the admin.
func (c *Console) finish(ctx context.Context, from caller, line, answer string, err error) (string, bool) {
	var no refusal
	switch {
	case err == nil:
		c.log.InfoContext(ctx, "command", "by", from.by, "command", line)
		return answer, true
	case errors.As(err, &no):
		return no.Error(), false
	default:
		c.log.ErrorContext(ctx, "command failed", "by", from.by, "command", line, "err", err)
		return "Database error, see the Trapcat log.", false
	}
}
