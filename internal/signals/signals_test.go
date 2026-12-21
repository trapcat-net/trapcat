package signals

import (
	"context"
	"errors"
	"testing"

	"github.com/trapcat-net/trapcat/internal/event"
)

type fixed struct {
	name string
	sigs []Signal
	err  error
}

func (f fixed) Name() string { return f.name }

func (f fixed) Collect(context.Context, event.Event) ([]Signal, error) {
	return f.sigs, f.err
}

func TestCollectAllMergesSignals(t *testing.T) {
	cs := []Collector{
		fixed{name: "a", sigs: []Signal{{Name: "one", Weight: 10}}},
		fixed{name: "b"},
		fixed{name: "c", sigs: []Signal{{Name: "two", Weight: 20}, {Name: "three", Weight: 5}}},
	}
	got, err := CollectAll(context.Background(), cs, event.Event{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d signals, want 3", len(got))
	}
}

func TestCollectAllKeepsGoingOnError(t *testing.T) {
	boom := errors.New("boom")
	cs := []Collector{
		fixed{name: "broken", err: boom},
		fixed{name: "ok", sigs: []Signal{{Name: "one", Weight: 10}}},
	}
	got, err := CollectAll(context.Background(), cs, event.Event{})
	if !errors.Is(err, boom) {
		t.Fatalf("expected the collector error, got %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("other collectors should still run, got %d signals", len(got))
	}
}

func TestCollectAllStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := CollectAll(ctx, []Collector{fixed{name: "a"}}, event.Event{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
