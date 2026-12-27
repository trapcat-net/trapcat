// Package wire holds the JSON types that the API and its clients share.
package wire

import "time"

// Attempt is a user who was flagged or blocked.
type Attempt struct {
	ID      int64     `json:"id"`
	IP      string    `json:"ip"`
	Service string    `json:"service"`
	Name    string    `json:"name"`   // may be empty
	Action  string    `json:"action"` // flag or block, of the last try
	Score   int       `json:"score"`
	Reasons []string  `json:"reasons"`
	First   time.Time `json:"first"`
	Last    time.Time `json:"last"`
	Tries   int       `json:"tries"`
	Code    string    `json:"code"` // for appeals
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
}

// Bans is the answer to GET /v1/bans.
type Bans struct {
	Bans []Ban `json:"bans"`
}

// BanRequest is the body of POST /v1/bans. Give either IP or AttemptID.
type BanRequest struct {
	IP              string            `json:"ip,omitempty"`
	AttemptID       int64             `json:"attempt_id,omitempty"` // ban the user of this attempt
	Reason          string            `json:"reason,omitempty"`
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

// Error is the answer to a request that failed.
type Error struct {
	Error string `json:"error"`
}
