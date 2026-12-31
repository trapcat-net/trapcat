package serverbans

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/store"
)

const jsonFile = `[
 {"address": "198.51.100.*", "player": "", "reason": "", "time": "2026-12-27T16:22:26+0100"},
 {"address": "198.51.100.7", "player": "Tom", "reason": "cheating - a lot", "time": "2026-12-27T16:22:26+0100"},
 {"address": "203.0.113.50", "player": "", "reason": "[20/05/08 | 17:54:41] Player - BANNED", "time": "2026-12-27T16:22:24+0100"}
]`

const lineFile = "203.0.113.50 [20/05/08 | 17:54:41] Player - BANNED\r\n203.0.113.51 [20/05/08 | 17:54:41] NONE - IP BAN\r\n" +
	"203.0.113.* [20/05/08 | 17:54:41] A - x\r\n\r\n203.0.113.52 [20/05/08 | 17:54:41] Eve - spam - again\r\n203.0.113.53\r\n"

func TestParseFile(t *testing.T) {
	r, err := parseFile([]byte(jsonFile))
	if err != nil || len(r.Bans) != 2 || r.Skipped != 1 {
		t.Fatalf("got %+v %v", r, err)
	}
	if b := r.Bans[0]; b.Names[0] != "Tom" || b.Reason != "cheating - a lot" || b.Created.UTC().Format(time.DateTime) != "2026-12-27 15:22:26" {
		t.Errorf("got %+v", b)
	}
	if b := r.Bans[1]; b.Names[0] != "Player" || b.Reason != "" || b.Created.Format(time.DateOnly) != "2008-05-20" {
		t.Errorf("got %+v, want what the older file said", b)
	}
	r, err = parseFile([]byte(lineFile))
	if err != nil || len(r.Bans) != 4 || r.Skipped != 1 {
		t.Fatalf("got %+v %v", r, err)
	}
	if b := r.Bans[1]; len(b.Names) != 0 || b.Reason != "" {
		t.Errorf("got %+v, want no name", b)
	}
	if b := r.Bans[2]; b.Names[0] != "Eve" || b.Reason != "spam - again" {
		t.Errorf("got %+v", b)
	}
	if r, err := parseFile(nil); err != nil || len(r.Bans) != 0 {
		t.Errorf("an empty file has no bans: %+v %v", r, err)
	}
	if _, err := parseFile([]byte(`[{"address": "198.5`)); err == nil {
		t.Error("half a file must be an error, not an empty list")
	}
}

func TestEntry(t *testing.T) {
	b, err := entry{
		ip: " ::ffff:203.0.113.7 ", name: "T\x1b[2Jom", account: "77", reason: strings.Repeat("ä", 300) + "\xff", by: "Admin\n1",
		expires: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC),
	}.ban()
	if err != nil || b.IP.String() != "203.0.113.7" || b.Names[0] != "T[2Jom" || len(b.ClientIDs) != 1 || b.By != "Admin1" ||
		len([]rune(b.Reason)) != maxReason || !b.Expires.IsZero() || !b.Server {
		t.Errorf("got %+v %v", b, err)
	}
	for _, ip := range []string{"", "0.0.0.0", "255.255.255.255", "203.0.113.*", "fe80::1%eth0", "Tom"} {
		if _, err := (entry{ip: ip}).ban(); err == nil {
			t.Errorf("%q must not be banned", ip)
		}
	}
	if b, err := (entry{ip: "203.0.113.7", account: "0"}).ban(); err != nil || len(b.ClientIDs) != 0 {
		t.Errorf("account 0 is nobody: %+v %v", b, err)
	}
}

func TestParseTime(t *testing.T) {
	for in, want := range map[string]int64{"1798300000": 1798300000, "": 0, "0": 0, "-1": 0, "0000-00-00 00:00:00": 0} {
		got, err := parseTime(in)
		if err != nil || got.IsZero() != (want == 0) || (want != 0 && got.Unix() != want) {
			t.Errorf("%q: got %v %v", in, got, err)
		}
	}
	if got, err := parseTime("2026-12-27 16:00:00"); err != nil || got.Local().Format(time.DateTime) != "2026-12-27 16:00:00" {
		t.Errorf("got %v %v", got, err)
	}
	for _, bad := range []string{"tomorrow", "1798300000000"} {
		if _, err := parseTime(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

// saver records what the follower saves.
type saver struct {
	mu   sync.Mutex
	sets [][]store.Ban
}

func (s *saver) SetServerBans(_ context.Context, bans []store.Ban) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sets = append(s.sets, bans)
	return nil
}

type fake struct {
	mu    sync.Mutex
	r     Result
	err   error
	reads int
}

func (f *fake) Read(context.Context) (Result, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.r, true, f.err
}
func (*fake) String() string { return "fake" }
func (*fake) Close() error   { return nil }

func TestFollower(t *testing.T) {
	src, st := &fake{}, &saver{}
	_ = src.r.add(entry{ip: "203.0.113.7"})
	f := &Follower{open: func() (Source, error) { return src, nil }, every: time.Millisecond, store: st, log: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.Run(ctx); close(done) }()

	// step changes the source and waits until it was read three more times.
	step := func(change func()) int {
		src.mu.Lock()
		change()
		until := src.reads + 3
		src.mu.Unlock()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			src.mu.Lock()
			reads := src.reads
			src.mu.Unlock()
			if reads >= until {
				break
			}
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		return len(st.sets)
	}
	if n := step(func() {}); n != 1 {
		t.Errorf("got %d saves, want only one while nothing changes", n)
	}
	if n := step(func() { src.r, src.err = Result{}, errors.New("down") }); n != 1 {
		t.Errorf("got %d saves; a failure must keep the last copy", n)
	}
	if n := step(func() { src.err = nil }); n != 2 || len(st.sets[1]) != 0 {
		t.Errorf("got %d saves; everybody was unbanned", n)
	}
	cancel()
	<-done
}

func TestFileIsReadOnlyWhenItChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bans.json")
	src, _ := Open(config.ServerBans{File: path})
	if _, _, err := src.Read(t.Context()); err == nil {
		t.Error("a missing file is an error, so that the last copy stays")
	}
	write := func(s string, ago time.Duration) {
		_ = os.WriteFile(path, []byte(s), 0o600)
		at := time.Now().Add(-ago)
		_ = os.Chtimes(path, at, at)
	}
	write(jsonFile, time.Hour)
	if r, changed, err := src.Read(t.Context()); err != nil || !changed || len(r.Bans) != 2 {
		t.Errorf("got %+v %v %v", r, changed, err)
	}
	if _, changed, err := src.Read(t.Context()); err != nil || changed {
		t.Errorf("got %v %v, want no change", changed, err)
	}
	write("[]", time.Minute)
	if r, changed, err := src.Read(t.Context()); err != nil || !changed || len(r.Bans) != 0 {
		t.Errorf("got %+v %v %v", r, changed, err)
	}
}

func FuzzParseFile(f *testing.F) {
	f.Add([]byte(`[{"ip":"192.0.2.1","name":"Tom"}]`))
	f.Add([]byte("192.0.2.1 [12/30/26 | 12:00:00] Tom - BAN\nbanip 0 192.0.2.7\n"))
	f.Fuzz(func(_ *testing.T, data []byte) { _, _ = parseFile(data) })
}
