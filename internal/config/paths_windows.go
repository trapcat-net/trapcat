package config

import (
	"os"
	"path/filepath"
)

// DefaultPath is where trapcat looks for its configuration when none is given.
var DefaultPath = filepath.Join(DataDir, "config.yaml")

// DataDir is where trapcat keeps its data unless the config says otherwise.
var DataDir = dataDir()

func dataDir() string {
	dir := os.Getenv("ProgramData")
	if !filepath.IsAbs(dir) {
		dir = `C:\ProgramData`
	}
	return filepath.Join(dir, "Trapcat")
}
