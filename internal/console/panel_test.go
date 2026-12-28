package console

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/store"
)

// admin clicks through the panel.
type admin struct {
	*fixture
	id      int
	vouched bool
	now     Dialog
	message string
}

func (a *admin) answer(p PanelAnswer) *admin {
	a.t.Helper()
	a.now, a.message = a.Panel(context.Background(), a.session, a.id, 1, a.vouched, p)
	return a
}

func (a *admin) open() *admin { a.t.Helper(); return a.answer(PanelAnswer{}) }

// pick clicks on the row that starts with text.
func (a *admin) pick(text string) *admin {
	a.t.Helper()
	for i, row := range strings.Split(a.now.Text, "\n") {
		if a.now.Kind == dialogList && strings.HasPrefix(row, text) {
			return a.answer(PanelAnswer{Number: a.now.Number, Left: true, Row: i})
		}
	}
	a.t.Fatalf("no row %q in %+v", text, a.now)
	return a
}

func (a *admin) enter(text string) *admin {
	a.t.Helper()
	return a.answer(PanelAnswer{Number: a.now.Number, Left: true, Row: -1, Input: text})
}

func (a *admin) right() *admin { a.t.Helper(); return a.answer(PanelAnswer{Number: a.now.Number}) }

func (a *admin) shows(text string) *admin {
	a.t.Helper()
	if all := a.now.Title + "\n" + a.now.Text + "\n" + a.message; !strings.Contains(all, text) {
		a.t.Fatalf("want %q in %+v %q", text, a.now, a.message)
	}
	return a
}

func boss(f *fixture) *admin { return &admin{fixture: f} }

func TestPanelPunishes(t *testing.T) {
	f := newFixture(t, Options{})
	a := boss(f).open().shows("Players online (5)").pick("Players").shows("Tom (player 1) - VPN")
	a.pick("Tom (").pick("Info").shows("Provider: VPN Company").enter("").pick("Kick").shows("Kick Tom (player 1)?")
	a.enter("spam 100%").shows("Kicked Tom (player 1). Reason: spam 100%")
	if k := f.kicks(); len(k) != 1 || k[0].ID != 1 {
		t.Fatalf("got %+v", k)
	}
	a.enter("").shows("Players online").pick("Tommy").pick("Cooldown").pick("10 minutes").enter("").shows("again in 10 minutes")

	a.open().pick("Players").pick("Guest").pick("Ban for some time").pick("7 days").shows("for 7 days?").enter("5 warnings").shows("Banned Guest (player 3) for 7 days. Reason: 5 warnings")
	// A reason that looks like a time is still a reason.
	a.open().pick("Players").pick("Tom (").pick("Ban forever").enter("7d").shows("forever. Reason: 7d")
	b, err := f.store.Ban(context.Background(), netip.MustParseAddr("198.51.100.20"))
	if err != nil || b.By != "Boss" || !b.Expires.IsZero() {
		t.Fatalf("got %+v %v", b, err)
	}
	a.open().pick("Bans (2)").pick("Tom").shows("Banned: today by Boss, reason: 7d\nEnds: never").enter("").shows("Unbanned 198.51.100.20")
	a.enter("").shows("Bans (1)").pick("Guest").shows("Ends: in 7 days").right().right().shows("Trapcat").right()
	if a.now.Number != 0 || a.message != "" {
		t.Fatalf("still open: %+v %q", a.now, a.message)
	}
	// Admins cannot punish each other, nor themselves.
	a.open().pick("Players").pick("Second").pick("Kick").enter("").shows("is an admin too")
	a.open().pick("Players").pick("Boss").pick("Ban forever").enter("").shows("That is you.")
}

func TestPanelIsOnlyForAdmins(t *testing.T) {
	f := newFixture(t, Options{})
	tom := &admin{fixture: f, id: 1}
	if tom.open().shows("You may not"); tom.now.Number != 0 {
		t.Fatalf("got %+v", tom.now)
	}
	a := boss(f).open()
	// Somebody else, or the same dialog twice, does not count.
	tom.vouched = true
	tom.answer(PanelAnswer{Number: a.now.Number, Left: true}).shows("too old")
	first := a.now.Number
	a.pick("Players")
	a.answer(PanelAnswer{Number: first, Left: true}).shows("too old")
	// An admin who is no longer one cannot go on.
	tom.open().vouched = false
	tom.pick("Players").shows("You may not")

	// Who gets the number of an admin does not get their panel.
	a.open()
	f.Sync("game", f.session, []Player{{ID: 0, Serial: 2, Name: "New", IP: netip.MustParseAddr("192.0.2.9"), ClientID: account(t, "2")}}, nil)
	if d, text := f.Panel(context.Background(), f.session, 0, 2, false, PanelAnswer{Number: a.now.Number, Left: true}); d.Number != 0 || !strings.Contains(text, "too old") {
		t.Fatalf("got %+v %q", d, text)
	}
	if d, text := f.Panel(context.Background(), "nonsense", 0, 2, true, PanelAnswer{}); d.Number != 0 || !strings.Contains(text, "does not know you") {
		t.Fatalf("got %+v %q", d, text)
	}
}

