package score

import (
	"slices"
	"testing"

	"github.com/trapcat-net/trapcat/internal/signals"
)

func sigs(weights ...int) []signals.Signal {
	out := make([]signals.Signal, len(weights))
	for i, w := range weights {
		out[i] = signals.Signal{Name: "s", Weight: w, Reason: "r"}
	}
	return out
}

func TestScore(t *testing.T) {
	s := Scorer{FlagAbove: 50, BlockAbove: 80}
	cases := []struct {
		name    string
		weights []int
		score   int
		action  Action
	}{
		{"no signals", nil, 0, Allow},
		{"at flag threshold", []int{50}, 50, Allow},
		{"just above flag", []int{30, 21}, 51, Flag},
		{"at block threshold", []int{80}, 80, Flag},
		{"above block", []int{60, 25}, 85, Block},
		{"clamped high", []int{90, 90}, 100, Block},
		{"clamped low", []int{-40, 10}, 0, Allow},
		{"vouching signal", []int{70, -30}, 40, Allow},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := s.Score(sigs(c.weights...))
			if d.Score != c.score || d.Action != c.action {
				t.Fatalf("got score %d %s, want %d %s", d.Score, d.Action, c.score, c.action)
			}
		})
	}
}

func TestReasons(t *testing.T) {
	d := Decision{Signals: []signals.Signal{{Reason: "a"}, {Reason: "b"}}}
	if got := d.Reasons(); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("Reasons() = %v", got)
	}
}

func TestActionString(t *testing.T) {
	for a, want := range map[Action]string{Allow: "allow", Flag: "flag", Block: "block", Action(9): "unknown"} {
		if a.String() != want {
			t.Fatalf("%d.String() = %q, want %q", a, a.String(), want)
		}
	}
}
