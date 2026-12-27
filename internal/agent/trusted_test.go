package agent

import (
	"net/netip"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
	"github.com/trapcat-net/trapcat/internal/store"
)

func user(ip netip.Addr, name, account string) event.Event {
	e := ev(ip)
	e.Identifiers = map[string]string{event.IDName: name, event.IDClientID: account}
	return e
}

// A blocked user appeals, is trusted, and gets in from then on.
func TestAppeal(t *testing.T) {
	a, r := newTestAgent(t, fixed{sigs: []signals.Signal{{Name: "vpn", Weight: 30, Reason: "VPN"}}})
	expect := func(e event.Event, want score.Action) score.Decision {
		t.Helper()
		d, err := a.Handle(ctx, e)
		if err != nil || d.Action != want {
			t.Fatalf("got %+v %v, want %v", d, err, want)
		}
		if (d.Code != "") != (want == score.Block) {
			t.Fatalf("only a blocked user gets a code: %+v", d)
		}
		return d
	}
	d := expect(user(banned, "Brother", ""), score.Block)
	at, err := a.Store.AttemptByCode(ctx, d.Code)
	if err != nil || at.Name != "Brother" {
		t.Fatalf("got %+v %v", at, err)
	}
	if err := a.Store.AddTrusted(ctx, store.Trusted{ClientID: at.ClientID, IP: at.IP, Name: at.Name, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	before := *r
	d = expect(user(banned, "Brother", ""), score.Allow)
	if len(d.Signals) != 1 || d.Signals[0].Name != "trusted" || *r != before {
		t.Fatalf("got %+v, %+v", d, r)
	}
	expect(user(banned, "Tom", ""), score.Block) // the banned one on the same IP

	// The login tells who it is. From then on only the account counts.
	expect(user(banned, "Brother", "1001"), score.Allow)
	expect(user(banned, "New Name", "1001"), score.Allow)
	expect(user(banned, "Brother", "1002"), score.Block)

	// A ban on the account is stronger, also on another IP.
	id, _ := identity.ParseClientID("1001")
	if err := a.Store.AddBan(ctx, store.Ban{IP: clean, ClientIDs: []identity.ClientID{id}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.AddTrusted(ctx, store.Trusted{ClientID: id}); err != nil { // by mistake
		t.Fatal(err)
	}
	expect(user(banned, "Brother", "1001"), score.Block)
}

// Without anything suspicious at the login, the account must be learned too.
func TestAccountIsLearnedOnACleanLogin(t *testing.T) {
	a, _ := newTestAgent(t)
	if err := a.Store.AddTrusted(ctx, store.Trusted{IP: clean, Name: "Anna"}); err != nil {
		t.Fatal(err)
	}
	if d, err := a.Evaluate(ctx, user(clean, "Anna", "7")); err != nil || len(d.Signals) != 0 {
		t.Fatalf("got %+v %v", d, err)
	}
	if got, _ := a.Store.TrustedUsers(ctx); got[0].ClientID != "" {
		t.Fatal("explain must not change anything")
	}
	if _, err := a.Handle(ctx, user(clean, "Anna", "7")); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Store.TrustedUsers(ctx); got[0].ClientID == "" {
		t.Fatalf("got %+v", got)
	}
}
