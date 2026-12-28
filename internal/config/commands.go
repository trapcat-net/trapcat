package config

import (
	"fmt"

	"github.com/trapcat-net/trapcat/internal/identity"
)

// Commands are the commands that admins type in the game, such as /tcban.
type Commands struct {
	// Admins are the accounts that may use them, by the same ID that the
	// service sends as client_id. Names would not be safe: anybody can join
	// with the name of an admin.
	Admins []string `yaml:"admins"`
}

// AdminIDs returns the hashed account IDs.
func (c Commands) AdminIDs() []identity.ClientID {
	out := make([]identity.ClientID, 0, len(c.Admins))
	for _, raw := range c.Admins {
		if id, err := identity.ParseClientID(raw); err == nil {
			out = append(out, id)
		}
	}
	return out
}

func (c Commands) validate() []error {
	var errs []error
	for i, raw := range c.Admins {
		if _, err := identity.ParseClientID(raw); err != nil {
			errs = append(errs, fmt.Errorf("commands.admins[%d]: %w", i, err))
		}
	}
	return errs
}
