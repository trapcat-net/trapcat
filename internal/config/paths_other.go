//go:build !windows

package config

// DefaultPath is where trapcat looks for its configuration when none is given.
const DefaultPath = "/etc/trapcat/config.yaml"

// DataDir is where trapcat keeps its data unless the config says otherwise.
const DataDir = "/var/lib/trapcat"
