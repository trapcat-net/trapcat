package version

import "testing"

func TestString(t *testing.T) {
	old := [4]string{Version, Codename, Build, Commit}
	t.Cleanup(func() { Version, Codename, Build, Commit = old[0], old[1], old[2], old[3] })

	Version, Codename, Build, Commit = "v0.1.0", "Paw", "1", "d28d116"
	want := "trapcat v0.1.0 · Paw · Build 1 · commit d28d116"
	if got := String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}
