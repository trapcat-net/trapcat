// Package event describes a single connection attempt that trapcat judges.
package event

import (
	"errors"
	"fmt"
	"net/netip"
	"time"
)

// Protocol is the transport protocol of a connection.
type Protocol string

// Supported protocols.
const (
	TCP Protocol = "tcp"
	UDP Protocol = "udp"
)

// Well-known identifier keys. Integrations may add their own.
const (
	IDName     = "name"      // display or account name
	IDClientID = "client_id" // client or device identifier reported by the service
)

// Event is one connection to a protected service.
type Event struct {
	Time     time.Time  // when the connection was seen
	IP       netip.Addr // remote address
	Port     int        // local port of the protected service
	Protocol Protocol   // tcp or udp
	Service  string     // name of the protected service from the config

	// Identifiers holds what the service knows about the user,
	// for example IDName or IDClientID. It may be empty.
	Identifiers map[string]string
}

// Identifier returns the identifier stored under key, or "" if there is none.
func (e Event) Identifier(key string) string {
	return e.Identifiers[key]
}

// Validate reports whether the event has the fields trapcat needs.
func (e Event) Validate() error {
	var errs []error
	if !e.IP.IsValid() {
		errs = append(errs, errors.New("event: IP is missing"))
	}
	if e.Port < 1 || e.Port > 65535 {
		errs = append(errs, fmt.Errorf("event: port %d is out of range 1-65535", e.Port))
	}
	if e.Protocol != TCP && e.Protocol != UDP {
		errs = append(errs, fmt.Errorf("event: protocol must be tcp or udp, got %q", e.Protocol))
	}
	if e.Time.IsZero() {
		errs = append(errs, errors.New("event: time is missing"))
	}
	return errors.Join(errs...)
}
