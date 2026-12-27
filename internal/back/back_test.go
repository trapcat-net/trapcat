package back

import (
	"strings"
	"testing"
	"time"
)

func TestReport(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 30, 0, 0, time.Local)
	r := Report{
		Name: "Tom_2", Banned: []string{"Tom"},
		Old:      Network{IP: "203.0.113.7", Provider: "Home Net", Country: "Kosovo"},
		New:      Network{IP: "198.51.100.20", Provider: "VPN Company", Country: "Netherlands", Kind: "VPN"},
		BannedAt: now.Add(-time.Hour), BannedBy: "Admin1", Reason: "cheating",
		Evidence: []string{"same account", "uses a VPN"},
	}
	want := `BANNED PLAYER IS BACK: Tom_2 is Tom
Old IP: 203.0.113.7  Home Net, Kosovo
New IP: 198.51.100.20  VPN Company, Netherlands (VPN)
Banned: yesterday by Admin1, reason: cheating
Evidence: same account, uses a VPN`
	if got := r.Title() + "\n" + strings.Join(r.Lines(now), "\n"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTitle(t *testing.T) {
	for want, r := range map[string]Report{
		"Tom":              {Name: "Tom", Banned: []string{"Tom"}},
		"Tom_2":            {Name: "Tom_2"},
		"Tom_2 is A or B":  {Name: "Tom_2", Banned: []string{"A", "B"}},
		"192.0.2.1 is Tom": {New: Network{IP: "192.0.2.1"}, Banned: []string{"Tom"}},
	} {
		if got := r.Title(); got != "BANNED PLAYER IS BACK: "+want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestDay(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	for want, ago := range map[string]time.Duration{
		"today": time.Hour, "yesterday": 13 * time.Hour, "5 days ago": 5 * 24 * time.Hour, "on 2026-10-28": 60 * 24 * time.Hour,
	} {
		if got := Day(now.Add(-ago), now); got != want {
			t.Errorf("%s ago: got %q, want %q", ago, got, want)
		}
	}
}

func TestOwner(t *testing.T) {
	if got := (Network{IP: "192.0.2.1", Kind: "VPN"}).String(); got != "192.0.2.1  (VPN)" {
		t.Errorf("got %q", got)
	}
}
