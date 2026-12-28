package console

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/wire"
)

const (
	// serverTimeout is how long a game server may be silent before its
	// players no longer count as online.
	serverTimeout = 15 * time.Second
	// Limits, in case a script misbehaves.
	maxSessions = 32
	maxPlayers  = 5000
	// maxKicks is how many kicks one answer to a script holds. The others
	// follow with the next one.
	maxKicks = 5
)

// Player is somebody on a game server.
type Player struct {
	ID       int    // their number on the server; used again after they leave
	Serial   int    // tells them apart from others who had the same number
	Name     string // may be empty
	IP       netip.Addr
	ClientID identity.ClientID // empty until they log in

	kick string // what to tell them while they are being kicked
}

// session is one run of a script on a game server.
type session struct {
	id      string
	service string
	last    time.Time
	players map[int]Player
	panels  map[int]shown // by the number of the admin
}

// Kick tells a script to kick a player.
type Kick struct {
	ID, Serial int
	Message    string // for the player
}

// Sync takes a script's news about its players: who joined or changed, and
// the numbers of those who left. It returns the players to kick; they are
// returned again until the script says that they left.
//
// If trapcat does not know the session, for example after a restart, it
// ignores the news and returns the ID of a new session. The script must then
// send all players again.
func (c *Console) Sync(service, sessionID string, joined []Player, left []int) (string, []Kick) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for id, s := range c.sessions {
		if now.Sub(s.last) > serverTimeout {
			delete(c.sessions, id)
		}
	}
	s := c.sessions[sessionID]
	if s == nil || s.service != service {
		return c.newSession(service, now), nil
	}
	s.last = now
	for _, id := range left {
		delete(s.players, id)
		delete(s.panels, id)
	}
	for _, p := range joined {
		old, known := s.players[p.ID]
		if !known && len(s.players) >= maxPlayers {
			continue
		}
		if p.kick = ""; old.Serial == p.Serial {
			p.kick = old.kick
		}
		s.players[p.ID] = p
	}
	kicks := []Kick{}
	for _, p := range s.players {
		if p.kick != "" && len(kicks) < maxKicks {
			kicks = append(kicks, Kick{ID: p.ID, Serial: p.Serial, Message: p.kick})
		}
	}
	return s.id, kicks
}

// newSession needs c.mu.
func (c *Console) newSession(service string, now time.Time) string {
	if len(c.sessions) >= maxSessions {
		oldest := ""
		for id, s := range c.sessions {
			if oldest == "" || s.last.Before(c.sessions[oldest].last) {
				oldest = id
			}
		}
		delete(c.sessions, oldest)
	}
	raw := make([]byte, 8)
	_, _ = rand.Read(raw) // never fails
	id := hex.EncodeToString(raw)
	c.sessions[id] = &session{id: id, service: service, last: now, players: map[int]Player{}, panels: map[int]shown{}}
	return id
}

func (c *Console) player(sessionID string, id, serial int) (Player, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.sessions[sessionID]
	if s == nil {
		return Player{}, false
	}
	p, ok := s.players[id]
	return p, ok && p.Serial == serial
}

// kick makes the script kick a player.
func (c *Console) kick(t target, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.sessions[t.session]; s != nil {
		if p, ok := s.players[t.ID]; ok && p.Serial == t.Serial {
			p.kick = message
			s.players[t.ID] = p
		}
	}
}

// target is a player whom a command is about.
type target struct {
	Player
	session, service string
	seen             time.Time
}

func (t target) String() string { return fmt.Sprintf("%s (player %d)", orUnknown(t.Name), t.ID) }

func orUnknown(name string) string {
	if name == "" {
		return "a player without a name"
	}
	return name
}

// online returns the players that the caller can see, by server and number:
// in the game those on the same server, in a terminal all.
func (c *Console) online(from caller) []target {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []target{}
	for _, s := range c.sessions {
		if (from.session != "" && s.id != from.session) || c.now().Sub(s.last) > serverTimeout {
			continue
		}
		for _, p := range s.players {
			out = append(out, target{Player: p, session: s.id, service: s.service, seen: s.last})
		}
	}
	// A script that was just restarted has two sessions for some seconds.
	slices.SortFunc(out, func(a, b target) int { return b.seen.Compare(a.seen) })
	unique := out[:0]
	for _, t := range out {
		if !slices.ContainsFunc(unique, func(o target) bool {
			return o.session != t.session && o.service == t.service && o.ID == t.ID && o.Name == t.Name && o.IP == t.IP
		}) {
			unique = append(unique, t)
		}
	}
	slices.SortFunc(unique, func(a, b target) int {
		if n := strings.Compare(a.service, b.service); n != 0 {
			return n
		}
		return a.ID - b.ID
	})
	return unique
}

// Players returns everybody who is on a game server.
func (c *Console) Players() wire.Players {
	online := c.online(caller{})
	out := wire.Players{Connected: c.connected(), Players: make([]wire.Player, 0, len(online))}
	for _, t := range online {
		p := wire.Player{Ref: t.ref(), ID: t.ID, Server: t.service, Name: t.Name, IP: t.IP.String(), LoggedIn: t.ClientID != ""}
		if c.describe != nil {
			n := c.describe(t.IP)
			p.Provider, p.Country, p.Kind = n.Provider, n.Country, n.Kind
		}
		out.Players = append(out.Players, p)
	}
	return out
}

// ref names exactly this player, unlike a number or name that somebody else
// can have a moment later.
func (t target) ref() string { return fmt.Sprintf("#%d.%d@%s", t.ID, t.Serial, t.session) }

var isRef = regexp.MustCompile(`^#\d+\.\d+@[0-9a-f]+$`)

// connected reports whether any game server reports its players.
func (c *Console) connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.sessions {
		if c.now().Sub(s.last) <= serverTimeout {
			return true
		}
	}
	return false
}
