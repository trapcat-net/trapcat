package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/wire"
)

func TestRowsMatchColumns(t *testing.T) {
	if n := len(attemptRow(wire.Attempt{})); n != len(attemptColumns) {
		t.Fatalf("attempt: %d cells for %d columns", n, len(attemptColumns))
	}
	if n := len(banRow(wire.Ban{})); n != len(banColumns) {
		t.Fatalf("ban: %d cells for %d columns", n, len(banColumns))
	}
}

func TestBack(t *testing.T) {
	a := wire.Attempt{Name: "Tom_2", Action: "trial", Score: 90, Back: &back.Report{Name: "Tom_2", Banned: []string{"Tom"}}}
	if n := len(backRow(a)); n != len(backColumns) {
		t.Fatalf("%d cells for %d columns", n, len(backColumns))
	}
	a.Back.Reason, a.Back.BannedBy = "cheating", "Admin1"
	d := attemptDetails(a)
	styles := map[string]string{}
	for _, r := range d.rows {
		for _, p := range r.pieces {
			styles[p.style] = p.text
		}
	}
	if styles["admin"] != "Admin1" || styles["reason"] != "cheating" {
		t.Fatalf("not highlighted: %+v", styles)
	}
	if got := d.String(); !strings.HasPrefix(got, "BANNED PLAYER IS BACK\nTom_2 is Tom\n") || !strings.Contains(got, "\nResult: Let in (trial), 90 of 100") {
		t.Fatalf("got %q", got)
	}
	if got := statusText(true); got != "TRIAL MODE, nobody is blocked" {
		t.Fatalf("got %q", got)
	}
}

func TestTrustedRow(t *testing.T) {
	if n := len(trustedRow(wire.Trusted{})); n != len(trustedColumns) {
		t.Fatalf("%d cells for %d columns", n, len(trustedColumns))
	}
	if got := trustedDetails(wire.Trusted{Name: "Tom", Note: "brother"}).String(); !strings.Contains(got, "name and IP") || !strings.HasSuffix(got, "Note: brother") {
		t.Fatalf("got %q", got)
	}
}

func TestOnline(t *testing.T) {
	if n := len(onlineRow(wire.Player{})); n != len(onlineColumns) {
		t.Fatalf("%d cells for %d columns", n, len(onlineColumns))
	}
	for name, want := range map[string]string{"1 day": "1d", "30 days": "30d"} {
		if got := commandDuration(name); got != want {
			t.Fatalf("%s: got %q", name, got)
		}
	}
	if got := quoted("Two Words"); got != `"Two Words"` {
		t.Fatalf("got %q", got)
	}
	if got := serverText(wire.Players{}); got != "No game server connected" {
		t.Fatalf("got %q", got)
	}
}

func TestDurationsAreComplete(t *testing.T) {
	for _, n := range durationNames {
		if _, ok := durationDays[n]; !ok {
			t.Errorf("%q would ban forever by mistake", n)
		}
	}
	if got := durationSeconds("7 days"); got != 7*24*3600 {
		t.Fatalf("got %d", got)
	}
}

func TestDetails(t *testing.T) {
	got := attemptDetails(wire.Attempt{Action: "block", Score: 85, First: time.Now(), Reasons: []string{"one", "two"}}).String()
	if !strings.Contains(got, "Result: Blocked, 85 of 100") || !strings.Contains(got, "\nWhy: • one\n• two") {
		t.Fatalf("got %q", got)
	}
	if got := banDetails(wire.Ban{}).String(); !strings.Contains(got, "Expires: Never") || !strings.Contains(got, "Account: not known") {
		t.Fatalf("got %q", got)
	}
}

func TestClientFromConfig(t *testing.T) {
	base := "protect:\n  - {name: a, port: 40000, protocol: udp}\n"
	const token = "0123456789abcdef0123456789abcdef"
	cases := map[string]string{ // config -> host, or "" for an error
		base: "",
		base + "api: {listen: '127.0.0.1:8787', token: " + token + "}\n": "127.0.0.1:8787",
		base + "api: {listen: '0.0.0.0:8787', token: " + token + "}\n":   "127.0.0.1:8787",
		base + "api: {listen: '[::]:8787', token: " + token + "}\n":      "[::1]:8787",
	}
	for body, want := range cases {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		c, use, err := clientFromConfig(path)
		if (err == nil) != (want != "") || (err == nil && (c.Host() != want || use != "game")) {
			t.Errorf("got %v, want host %q", err, want)
		}
	}
}

func TestLongerThanAsked(t *testing.T) {
	now := time.Now()
	day, year := now.Add(24*time.Hour), now.AddDate(1, 0, 0)
	req := wire.BanRequest{DurationSeconds: 24 * 3600}
	if s := longerThanAsked(req, wire.BanResult{Expires: &day}, now); s != "" {
		t.Errorf("as asked: got %q", s)
	}
	if s := longerThanAsked(wire.BanRequest{}, wire.BanResult{}, now); s != "" {
		t.Errorf("forever: got %q", s)
	}
	for _, end := range []*time.Time{nil, &year} {
		if s := longerThanAsked(req, wire.BanResult{Expires: end}, now); s == "" {
			t.Errorf("end %v: want a note", end)
		}
	}
	if s := unbanWarning(wire.Ban{SameUser: []string{"203.0.113.9"}}); !strings.Contains(s, "203.0.113.9") {
		t.Errorf("got %q", s)
	}
}
