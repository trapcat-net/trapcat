package config

import "fmt"

// What trapcat is used for. The admin window leaves out what does not fit;
// the decisions are the same for all.
const (
	UseGame   = "game"   // a game server: who is online, kick, cooldown
	UseApp    = "app"    // a website or app with accounts
	UseServer = "server" // a server without accounts: only IPs are known
)

// ValidUse reports whether use is one of the above.
func ValidUse(use string) error {
	switch use {
	case UseGame, UseApp, UseServer:
		return nil
	}
	return fmt.Errorf("use: %q must be %s, %s or %s", use, UseGame, UseApp, UseServer)
}
