package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackup(t *testing.T) {
	cfg := testConfig(t)
	file := filepath.Join(t.TempDir(), "copy.db")
	if code, _, errOut := trapcat("backup", file, "--config", cfg); code != 1 || !strings.Contains(errOut, "no database") {
		t.Fatalf("without a database: exit %d %q", code, errOut)
	}
	trapcat("ban", "203.0.113.7", "--name", "Tom", "--config", cfg)
	if code, out, errOut := trapcat("backup", file, "--config", cfg); code != 0 || !strings.Contains(out, "1 active ban") {
		t.Fatalf("exit %d %q %q", code, out, errOut)
	}
	if code, _, errOut := trapcat("backup", file, "--config", cfg); code != 1 || !strings.Contains(errOut, "already exists") {
		t.Fatalf("a second time: exit %d %q", code, errOut)
	}

	// The copy works in place of a database.
	other := testConfig(t)
	data, err := os.ReadFile(other) //nolint:gosec // G304: made by this test
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(data), "path: ")
	target, _, _ := strings.Cut(rest, "\n")
	if err := os.Rename(file, strings.Trim(strings.TrimSpace(target), `"'`)); err != nil {
		t.Fatal(err)
	}
	if _, out, errOut := trapcat("bans", "--config", other); !strings.Contains(out, "203.0.113.7") || !strings.Contains(out, "Tom") {
		t.Fatalf("restored: %q %q", out, errOut)
	}
}
