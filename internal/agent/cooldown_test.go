package agent

import (
	"log/slog"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/console"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestCooldownKeepsOut(t *testing.T) {
	a, r := newTestAgent(t)
	a.Console = console.New(a.Store, slog.New(slog.DiscardHandler), console.Options{})
	id, _ := identity.ParseClientID("77")
	session, _ := a.Console.Sync("game", "", nil, nil)
	a.Console.Sync("game", session, []console.Player{{ID: 1, Serial: 1, Name: "Tom", IP: clean, ClientID: id}}, nil)
	if text, ok := a.Console.Run(ctx, "tccd Tom 10 spam"); !ok {
		t.Fatal(text)
	}
	before := *r
	d, err := a.Handle(ctx, user(banned, "Tom_2", "77"))
	if err != nil || d.Action != score.Block || d.Wait > 10*time.Minute || d.Wait < 9*time.Minute || d.Code != "" {
		t.Fatalf("same account on a new IP: %+v %v", d, err)
	}
	if d, _ = a.Handle(ctx, user(clean, "Tom", "")); d.Action != score.Block {
		t.Fatalf("same IP before the login: %+v", d)
	}
	if attempts, _ := a.Store.Attempts(ctx, 10); len(attempts) != 0 || *r != before {
		t.Fatalf("a cooldown is not evidence, but it was recorded or reported: %+v", attempts)
	}

	// The IP alone does not keep out a brother whom an admin trusts.
	if err := a.Store.AddTrusted(ctx, store.Trusted{IP: clean, Name: "Brother"}); err != nil {
		t.Fatal(err)
	}
	if d, _ = a.Handle(ctx, user(clean, "Brother", "")); d.Action != score.Allow {
		t.Fatalf("trusted user on the same IP: %+v", d)
	}
	a.Trial = true
	if d, _ = a.Handle(ctx, user(clean, "Tom", "77")); d.Action == score.Block {
		t.Fatalf("trial mode refused somebody: %+v", d)
	}
}
