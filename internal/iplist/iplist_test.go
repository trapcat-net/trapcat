package iplist

import (
	"fmt"
	"math/rand/v2"
	"net/netip"
	"strings"
	"testing"
)

func mustParse(t testing.TB, list string) (*Set, Stats) {
	t.Helper()
	s, st, err := Parse(strings.NewReader(list))
	if err != nil {
		t.Fatal(err)
	}
	return s, st
}

func TestContains(t *testing.T) {
	s, st := mustParse(t, `
# VPN ranges
10.0.0.0/24
192.0.2.7            ; single address
2001:db8::/32
not-an-ip
300.1.1.1/8
`)
	if st.Entries != 3 || st.Skipped != 2 {
		t.Fatalf("stats = %+v, want 3 entries and 2 skipped", st)
	}
	cases := map[string]bool{
		"10.0.0.0":                               true,
		"10.0.0.255":                             true,
		"10.0.1.0":                               false,
		"9.255.255.255":                          false,
		"192.0.2.7":                              true,
		"192.0.2.8":                              false,
		"2001:db8::1":                            true,
		"2001:db8:ffff:ffff:ffff:ffff:ffff:ffff": true,
		"2001:db9::":                             false,
		"::ffff:10.0.0.5":                        true, // IPv4-mapped form of a listed IPv4 address
	}
	for ip, want := range cases {
		if got := s.Contains(netip.MustParseAddr(ip)); got != want {
			t.Errorf("Contains(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestTooWideRangesAreSkipped(t *testing.T) {
	s, st := mustParse(t, "0.0.0.0/0\n128.0.0.0/1\n::/0\n2000::/3\n::ffff:0:0/96\n10.0.0.0/8\n")
	if st.Skipped != 5 || st.Entries != 1 || s.Contains(netip.MustParseAddr("203.0.113.7")) || s.Contains(netip.MustParseAddr("2001:db8::1")) {
		t.Fatalf("stats = %+v", st)
	}
}

func FuzzParse(f *testing.F) {
	f.Add("10.0.0.0/24\n::ffff:1.2.3.4/100 # x\n2001:db8::/32;")
	f.Fuzz(func(t *testing.T, list string) {
		s, st, err := Parse(strings.NewReader(list))
		if err == nil && (st.Ranges > st.Entries || (st.Entries == 0) != (s.Len() == 0)) {
			t.Fatalf("stats = %+v", st)
		}
	})
}

func TestMergeOverlappingAndTouching(t *testing.T) {
	s, st := mustParse(t, "10.0.0.0/25\n10.0.0.128/25\n10.0.0.64/26\n10.0.2.0/24\n10.0.0.5\n")
	if st.Ranges != 2 {
		t.Fatalf("want 2 merged ranges (10.0.0.0/24 and 10.0.2.0/24), got %d", st.Ranges)
	}
	if !s.Contains(netip.MustParseAddr("10.0.0.200")) || s.Contains(netip.MustParseAddr("10.0.1.1")) {
		t.Fatal("merged ranges give wrong answers")
	}
}

func TestEdgesOfAddressSpace(t *testing.T) {
	var all strings.Builder
	for i := range 256 {
		fmt.Fprintf(&all, "%d.0.0.0/8\n", i)
	}
	s, _ := mustParse(t, all.String())
	for _, ip := range []string{"0.0.0.0", "255.255.255.255", "8.8.8.8"} {
		if !s.Contains(netip.MustParseAddr(ip)) {
			t.Fatalf("the whole address space should contain %s", ip)
		}
	}
	if s.Contains(netip.MustParseAddr("2001:db8::1")) {
		t.Fatal("an IPv4 list must not match IPv6 addresses")
	}
	s, _ = mustParse(t, "255.255.255.254/31\n255.255.255.255\n")
	if s.Len() != 1 || !s.Contains(netip.MustParseAddr("255.255.255.255")) {
		t.Fatalf("top of the address space: len %d", s.Len())
	}
}

func TestEmptyAndNil(t *testing.T) {
	s, st := mustParse(t, "# nothing here\n\n")
	if s.Len() != 0 || st.Entries != 0 || s.Contains(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("empty list should contain nothing")
	}
	var nilSet *Set
	if nilSet.Contains(netip.MustParseAddr("1.1.1.1")) || nilSet.Len() != 0 {
		t.Fatal("nil set should contain nothing")
	}
	if s.Contains(netip.Addr{}) {
		t.Fatal("invalid address should not match")
	}
}

// TestMatchesBruteForce compares the binary search with a simple loop
// over random ranges and addresses.
func TestMatchesBruteForce(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var b strings.Builder
	var prefixes []netip.Prefix
	for range 2000 {
		a := netip.AddrFrom4([4]byte{byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256)), 0})
		p := netip.PrefixFrom(a, 16+r.IntN(17)).Masked()
		prefixes = append(prefixes, p)
		fmt.Fprintln(&b, p)
	}
	s, _ := mustParse(t, b.String())
	for range 20000 {
		ip := netip.AddrFrom4([4]byte{byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256))})
		want := false
		for _, p := range prefixes {
			if p.Contains(ip) {
				want = true
				break
			}
		}
		if got := s.Contains(ip); got != want {
			t.Fatalf("Contains(%s) = %v, brute force says %v", ip, got, want)
		}
	}
}

func BenchmarkContains(b *testing.B) {
	r := rand.New(rand.NewPCG(3, 4))
	var sb strings.Builder
	for range 50000 {
		fmt.Fprintf(&sb, "%d.%d.%d.0/24\n", r.IntN(256), r.IntN(256), r.IntN(256))
	}
	s, _ := mustParse(b, sb.String())
	ip := netip.MustParseAddr("203.0.113.7")
	b.ResetTimer()
	for b.Loop() {
		s.Contains(ip)
	}
}
