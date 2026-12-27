// Package signals defines the evidence that trapcat collects about a
// connection, and the collectors that produce it.
package signals

import (
	"context"
	"errors"
	"fmt"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
)

// Signal is one piece of evidence that a connection may belong to a banned user.
type Signal struct {
	Name   string // short machine name, e.g. "banned_ip" or "vpn"
	Weight int    // how much it adds to the risk score, 0-100
	Reason string // human-readable explanation, shown in logs and `trapcat explain`

	Evidence string // the same in two or three words, e.g. "same account"
	Ban      *Match // the ban that this points to, or nil
}

// Match is a ban that a signal points to.
type Match struct {
	store.Ban
	Name string // the banned name that matched, if that is what matched
}

// Collector looks at an event and returns the signals it found.
// A collector that finds nothing returns no signals and no error. One
// that fails halfway may return what it found together with the error.
type Collector interface {
	Name() string
	Collect(ctx context.Context, ev event.Event) ([]Signal, error)
}

// CollectAll runs every collector on ev and returns all signals found.
// A failing collector does not stop the others: its error is returned
// together with the signals the other collectors produced.
func CollectAll(ctx context.Context, collectors []Collector, ev event.Event) ([]Signal, error) {
	var (
		all  []Signal
		errs []error
	)
	for _, c := range collectors {
		if err := ctx.Err(); err != nil {
			return all, err
		}
		sigs, err := c.Collect(ctx, ev)
		if err != nil {
			errs = append(errs, fmt.Errorf("collector %s: %w", c.Name(), err))
		}
		all = append(all, sigs...)
	}
	return all, errors.Join(errs...)
}
