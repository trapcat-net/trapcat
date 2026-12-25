package agent

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/honeypot"
	"github.com/trapcat-net/trapcat/internal/store"
)

func TestOnlySuspiciousUsersAreRecorded(t *testing.T) {
	a, _ := newTestAgent(t)
	bad := ev(banned)
	bad.Identifiers = map[string]string{event.IDName: "Tom", event.IDClientID: "a1b2c3"}
	for _, e := range []event.Event{bad, bad, ev(clean)} {
		if _, err := a.Handle(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Evaluate(ctx, ev(banned)); err != nil { // explain records nothing
		t.Fatal(err)
	}
	got, err := a.Store.Attempts(ctx, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v %v", got, err)
	}
	if g := got[0]; g.Name != "Tom" || g.Tries != 2 || g.Action != "flag" || g.ClientID == "" || g.ClientID == "a1b2c3" || len(g.Reasons) != 1 {
		t.Fatalf("got %+v", g)
	}
}

func TestRecordingCanBeTurnedOff(t *testing.T) {
	a, _ := newTestAgent(t)
	a.KeepAttempts = 0
	_, _ = a.Handle(ctx, ev(banned))
	if got, _ := a.Store.Attempts(ctx, 10); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestOldAttemptsArePruned(t *testing.T) {
	a, _ := newTestAgent(t)
	now := time.Now()
	_ = a.Store.RecordAttempt(ctx, store.Attempt{IP: banned, Name: "old", Last: now.Add(-a.KeepAttempts - time.Hour)})
	_ = a.Store.RecordAttempt(ctx, store.Attempt{IP: banned, Name: "new", Last: now})
	c, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	a.pruneAttempts(c, time.Hour)
	if got, _ := a.Store.Attempts(ctx, 10); len(got) != 1 || got[0].Name != "new" {
		t.Fatalf("got %+v", got)
	}
}

func TestRunServesHoneypot(t *testing.T) {
	a, _ := newTestAgent(t)
	a.Honeypot = config.Honeypot{Listen: freeAddr(t), Ban: true}
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(c) }()

	addr := a.Honeypot.Listen
	var conn net.Conn
	deadline := time.Now().Add(5 * time.Second)
	for {
		var err error
		if conn, err = net.Dial("tcp", addr); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("honeypot did not come up: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = conn.Close()

	// The connection (from loopback) is recorded but, being loopback, not banned.
	var got []store.Attempt
	for time.Now().Before(deadline) {
		if got, _ = a.Store.Attempts(ctx, 10); len(got) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(got) != 1 || got[0].Service != honeypot.Service || got[0].Action != "block" {
		t.Fatalf("got %+v", got)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop")
	}
}
