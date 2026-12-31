package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewDatabaseIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("rights come from the folder on Windows")
	}
	path := filepath.Join(t.TempDir(), "trapcat.db")
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	files, _ := filepath.Glob(path + "*")
	for _, f := range files {
		if info, err := os.Stat(f); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v %v, others can read it", f, info.Mode(), err)
		}
	}
	if len(files) < 2 {
		t.Errorf("found only %v", files)
	}
}
