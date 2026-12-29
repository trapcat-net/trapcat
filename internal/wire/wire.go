// Package wire holds the JSON types that the API and its clients share.
package wire

import (
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
)

// Attempt is a user who was flagged or blocked.
type Attempt struct {
	ID      int64     `json:"id"`
	IP      string    `json:"ip"`
	Service string    `json:"service"`
	Name    string    `json:"name"`   // may be empty
	Action  string    `json:"action"` // flag, block or trial, of the last try
	Score   int       `json:"score"`
	Reasons []string  `json:"reasons"`
	First   time.Time `json:"first"`
	Last    time.Time `json:"last"`
	Tries   int       `json:"tries"`
	Code    string    `json:"code"` // for appeals

	Back *back.Report `json:"back,omitempty"` // set if the last try was a banned player coming back
}

// Attempts is the answer to GET /v1/attempts.
type Attempts struct {
	Attempts []Attempt `json:"attempts"`
}

// Ban is an active ban.
type Ban struct {
	IP        string     `json:"ip"`
	Range     string     `json:"range"` // what is banned: the IP, or a /64 network for IPv6
	Reason    string     `json:"reason"`
	Names     []string   `json:"names"`
	ClientIDs int        `json:"client_ids"` // how many are known
	SameUser  []string   `json:"same_user"`  // other bans of the same person, by client ID
	Created   time.Time  `json:"created"`
	Expires   *time.Time `json:"expires"` // null means never
	BannedBy  string     `json:"banned_by"`
	Server    bool       `json:"server"` // made with the game server's own ban system, and only lifted there
}

// Bans is the answer to GET /v1/bans.
type Bans struct {
	Trial bool   `json:"trial,omitempty"` // trapcat is in trial mode: nobody should be refused
	Use   string `json:"use,omitempty"`   // what trapcat is used for: game, app or server
	Bans  []Ban  `json:"bans"`

	Firewall *Firewall `json:"firewall,omitempty"` // only if actions.firewall is on
}

// Firewall tells whether banned IPs are blocked on the whole computer.
type Firewall struct {
	Blocked int    `json:"blocked"` // how many IPs and networks
	Problem string `json:"problem"` // why it does not work, or empty
}

// BanRequest is the body of POST /v1/bans. Give either IP or AttemptID.
type BanRequest struct {
	IP              string            `json:"ip,omitempty"`
	AttemptID       int64             `json:"attempt_id,omitempty"` // ban the user of this attempt
	Reason          string            `json:"reason,omitempty"`
	BannedBy        string            `json:"banned_by,omitempty"`        // the admin, shown to other admins
	DurationSeconds int64             `json:"duration_seconds,omitempty"` // 0 means forever
	Identifiers     map[string]string `json:"identifiers,omitempty"`
}

// BanResult is the answer to POST /v1/bans.
type BanResult struct {
	IP      string     `json:"ip"`
	Range   string     `json:"range"`   // what is banned: the IP, or a /64 network for IPv6
	Expires *time.Time `json:"expires"` // null means never; later than asked if there was a longer ban
	Ignored []string   `json:"ignored"` // identifiers that could not be used, and why
}

// Trusted is a user whom an admin vouches for.
type Trusted struct {
	ID       int64     `json:"id"`
	IP       string    `json:"ip"`        // may be empty
	Name     string    `json:"name"`      // may be empty
	ClientID bool      `json:"client_id"` // whether it is known
	Note     string    `json:"note"`
	Created  time.Time `json:"created"`
}

// TrustedUsers is the answer to GET /v1/trusted.
type TrustedUsers struct {
	Trusted []Trusted `json:"trusted"`
}

// TrustRequest is the body of POST /v1/trusted. Give either AttemptID or
// ClientID.
type TrustRequest struct {
	AttemptID int64  `json:"attempt_id,omitempty"` // trust the user of this attempt
	ClientID  string `json:"client_id,omitempty"`
	Name      string `json:"name,omitempty"` // shown to admins, only with ClientID
	Note      string `json:"note,omitempty"`
}

// Player is somebody on a game server.
type Player struct {
	Ref      string `json:"ref"`    // names exactly this player in a command, also if two have the same name
	ID       int    `json:"id"`     // their number on the server
	Server   string `json:"server"` // the service from the config
	Name     string `json:"name"`   // may be empty
	IP       string `json:"ip"`
	Provider string `json:"provider"`  // internet provider, may be empty
	Country  string `json:"country"`   // where the address is registered, may be empty
	Kind     string `json:"kind"`      // "VPN", "Tor" or "datacenter", or empty
	LoggedIn bool   `json:"logged_in"` // whether their account is known
}

// Players is the answer to GET /v1/players.
type Players struct {
	Connected bool     `json:"connected"` // whether any game server reports its players
	Players   []Player `json:"players"`
}

// CommandRequest is the body of POST /v1/commands.
type CommandRequest struct {
	Command string `json:"command"` // such as "tcban Tom cheating"
}

// CommandResult is the answer to POST /v1/commands.
type CommandResult struct {
	OK   bool   `json:"ok"`   // whether the command was carried out
	Text string `json:"text"` // for the admin; can have several lines
}

// Error is the answer to a request that failed.
type Error struct {
	Error string `json:"error"`
}
