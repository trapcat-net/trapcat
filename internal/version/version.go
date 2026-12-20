// Package version holds build information for the trapcat binary.
package version

// These are overridden at build time with -ldflags, e.g.
//
//	go build -ldflags "-X github.com/trapcat-net/trapcat/internal/version.Version=v0.1.0"
var (
	Version  = "v0.1.0-dev"
	Codename = "Paw"
	Commit   = "none"
)

// String returns a short human-readable version line.
func String() string {
	return "trapcat " + Version + " (" + Codename + ") commit " + Commit
}
