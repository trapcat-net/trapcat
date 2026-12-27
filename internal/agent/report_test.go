package agent

import (
	"bytes"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestBannedPlayerIsBack(t *testing.T) {
	cfg := listConfig(t)
	cfg.Detection.ProvidersURL = config.DefaultProvidersURL
	writeProviders(t, cfg.Detection.ProvidersPath(), "198.51.100.0\t198.51.100.255\t64501\tNL\tVPNCO VPN Company\n"+
		"203.0.113.0\t203.0.113.255\t64500\tXK\tHOME-AS Home Net\n")
	writeList(t, cfg, "198.51.100.20\n", time.Now())
	var log bytes.Buffer
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	id, _ := identity.ParseClientID("77")
	_ = a.Store.SetServerBans(ctx, []store.Ban{{
		IP: banned, Names: []string{"Tom"}, ClientIDs: []identity.ClientID{id}, Reason: "cheating", By: "Admin1", Created: time.Now(),
	}})

	come := func(ip, name, account string) score.Decision {
		t.Helper()
		e := ev(netip.MustParseAddr(ip))
		e.Identifiers = map[string]string{event.IDName: name, event.IDClientID: account}
		d, err := a.Handle(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := come("198.51.100.20", "Tom_2", "77")
	want := `BANNED PLAYER IS BACK: Tom_2 is Tom
Old IP: 203.0.113.7  Home Net, Kosovo
New IP: 198.51.100.20  VPN Company, Netherlands (VPN)
Banned: today by Admin1, reason: cheating
Evidence: same account, `
	if d.Action != score.Block || d.Back == nil {
		t.Fatalf("got %+v", d)
	}
	if got := d.Back.Title() + "\n" + strings.Join(d.Back.Lines(time.Now()), "\n"); !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "uses a VPN") {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if saved, _ := a.Store.Attempts(ctx, 1); len(saved) != 1 || saved[0].Back == nil || saved[0].Back.New.Country != "Netherlands" {
		t.Errorf("got %+v, want the report in the list", saved)
	}
	if !strings.Contains(log.String(), "BANNED PLAYER IS BACK: Tom_2 is Tom") {
		t.Errorf("not in the log: %s", log.String())
	}

	// On the same provider, which did not count for the score.
	if d := come("203.0.113.99", "Tom_2", "77"); d.Back == nil || !slices.Contains(d.Back.Evidence, "same provider") {
		t.Errorf("got %+v", d.Back)
	}
	// Suspicious, but not sure.
	if d := come("203.0.113.7", "Someone", ""); d.Action != score.Flag || d.Back != nil {
		t.Errorf("got %+v", d)
	}
}

func TestTrialLetsEverybodyIn(t *testing.T) {
	a, r := newTestAgent(t, fixed{sigs: []signals.Signal{{Name: "vpn", Weight: 30}}})
	a.Trial = true
	d, err := a.Handle(ctx, ev(banned))
	if err != nil || d.Action != score.Flag || !d.Trial || d.Score != 90 || d.Code != "" {
		t.Fatalf("got %+v %v, want a flag", d, err)
	}
	if r.blocks != 0 || r.notes != 1 {
		t.Errorf("got %d blocks and %d messages, want only a message", r.blocks, r.notes)
	}
	if saved, _ := a.Store.Attempts(ctx, 1); len(saved) != 1 || saved[0].Action != store.ActionTrial {
		t.Errorf("got %+v", saved)
	}
}

func TestServerBansGoWhenTheSettingDoes(t *testing.T) {
	a, _ := newTestAgent(t)
	_ = a.Store.SetServerBans(ctx, []store.Ban{{IP: clean, Created: time.Now()}})
	if err := a.forgetServerBans(ctx); err != nil {
		t.Fatal(err)
	}
	if bans, err := a.Store.Bans(ctx); err != nil || len(bans) != 1 || bans[0].Server {
		t.Errorf("got %+v %v, want only trapcat's own ban", bans, err)
	}
}
