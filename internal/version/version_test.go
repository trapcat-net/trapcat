package version

import "testing"

func TestString(t *testing.T) {
	old := [3]string{Codename, Build, Commit}
	t.Cleanup(func() { Codename, Build, Commit = old[0], old[1], old[2] })

	Codename, Build, Commit = "Paw", "6", "d28d116"
	want := "trapcat Build 6 · Paw · commit d28d116"
	if got := String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}