// A row means the player it showed, even if somebody else has the number now.
func TestPanelRowsStayTheSame(t *testing.T) {
	f := newFixture(t, Options{})
	a := boss(f).open().pick("Players").pick("Tom (").pick("Kick")
	f.Sync("game", f.session, []Player{{ID: 1, Serial: 2, Name: "Alex", IP: netip.MustParseAddr("192.0.2.77")}}, nil)
	a.enter("").shows("This player left the server.")
	if k := f.kicks(); len(k) != 0 {
		t.Fatalf("got %+v", k)
	}
	a.open().pick("Players").answer(PanelAnswer{Number: a.now.Number, Left: true, Row: 99}).shows("Players online")
	a.pick("Alex").pick("Kick").enter("bad\x01").shows("Kick Alex").enter("").shows("Kicked Alex")
}

func TestPanelPages(t *testing.T) {
	f := newFixture(t, Options{})
	players := []Player{}
	for i := range 40 {
		players = append(players, Player{ID: 10 + i, Serial: 1, Name: fmt.Sprintf("bot%02d", i), IP: netip.MustParseAddr("192.0.2.50")})
	}
	f.Sync("game", f.session, players, nil)
	a := boss(f).open().pick("Players")
	for a.pick("Next page"); strings.Contains(a.now.Text, "Next page"); {
		a.pick("Next page")
	}
	a.shows("bot39").right().shows("bot2").pick("Find").enter("BOT1").shows("(10)").pick("bot13").shows("bot13 (player 23)")
	a.open().pick("Players").pick("Find").enter("nobody").shows(`Nothing fits "nobody"`).enter("").shows("Find...")
	if n := strings.Count(a.now.Text, "\n") + 1; n != panelRows+2 {
		t.Fatalf("%d rows", n)
	}
}

func TestPanelCameBack(t *testing.T) {
	f := newFixture(t, Options{})
	boss(f).open().pick("Banned players").shows("Nobody who is banned").enter("").pick("Bans").shows("Nobody is banned.")
	ctx := context.Background()
	_, _ = f.store.RecordAttempt(ctx, store.Attempt{IP: netip.MustParseAddr("192.0.2.66"), Name: "Odd", Action: "flag", Score: 60, Last: f.clock})
	_, err := f.store.RecordAttempt(ctx, store.Attempt{
		IP: netip.MustParseAddr("198.51.100.20"), Name: "Tom_2", Action: "block", Score: 100, Last: f.clock,
		Back: &back.Report{
			Name: "Tom_2", Banned: []string{"Tom"}, BannedAt: f.clock.Add(-time.Minute), BannedBy: "Boss", Reason: "cheating",
			Old: back.Network{IP: "203.0.113.7", Provider: "Home Net", Country: "Kosovo"}, New: back.Network{IP: "198.51.100.20", Kind: "VPN"},
			Evidence: []string{"same account", "uses a VPN"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	a := boss(f).open().shows("came back (1)").pick("Banned players").pick("Tom_2 is Tom - today")
	a.shows("BANNED PLAYER IS BACK\nTom_2 is Tom\n\nBefore: Home Net, Kosovo\nNow: (VPN)").shows("Evidence: same account, uses a VPN\nResult: Blocked")
	if strings.Contains(a.now.Text, "203.0.113.7") || strings.Contains(a.now.Text, "198.51.100.20") {
		t.Fatalf("an address is shown: %q", a.now.Text)
	}
	if err := f.store.SetServerBans(ctx, []store.Ban{{IP: netip.MustParseAddr("192.0.2.70"), Names: []string{"Old"}, Created: f.clock}}); err != nil {
		t.Fatal(err)
	}
	a.open().pick("Bans (1)").pick("Old").shows("Your own server made this ban")
}
