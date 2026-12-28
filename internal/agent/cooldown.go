package agent

import (
	"context"
	"strings"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
)

// cooldown refuses a user whom an admin sent away for some minutes. That is
// not evidence of anything, so it is neither recorded nor reported.
func (a *Agent) cooldown(ctx context.Context, ev event.Event) (score.Decision, bool) {
	if a.Console == nil || a.Trial || ev.Validate() != nil {
		return score.Decision{}, false
	}
	id, _ := identity.ParseClientID(ev.Identifier(event.IDClientID))
	cd, byAccount, ok := a.Console.Cooldown(ev.IP, id)
	// Somebody trusted on the same IP is somebody else, like a brother.
	if !ok || (!byAccount && a.trusted(ctx, ev, nil) != nil) {
		return score.Decision{}, false
	}
	wait := time.Until(cd.Until)
	reason := "cooldown until " + cd.Until.Local().Format("15:04") + ", by " + cd.By
	if cd.Reason != "" {
		reason += " (" + cd.Reason + ")"
	}
	d := score.Decision{Score: 100, Action: score.Block, Wait: wait, Signals: []signals.Signal{{Name: "cooldown", Weight: 100, Reason: reason}}}
	a.Log.InfoContext(ctx, "still on cooldown", "ip", ev.IP, "service", ev.Service, "reasons", strings.Join(d.Reasons(), ", "))
	return d, true
}
