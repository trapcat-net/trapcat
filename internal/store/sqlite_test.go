package store

import (
	"path/filepath"
	"testing"
)

func TestSQLitePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "trapcat.db")
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddBan(ctx, Ban{IP: ip1, Reason: "cheating"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	b, err := s.Ban(ctx, ip1)
	if err != nil {
		t.Fatalf("ban should survive a restart: %v", err)
	}
	if b.Reason != "cheating" {
		t.Fatalf("reason = %q, want cheating", b.Reason)
	}
}

func TestSQLiteRejectsInvalidIP(t *testing.T) {
	s, err := OpenSQLite(ctx, filepath.Join(t.TempDir(), "trapcat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := s.AddBan(ctx, Ban{}); err == nil {
		t.Fatal("ban without IP should be rejected")
	}
}
