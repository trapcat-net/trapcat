package signals

import (
	"slices"

	"github.com/trapcat-net/trapcat/internal/store"
)

// surely is the score above which the evidence is strong enough to say
// that a banned user is back.
const surely = 80

// maxCircumstance is the most that a signal which says nothing about who the
// user is, such as a VPN, counts as evidence. An admin may give it a higher
// weight to keep all VPN users out, but that does not make them banned users.
const maxCircumstance = 30

// evidence returns how much the signal says about who the user is.
func (s Signal) evidence() int {
	switch {
	case s.Name == "banned_ip":
		return min(s.Weight, BannedIPWeight) // people share IPs
	case s.Ban != nil:
		return s.Weight
	default:
		return min(s.Weight, maxCircumstance)
	}
}

// Returned is a banned user who is recognized with strong evidence.
type Returned struct {
	Ban      store.Ban
	Names    []string // who it is; several if people were banned together
	Evidence []string
}

// FindReturned returns who the user is, if sigs together are strong evidence
// that they were banned. name is the user's own name, or "".
func FindReturned(sigs []Signal, name string) (Returned, bool) {
	// The surest match comes first: account, then name, then IP.
	// Signals such as joined_after_ban point to a ban too, but they do not
	// say who the user is.
	var bans []*Match
	for _, kind := range []string{BannedClientID, "banned_name", "banned_ip", "similar_name"} {
		for _, s := range sigs {
			if s.Name == kind && s.Ban != nil {
				bans = append(bans, s.Ban)
			}
		}
	}
	for _, m := range bans {
		// Signals that point to somebody else do not count.
		total, r := 0, Returned{Ban: m.Ban, Names: m.Names}
		matched := m.Name
		for _, s := range sigs {
			if s.Ban != nil && !samePerson(*m, *s.Ban) {
				continue
			}
			total += s.evidence()
			if s.Ban != nil && s.Ban.Name != "" {
				matched = s.Ban.Name
			}
			if s.Evidence != "" {
				r.Evidence = append(r.Evidence, s.Evidence)
			}
		}
		if total <= surely {
			continue
		}
		if matched != "" {
			r.Names = []string{matched}
		} else if slices.Contains(r.Names, name) {
			r.Names = []string{name}
		}
		// A VPN is usually in a datacenter too. Saying it once is enough.
		if slices.Contains(r.Evidence, listEvidence("vpn")) {
			r.Evidence = slices.DeleteFunc(r.Evidence, func(e string) bool { return e == listEvidence("datacenter") })
		}
		return r, true
	}
	return Returned{}, false
}

// samePerson reports whether two matches can be about the same user: the
// same ban, or bans with a name in common.
func samePerson(a, b Match) bool {
	return a.IP == b.IP || slices.ContainsFunc(a.Names, func(n string) bool { return slices.Contains(b.Names, n) })
}
