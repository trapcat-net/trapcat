// Package version holds build information for the trapcat binary.
package version

// These are overridden at build time with -ldflags, e.g.
//
//	go build -ldflags "-X github.com/trapcat-net/trapcat/internal/version.Build=1"
//
// Build counts public releases: Build 1, Build 2, … Each codename
// (Paw, then Tom) spans many builds.
var (
	Codename = "Paw"
	Build    = "dev"
	Commit   = "none"
)

// String returns a short human-readable version line, for example
// "trapcat Build 6 · Paw · commit d28d116".
func String() string {
	return "trapcat Build " + Build + " · " + Codename + " · commit " + Commit
}
