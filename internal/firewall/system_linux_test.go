package firewall

import (
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoggedIn(t *testing.T) {
	old := sessions
	defer func() { sessions = old }()
	sessions = t.TempDir()
	for name, data := range map[string]string{
		"1": "UID=0\nREMOTE=1\nREMOTE_HOST=203.0.113.5\nSERVICE=sshd\n",
		"2": "UID=0\nREMOTE=0\n",
		"3": "REMOTE_HOST=home.example\n",
	} {
		if err := os.WriteFile(filepath.Join(sessions, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := loggedIn(); len(got) != 1 || got[0] != ip("203.0.113.5") {
		t.Fatalf("got %v", got)
	}
}

// TestNFTables changes a real firewall, so it only runs when asked to, in a
// network of its own: see .github/workflows/ci.yml.
func TestNFTables(t *testing.T) {
	if os.Getenv("TRAPCAT_NFT_TEST") == "" {
		t.Skip("set TRAPCAT_NFT_TEST to change a real firewall")
	}
	fw, err := New("nftables")
	if err != nil {
		t.Fatal(err)
	}
	reach := func(addr string) bool {
		return exec.Command("ip", "netns", "exec", "visitor", "ping", "-c1", "-W1", "-I", addr, target(addr)).Run() == nil
	}
	const v4, other, v6 = "203.0.113.7", "203.0.113.8", "2001:db8:1:2::5"
	apply := func(b Blocks) {
		t.Helper()
		if err := fw.Apply(ctx, b); err != nil {
			t.Fatal(err)
		}
		if err := fw.Working(ctx); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, a, b, c bool) {
		t.Helper()
		if x, y, z := reach(v4), reach(other), reach(v6); x != a || y != b || z != c {
			t.Fatalf("%s: %s %v, %s %v, %s %v; want %v %v %v", when, v4, x, other, y, v6, z, a, b, c)
		}
	}
	defer func() { _ = fw.Clear(ctx) }()
	apply(Blocks{})
	want("nobody is banned", true, true, true)
	apply(Blocks{netip.MustParsePrefix(v4 + "/32"): {}, netip.MustParsePrefix("2001:db8:1:2::/64"): time.Now().Add(6 * time.Second)})
	want("banned", false, true, false)
	time.Sleep(7 * time.Second)
	want("the kernel ends a block by itself", false, true, true)
	apply(Blocks{netip.MustParsePrefix(other + "/32"): {}})
	want("another ban", true, false, true)
	if out, err := exec.Command("nft", "flush", "ruleset").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if fw.Working(ctx) == nil {
		t.Error("the blocks are gone and nobody notices")
	}
	apply(Blocks{netip.MustParsePrefix(other + "/32"): {}})
	if err := fw.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	want("open again", true, true, true)

	many := Blocks{}
	for i := range 20_000 {
		many[netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(i / 256), byte(i)}), 32)] = time.Now().Add(time.Hour)
	}
	start := time.Now()
	apply(many)
	t.Logf("20,000 blocks took %v", time.Since(start))
}

func target(addr string) string {
	if strings.Contains(addr, ":") {
		return "2001:db8:1:1::1"
	}
	return "203.0.113.1"
}
