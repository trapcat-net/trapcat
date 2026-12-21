package event

import (
	"net/netip"
	"testing"
	"time"
)

func valid() Event {
	return Event{
		Time:        time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
		IP:          netip.MustParseAddr("203.0.113.7"),
		Port:        40000,
		Protocol:    UDP,
		Service:     "game-server",
		Identifiers: map[string]string{IDName: "cat"},
	}
}

func TestValidEvent(t *testing.T) {
	if err := valid().Validate(); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}
}

func TestInvalidEvents(t *testing.T) {
	cases := map[string]func(*Event){
		"no ip":        func(e *Event) { e.IP = netip.Addr{} },
		"bad port":     func(e *Event) { e.Port = 0 },
		"bad protocol": func(e *Event) { e.Protocol = "icmp" },
		"no time":      func(e *Event) { e.Time = time.Time{} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			e := valid()
			mutate(&e)
			if e.Validate() == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestIdentifier(t *testing.T) {
	e := valid()
	if got := e.Identifier(IDName); got != "cat" {
		t.Fatalf("Identifier(name) = %q, want cat", got)
	}
	if got := e.Identifier(IDClientID); got != "" {
		t.Fatalf("missing identifier should be empty, got %q", got)
	}
	e.Identifiers = nil
	if got := e.Identifier(IDName); got != "" {
		t.Fatalf("nil map should give empty identifier, got %q", got)
	}
}
