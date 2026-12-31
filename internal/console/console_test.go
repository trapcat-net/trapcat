package console

import (
	"context"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

func account(t *testing.T, raw string) identity.ClientID {
	t.Helper()
	id, err := identity.ParseClientID(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type fixture struct {
	*Console
	t       *testing.T
	store   *store.Memory
	session string
	clock   time.Time
}

// newFixture has Boss (an admin), Tom, Tommy and Guest (not logged in) online.
func newFixture(t *testing.T, opts Options) *fixture {
	t.Helper()
	opts.Admins = []identity.ClientID{account(t, "1"), account(t, "2")}
	opts.Describe = func(ip netip.Addr) back.Network {
		if ip == netip.MustParseAddr("198.51.100.20") {
			return back.Network{Provider: "VPN Company", Country: "Netherlands", Kind: "VPN"}
		}
		return back.Network{}
	}
	f := &fixture{t: t, store: store.NewMemory(), clock: time.Now()}
	f.Console = New(f.store, slog.New(slog.DiscardHandler), opts)
	f.now = func() time.Time { return f.clock }
	f.session, _ = f.Sync("game", "", nil, nil)
	f.Sync("game", f.session, []Player{
		{ID: 0, Serial: 1, Name: "Boss", IP: netip.MustParseAddr("192.0.2.1"), ClientID: account(t, "1")},
		{ID: 1, Serial: 1, Name: "Tom", IP: netip.MustParseAddr("198.51.100.20"), ClientID: account(t, "77")},
		{ID: 2, Serial: 1, Name: "Tommy", IP: netip.MustParseAddr("192.0.2.3"), ClientID: account(t, "78")},
		{ID: 3, Serial: 1, Name: "Guest", IP: netip.MustParseAddr("192.0.2.4")},
		{ID: 4, Serial: 1, Name: "Second", IP: netip.MustParseAddr("192.0.2.5"), ClientID: account(t, "2")},
	}, nil)
	return f
}

func (f *fixture) kicks() []Kick {
	_, k := f.Sync("game", f.session, nil, nil)
	return k
}

func (f *fixture) want(ok bool, line, text string) {
	f.t.Helper()
	got, worked := f.Run(context.Background(), line)
	if worked != ok || !strings.Contains(got, text) {
		f.t.Fatalf("%s: got %v %q, want %v with %q", line, worked, got, ok, text)
	}
}

func (f *fixture) wantInGame(ok bool, id int, line, text string) {
	f.t.Helper()
	got, worked := f.RunInGame(context.Background(), f.session, id, 1, false, line)
	if worked != ok || !strings.Contains(got, text) {
		f.t.Fatalf("%s: got %v %q, want %v with %q", line, worked, got, ok, text)
	}
}

func TestBan(t *testing.T) {
	f := newFixture(t, Options{})
	f.wantInGame(true, 0, "/tcban tom cheating a lot", "Banned Tom (player 1) forever. Reason: cheating a lot")
	b, err := f.store.BanByClientID(context.Background(), account(t, "77"))
	if err != nil || !b.Expires.IsZero() || b.By != "Boss" || b.Reason != "cheating a lot" || b.Names[0] != "Tom" {
		t.Fatalf("saved %+v %v", b, err)
	}
	k := f.kicks()
	if len(k) != 1 || k[0].ID != 1 || k[0].Serial != 1 || k[0].Message != "You are banned forever. Reason: cheating a lot" {
		t.Fatalf("kicks %+v", k)
	}
	if len(f.kicks()) != 1 {
		t.Fatal("a kick must be repeated until the player left, or a lost answer loses it")
	}
	// Somebody else gets the same number: they must not be kicked.
	f.Sync("game", f.session, []Player{{ID: 1, Serial: 2, Name: "Honest", IP: netip.MustParseAddr("192.0.2.9")}}, nil)
	if k := f.kicks(); len(k) != 0 {
		t.Fatalf("kicks %+v", k)
	}
}

func TestTempBan(t *testing.T) {
	f := newFixture(t, Options{})
	for word, d := range map[string]time.Duration{"7": 7 * 24 * time.Hour, "12h": 12 * time.Hour, "30m": 30 * time.Minute} {
		f.want(true, "tctban 1 "+word+" spam", "Banned Tom (player 1) for "+span(d)+". Reason: spam")
		b, err := f.store.BanByClientID(context.Background(), account(t, "77"))
		if err != nil || b.Expires.Sub(b.Created) != d || b.By != "terminal" {
			t.Fatalf("%s: %+v %v", word, b, err)
		}
		f.want(true, "tcunban Tom", "Unbanned 198.51.100.20 (Tom)")
	}
	f.want(false, "tctban Tom", "Usage: tctban")
	f.want(false, "tctban Tom spam", "is not a time")
	f.want(false, "tctban Tom 0", "is not a time")
	f.want(false, "tctban Tom 999999999999", "too long")
	f.want(false, "tctban Tom 99999999", "too long")
	f.want(false, "tcban Tom 7d spam", "tctban Tom 7d spam") // surely not meant forever
	if bans, _ := f.store.Bans(context.Background()); len(bans) != 0 {
		t.Fatalf("refused commands banned %+v", bans)
	}
	f.want(true, "tcban Tom", "forever")
	f.want(true, "tctban Tom 7d", "already banned for longer")
}

func TestBanIP(t *testing.T) {
	f := newFixture(t, Options{})
	f.want(true, "tcban 203.0.113.9 spam", "Nobody was kicked")
	if _, err := f.store.Ban(context.Background(), netip.MustParseAddr("203.0.113.9")); err != nil {
		t.Fatal(err)
	}
	f.want(true, "tcunban 203.0.113.9", "Unbanned 203.0.113.9")
	f.want(false, "tcunban 203.0.113.9", "is not banned")
}

func TestFind(t *testing.T) {
	f := newFixture(t, Options{})
	f.want(true, "tckick TOM", "Kicked Tom (player 1)") // the whole name wins over a part
	f.want(true, "tckick mmy", "Kicked Tommy (player 2)")
	f.want(true, "tckick 3", "Kicked Guest (player 3)")
	f.want(false, "tckick o", "Several players fit: Boss (player 0), Tom (player 1)")
	f.want(false, "tckick Nobody", `"Nobody" is not on the server`)
	f.want(false, "tckick", "Usage: tckick")
	f.Sync("game", f.session, []Player{{ID: 9, Serial: 1, Name: "Two Words", IP: netip.MustParseAddr("192.0.2.9")}}, []int{1})
	f.want(true, `tckick "two words" spam`, "Kicked Two Words (player 9). Reason: spam")
	f.want(true, "tckick tom", "Kicked Tommy") // Tom left
}

func TestWhoMay(t *testing.T) {
	f := newFixture(t, Options{})
	f.wantInGame(false, 1, "/tcban Tommy", "You may not use this command.")
	f.wantInGame(false, 3, "/tcinfo Tommy", "You may not use this command.")
	f.wantInGame(false, 0, "/tcban Boss", "That is you.")
	f.wantInGame(false, 0, "/tckick Second", "is an admin too")
	f.wantInGame(false, 0, "/tcplayers", "only in the terminal")
	f.wantInGame(true, 0, "/TCHELP", "/tcban PLAYER [REASON]")
	f.want(true, "tckick Second", "Kicked Second")
	if text, ok := f.RunInGame(context.Background(), f.session, 3, 1, true, "/tckick Tom"); !ok {
		t.Fatal("the server vouches for this player:", text)
	}
	// An old serial belongs to somebody who left.
	if _, ok := f.RunInGame(context.Background(), f.session, 0, 7, true, "/tckick Tom"); ok {
		t.Fatal("an unknown player used a command")
	}
	if _, ok := f.RunInGame(context.Background(), "other", 0, 1, true, "/tckick Tom"); ok {
		t.Fatal("a player of an unknown server used a command")
	}
}

func TestCooldown(t *testing.T) {
	f := newFixture(t, Options{})
	f.want(true, "tccd Tom 10 calm down", "can join again in 10 minutes. Reason: calm down")
	if k := f.kicks(); len(k) != 1 || k[0].Message != "You were kicked and can join again in 10 minutes. Reason: calm down" {
		t.Fatalf("kicks %+v", k)
	}
	if bans, _ := f.store.Bans(context.Background()); len(bans) != 0 {
		t.Fatal("a cooldown must not be a ban")
	}
	tomIP, other := netip.MustParseAddr("198.51.100.20"), netip.MustParseAddr("203.0.113.1")
	if _, byAccount, ok := f.Cooldown(other, account(t, "77")); !ok || !byAccount {
		t.Fatal("the account is not kept out on a new IP")
	}
	if _, byAccount, ok := f.Cooldown(tomIP, ""); !ok || byAccount {
		t.Fatal("the IP is not kept out before the login")
	}
	if _, _, ok := f.Cooldown(other, account(t, "78")); ok {
		t.Fatal("somebody else is kept out")
	}
	f.clock = f.clock.Add(10 * time.Minute)
	if _, _, ok := f.Cooldown(tomIP, account(t, "77")); ok {
		t.Fatal("the cooldown did not end")
	}
	f.Sync("game", f.session, nil, nil)
	f.session, _ = f.Sync("game", "", nil, nil)
	f.Sync("game", f.session, []Player{{ID: 1, Serial: 1, Name: "Tom", IP: tomIP}}, nil)
	f.want(true, "tccd Tom spam", "in 5 minutes. Reason: spam")
	f.want(true, "tcunban tom", "Ended the cooldown of tom.")
	if _, _, ok := f.Cooldown(tomIP, ""); ok {
		t.Fatal("tcunban did not end the cooldown")
	}
	f.want(false, "tccd Tom 25h", "at most 1 day")
}

func TestInfo(t *testing.T) {
	f := newFixture(t, Options{})
	const tom = "Tom (player 1)\nIP: 198.51.100.20\nProvider: VPN Company\nCountry: Netherlands\nVPN: yes"
	if got, _ := f.Run(context.Background(), "tcinfo Tom"); got != tom {
		t.Fatalf("got %q", got)
	}
	f.want(true, "tcinfo Guest", "Provider: not known\nCountry: not known\nVPN: no\nAccount: not known")
	f.want(true, "tcban Tom cheating", "")
	f.want(true, "tcinfo Tom", "This account is banned: today by terminal, reason: cheating")
	f.want(true, "tcinfo 198.51.100.20", "This IP is banned (Tom): today")
}

func TestUnban(t *testing.T) {
	f := newFixture(t, Options{})
	ctx := context.Background()
	for _, ip := range []string{"203.0.113.1", "203.0.113.2"} {
		_ = f.store.AddBan(ctx, store.Ban{IP: netip.MustParseAddr(ip), Names: []string{"Max"}})
	}
	f.want(false, "tcunban max", "several IPs. Unban one of them: 203.0.113.1, 203.0.113.2")
	_ = f.store.SetServerBans(ctx, []store.Ban{{IP: netip.MustParseAddr("203.0.113.3"), Names: []string{"Sam"}}})
	f.want(true, "tcunban Sam", "unban them there")
	_ = f.store.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("2001:db8:1:2::5"), Names: []string{"Six"}})
	f.want(true, "tcunban 2001:db8:1:2::/64", "Unbanned 2001:db8:1:2::/64 (Six)")
	f.want(false, "tcunban Tom", "Tom is not banned")
}

func TestPlayers(t *testing.T) {
	f := newFixture(t, Options{})
	got := f.Players()
	if !got.Connected || len(got.Players) != 5 {
		t.Fatalf("got %+v", got)
	}
	tom := got.Players[1]
	if tom.Name != "Tom" || tom.Server != "game" || tom.Kind != "VPN" || tom.Country != "Netherlands" || !tom.LoggedIn || got.Players[3].LoggedIn {
		t.Fatalf("got %+v", got)
	}
	f.want(true, "tckick "+tom.Ref+" spam", "Kicked Tom (player 1). Reason: spam")
	// Somebody else has the number and even the name now.
	f.Sync("game", f.session, []Player{{ID: 1, Serial: 2, Name: "Tom", IP: netip.MustParseAddr("192.0.2.9")}}, nil)
	f.want(false, "tcban "+tom.Ref, "This player left the server.")
	f.clock = f.clock.Add(time.Minute)
	if got := f.Players(); got.Connected || len(got.Players) != 0 {
		t.Fatalf("a silent server still has players: %+v", got)
	}
}

func TestSessions(t *testing.T) {
	f := newFixture(t, Options{})
	// After a restart of trapcat the script's session is unknown.
	id, kicks := f.Sync("game", "gone", []Player{{ID: 1, Serial: 1, Name: "Lost"}}, nil)
	if id == "gone" || id == f.session || len(kicks) != 0 {
		t.Fatalf("got %q %v", id, kicks)
	}
	f.want(false, "tckick Lost", "not on the server")
	// The restarted script sends everybody again. The old session is still
	// there for some seconds and must not make players ambiguous.
	f.Sync("game", id, []Player{{ID: 1, Serial: 1, Name: "Tom", IP: netip.MustParseAddr("198.51.100.20")}}, nil)
	f.want(true, "tckick Tom", "Kicked Tom")
	f.want(true, "tcplayers", "5 players")
	f.want(true, "tcplayers tom", "2 players")
	f.clock = f.clock.Add(time.Minute)
	f.want(false, "tckick Tom", "No game server is connected")
	f.want(false, "tcplayers", "No game server is connected")
}

func TestLimitsAndText(t *testing.T) {
	f := newFixture(t, Options{Trial: true})
	f.want(true, "tcban Tom", "Trial mode is on")
	f.want(false, "tcban Tommy "+strings.Repeat("x", maxReason+1), "too long")
	f.want(false, "tckick Tom\x1b[2J", "not text")
	f.want(false, "", "Unknown command")
	f.want(false, "tcfoo", "Unknown command")
	for want, d := range map[string]time.Duration{"1 minute": time.Second, "1 hour 30 minutes": 90 * time.Minute, "1 day": 24 * time.Hour} {
		if got := span(d); got != want {
			t.Errorf("span(%v) = %q, want %q", d, got, want)
		}
	}
	players := []Player{}
	for i := range 20 {
		players = append(players, Player{ID: 100 + i, Serial: 1, Name: "bot" + string(rune('a'+i))})
	}
	f.Sync("game", f.session, players, nil)
	for _, p := range players {
		f.want(true, "tckick "+p.Name, "Kicked")
	}
	if n := len(f.kicks()); n != maxKicks {
		t.Fatalf("%d kicks in one answer", n)
	}
}

// A player must not get somebody else banned with a tricky name.
func TestTrickyNames(t *testing.T) {
	f := newFixture(t, Options{})
	f.Sync("game", f.session, []Player{
		{ID: 7, Serial: 1, Name: "192.0.2.3", IP: netip.MustParseAddr("192.0.2.7")},
		{ID: 8, Serial: 1, Name: "2", IP: netip.MustParseAddr("192.0.2.8")},
		{ID: 9, Serial: 1, Name: "9", IP: netip.MustParseAddr("192.0.2.9")},
	}, nil)
	f.want(false, "tcban 192.0.2.3 spam", "use their number: 7")
	f.want(false, "tckick 2", "has a number as their name")
	if bans, _ := f.store.Bans(context.Background()); len(bans) != 0 || len(f.kicks()) != 0 {
		t.Fatalf("punished somebody else: %+v", bans)
	}
	f.want(true, "tckick 9", "(player 9)")
	f.want(true, "tcban 7 spam", "Banned 192.0.2.3 (player 7)")
}

func FuzzRun(f *testing.F) {
	for _, line := range []string{"tcban Tom", `tctban "Tom" 7d x`, "tccd 1 5", "tcunban ::1/64", "tcinfo #1.1@x", "/tchelp"} {
		f.Add(line)
	}
	f.Fuzz(func(t *testing.T, line string) {
		c := newFixture(t, Options{})
		if text, _ := c.Run(context.Background(), line); text == "" {
			t.Fatalf("%q: no answer", line)
		}
		_, _ = c.RunInGame(context.Background(), c.session, 0, 1, false, line)
	})
}
