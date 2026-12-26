package watch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"
)

func TestWatcher(t *testing.T) {
	cases := map[string]struct {
		checks string // one check per letter: . answers, x fails
		refuse int    // how many alerts fail before one gets through
		want   []string
	}{
		"healthy":              {"......", 0, nil},
		"short restart":        {"..xx..xx..", 0, nil},
		"outage":               {".xxxxx..", 0, []string{"down 20s", "up 50s"}},
		"down from the start":  {"xxx.", 0, []string{"down 20s", "up 30s"}},
		"two outages":          {"xxx.xxx.", 0, []string{"down 20s", "up 30s", "down 20s", "up 30s"}},
		"alert fails at first": {"xxxxx.", 2, []string{"down 40s", "up 50s"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var got []string
			answers, refuse := true, c.refuse
			w := &Watcher{
				Failures: 3,
				Log:      slog.New(slog.DiscardHandler),
				Check: func(context.Context) error {
					if answers {
						return nil
					}
					return errors.New("no answer")
				},
				Alert: func(_ context.Context, up bool, d time.Duration) error {
					if refuse > 0 {
						refuse--
						return errors.New("offline")
					}
					got = append(got, fmt.Sprintf("%s %s", map[bool]string{true: "up", false: "down"}[up], d))
					return nil
				},
			}
			now := time.Now()
			for i, r := range c.checks {
				answers = r == '.'
				w.tick(context.Background(), now.Add(time.Duration(i)*10*time.Second))
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := &Watcher{
		Interval: time.Hour, Failures: 1, Log: slog.New(slog.DiscardHandler),
		Check: func(context.Context) error { cancel(); return errors.New("cut short") },
		Alert: func(context.Context, bool, time.Duration) error { t.Error("no alert while stopping"); return nil },
	}
	w.Run(ctx)
}
