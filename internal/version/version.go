// Package version holds build information for the trapcat binary.
package version

// These are overridden at build time with -ldflags, e.g.
//
//	go build -ldflags "-X github.com/trapcat-net/trapcat/internal/version.Build=1"
//
// Build counts public releases: Build 1, Build 2, … Each codename
// (Paw, then Tom) spans many builds.
var (
	Version  = "v0.1.0-dev"
	Codename = "Paw"
	Build    = "dev"
	Commit   = "none"
)

// String returns a short human-readable version line, for example
// "trapcat v0.1.0 · Paw · Build 1 · commit d28d116".
func String() string {
	return "trapcat " + Version + " · " + Codename + " · Build " + Build + " · commit " + Commit
}
