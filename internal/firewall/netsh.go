package firewall

import (
	"context"
	"fmt"
	"strings"
)

const (
	// winRule starts the names of trapcat's rules, which end in a number.
	winRule = "Trapcat bans "
	// perRule is how many addresses one rule has: a command line has a limit.
	perRule = 200
)

// netsh keeps rules in the Windows firewall. They go on when trapcat ends,
// so it removes those of an earlier run first.
type netsh struct {
	run   func(ctx context.Context, args ...string) error
	state func() error // whether the Windows firewall is on

	started bool
	rules   []string // the addresses of each rule
}

func ruleName(i int) string { return fmt.Sprintf("name=%s%d", winRule, i+1) }

func (n *netsh) Apply(ctx context.Context, b Blocks) error {
	if !n.started {
		if err := n.Clear(ctx); err != nil {
			return err
		}
	}
	want := winRules(b)
	for i, addrs := range want {
		var err error
		switch {
		case i >= len(n.rules):
			err = n.run(ctx, "add", "rule", ruleName(i), "dir=in", "action=block", "remoteip="+addrs,
				"description=IPs that are banned in Trapcat. Trapcat changes and removes this rule.")
			if err == nil {
				n.rules = append(n.rules, addrs)
			}
		case n.rules[i] != addrs:
			if err = n.run(ctx, "set", "rule", ruleName(i), "new", "remoteip="+addrs); err == nil {
				n.rules[i] = addrs
			}
		}
		if err != nil {
			n.started = false // start over
			return err
		}
	}
	for len(n.rules) > len(want) {
		last := len(n.rules) - 1
		if err := n.run(ctx, "delete", "rule", ruleName(last)); err != nil {
			n.started = false
			return err
		}
		n.rules = n.rules[:last]
	}
	return nil
}

func (n *netsh) Working(ctx context.Context) error {
	if err := n.state(); err != nil {
		return err
	}
	if len(n.rules) == 0 {
		return nil
	}
	if err := n.run(ctx, "show", "rule", ruleName(0)); err != nil {
		n.started = false
		return fmt.Errorf("the rules of trapcat are gone: %w", err)
	}
	return nil
}

// Clear deletes all rules of trapcat. netsh fails when there is no rule
// with a name, which is how the last one is found.
func (n *netsh) Clear(ctx context.Context) error {
	missing := 0
	for i := 0; missing < 3; i++ {
		if n.run(ctx, "delete", "rule", ruleName(i)) != nil {
			missing++
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	n.rules, n.started = nil, true
	return nil
}

// winRules spreads the addresses over rules.
func winRules(b Blocks) []string {
	var out, addrs []string
	for _, p := range b.sorted() {
		if addrs = append(addrs, show(p)); len(addrs) == perRule {
			out, addrs = append(out, strings.Join(addrs, ",")), nil
		}
	}
	if len(addrs) > 0 {
		out = append(out, strings.Join(addrs, ","))
	}
	return out
}
