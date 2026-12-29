package agent

import (
	"context"
	"time"

	"github.com/trapcat-net/trapcat/internal/firewall"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// firewall tells the admin window how `trapcat firewall` is going.
func (a *Agent) firewall() *wire.Firewall {
	s := firewall.ReadState(a.FirewallState)
	return &wire.Firewall{Blocked: s.Blocked, Problem: s.Problem}
}

// watchFirewall notes in the log when the firewall stops working, and when
// it works again.
func (a *Agent) watchFirewall(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	was := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		problem := a.firewall().Problem
		if problem == was {
			continue
		}
		if was = problem; problem == "" {
			a.Log.Info("the firewall blocks banned IPs again")
		} else {
			a.Log.Error("banned IPs are not blocked on the firewall", "why", problem)
		}
	}
}
