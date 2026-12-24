package main

import (
	"flag"
	"fmt"
	"strconv"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

// identityFlags are the --name and --client-id flags.
type identityFlags struct {
	name, clientID *string
}

func addIdentityFlags(fs *flag.FlagSet) identityFlags {
	return identityFlags{
		name:     fs.String("name", "", "the user's name"),
		clientID: fs.String("client-id", "", "the user's client ID, as your service reports it"),
	}
}

// addTo checks the flags that were given and adds them to b.
func (f identityFlags) addTo(b *store.Ban) error {
	if *f.name != "" {
		name, err := identity.ParseName(*f.name)
		if err != nil {
			return fmt.Errorf("--name: %w", err)
		}
		b.Names = append(b.Names, name)
	}
	if *f.clientID != "" {
		id, err := identity.ParseClientID(*f.clientID)
		if err != nil {
			return fmt.Errorf("--client-id: %w", err)
		}
		b.ClientIDs = append(b.ClientIDs, id)
	}
	return nil
}

// identifiers returns the flags the way a service would send them.
func (f identityFlags) identifiers() map[string]string {
	return map[string]string{event.IDName: *f.name, event.IDClientID: *f.clientID}
}

// safe returns s, quoted if it holds characters that could mess up the
// terminal. Names and reasons can come from users.
func safe(s string) string {
	if identity.Printable(s) {
		return s
	}
	return strconv.Quote(s)
}
