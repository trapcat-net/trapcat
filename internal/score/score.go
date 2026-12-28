// Package score turns collected signals into a risk score and a decision.
package score

import (
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/signals"
)

// Action is what trapcat does with a connection.
type Action int

// Possible actions, from mildest to strongest.
const (
	Allow Action = iota // let the connection through
	Flag                // let it through, but notify admins
	Block               // block it
)

func (a Action) String() string {
	switch a {
	case Allow:
		return "allow"
	case Flag:
		return "flag"
	case Block:
		return "block"
	default:
		return "unknown"
	}
}

// Decision is the result of scoring one connection.
type Decision struct {
	Score   int              // risk score, 0-100
	Action  Action           // what to do
	Signals []signals.Signal // the evidence behind the score
	Code    string           // what a blocked user can give an admin to appeal; may be empty
	Trial   bool             // the user would be blocked, but trapcat is in trial mode
	Back    *back.Report     // set if this is a banned user coming back
	Wait    time.Duration    // set if the user is only kept out for this long, by an admin's cooldown
}

// Reasons returns the human-readable reason of every signal, in order.
func (d Decision) Reasons() []string {
	out := make([]string, 0, len(d.Signals))
	for _, s := range d.Signals {
		out = append(out, s.Reason)
	}
	return out
}

// Scorer adds up signal weights and compares the total with two thresholds.
// A score strictly above BlockAbove blocks; strictly above FlagAbove flags.
type Scorer struct {
	FlagAbove  int
	BlockAbove int
}

// Score combines sigs into a Decision. The score is the sum of all
// weights, clamped to 0-100. Negative weights lower the score, so a
// signal can also vouch for a user.
func (s Scorer) Score(sigs []signals.Signal) Decision {
	total := 0
	for _, sig := range sigs {
		total += sig.Weight
	}
	total = max(0, min(total, 100))

	action := Allow
	switch {
	case total > s.BlockAbove:
		action = Block
	case total > s.FlagAbove:
		action = Flag
	}
	return Decision{Score: total, Action: action, Signals: sigs}
}
