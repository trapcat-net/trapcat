// Package back describes a banned player who came back, the way admins see
// it everywhere: in the window, on Discord, in the terminal and in the log.
package back

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Network is an address and who it belongs to.
type Network struct {
	IP       string `json:"ip"`
	Provider string `json:"provider"` // internet provider, may be empty
	Country  string `json:"country"`  // where the address is registered, may be empty
	Kind     string `json:"kind"`     // "VPN", "Tor" or "datacenter", or empty
}

// Owner returns the provider, country and kind, such as
// "Example Net, Kosovo (VPN)". It is empty if nothing is known.
func (n Network) Owner() string {
	var known []string
	for _, s := range []string{n.Provider, n.Country} {
		if s != "" {
			known = append(known, s)
		}
	}
	out := strings.Join(known, ", ")
	if n.Kind != "" {
		out = strings.TrimSpace(out + " (" + n.Kind + ")")
	}
	return out
}

func (n Network) String() string {
	if owner := n.Owner(); owner != "" {
		return n.IP + "  " + owner
	}
	return n.IP
}

// Report says who came back and how Trapcat knows.
type Report struct {
	Name     string    `json:"name"`   // of the player who joined, may be empty
	Banned   []string  `json:"banned"` // who it is; several if people were banned together
	Old      Network   `json:"old"`    // the banned address
	New      Network   `json:"new"`
	BannedAt time.Time `json:"banned_at"`
	BannedBy string    `json:"banned_by"` // may be empty
	Reason   string    `json:"reason"`    // may be empty
	Evidence []string  `json:"evidence"`
}

// BannedName returns who the player is, or "" if no name is known.
func (r Report) BannedName() string { return strings.Join(r.Banned, " or ") }

// Title returns the headline, such as "BANNED PLAYER IS BACK: Tom_2 is Tom".
func (r Report) Title() string {
	name, banned := r.Name, r.BannedName()
	if name == "" {
		name = r.New.IP
	}
	if banned == "" || slices.Equal(r.Banned, []string{name}) {
		return "BANNED PLAYER IS BACK: " + name
	}
	return "BANNED PLAYER IS BACK: " + name + " is " + banned
}

// Lines returns what stands below the title. Dates are relative to now.
func (r Report) Lines(now time.Time) []string {
	return []string{
		"Old IP: " + r.Old.String(),
		"New IP: " + r.New.String(),
		"Banned: " + r.Ban(now),
		"Evidence: " + strings.Join(r.Evidence, ", "),
	}
}

// Ban describes the ban, such as "yesterday by Admin1, reason: cheating".
func (r Report) Ban(now time.Time) string {
	s := Day(r.BannedAt, now)
	if r.BannedBy != "" {
		s += " by " + r.BannedBy
	}
	if r.Reason != "" {
		s += ", reason: " + r.Reason
	}
	return s
}

// Day returns the day of t as people say it: "today", "yesterday",
// "5 days ago", and the date if it is longer ago. It uses now's time zone.
func Day(t, now time.Time) string {
	if t.Unix() <= 0 {
		return "on an unknown day"
	}
	t = t.In(now.Location())
	date := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	switch days := int(date(now).Sub(date(t)).Hours() / 24); {
	case days <= 0:
		return "today"
	case days == 1:
		return "yesterday"
	case days <= 30:
		return fmt.Sprintf("%d days ago", days)
	default:
		return "on " + t.Format("2006-01-02")
	}
}
