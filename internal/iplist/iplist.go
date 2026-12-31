// Package iplist holds large lists of IP ranges, such as VPN, datacenter
// or Tor exit addresses, and answers "is this IP in the list?" quickly.
package iplist

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
)

// Set is an immutable set of IP ranges. Lookups are a binary search, so
// a list with hundreds of thousands of ranges still answers in well under
// a microsecond. A Set is safe for concurrent use.
type Set struct {
	v4, v6 []span
}

// span is an inclusive address range.
type span struct{ lo, hi netip.Addr }

// Stats describes what Parse read.
type Stats struct {
	Entries int // valid lines
	Skipped int // lines that were not an IP or CIDR
	Ranges  int // ranges after merging overlaps
}

// Parse reads one IP address or CIDR prefix per line. Blank lines and
// comments starting with # or ; are ignored, and invalid lines and
// ranges that are far too wide are counted in Stats.Skipped instead of failing the whole list.
func Parse(r io.Reader) (*Set, Stats, error) {
	var (
		st     Stats
		v4, v6 []span
	)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		s, ok := parseSpan(line)
		if !ok {
			st.Skipped++
			continue
		}
		st.Entries++
		if s.lo.Is4() {
			v4 = append(v4, s)
		} else {
			v6 = append(v6, s)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, st, fmt.Errorf("read list: %w", err)
	}
	set := &Set{v4: merge(v4), v6: merge(v6)}
	st.Ranges = set.Len()
	return set, st, nil
}

// The widest ranges that a list may have.
const (
	widest4 = 8
	widest6 = 16
)

func parseSpan(s string) (span, bool) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return span{}, false
		}
		if p.Addr().Is4In6() {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
			if !p.IsValid() {
				return span{}, false
			}
		}
		// No provider has that much. A broken or bad list must not put half
		// of the internet on it.
		if (p.Addr().Is4() && p.Bits() < widest4) || (p.Addr().Is6() && p.Bits() < widest6) {
			return span{}, false
		}
		p = p.Masked()
		return span{lo: p.Addr(), hi: last(p)}, true
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return span{}, false
	}
	a = a.Unmap()
	return span{lo: a, hi: a}, true
}

// last returns the highest address in the masked prefix p.
func last(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

// merge sorts spans and joins overlapping or touching ones.
func merge(s []span) []span {
	if len(s) == 0 {
		return nil
	}
	slices.SortFunc(s, func(a, b span) int {
		return cmp.Or(a.lo.Compare(b.lo), a.hi.Compare(b.hi))
	})
	out := s[:1]
	for _, cur := range s[1:] {
		top := &out[len(out)-1]
		next := top.hi.Next()
		if cur.lo.Compare(top.hi) <= 0 || (next.IsValid() && cur.lo == next) {
			if cur.hi.Compare(top.hi) > 0 {
				top.hi = cur.hi
			}
			continue
		}
		out = append(out, cur)
	}
	return slices.Clip(out)
}

// Contains reports whether ip is in any range of the set.
func (s *Set) Contains(ip netip.Addr) bool {
	if s == nil || !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	spans := s.v6
	if ip.Is4() {
		spans = s.v4
	}
	// First span whose lo is above ip; the candidate is the one before it.
	i, _ := slices.BinarySearchFunc(spans, ip, func(sp span, t netip.Addr) int {
		if sp.lo.Compare(t) <= 0 {
			return -1
		}
		return 1
	})
	return i > 0 && ip.Compare(spans[i-1].hi) <= 0
}

// Len returns the number of ranges after merging.
func (s *Set) Len() int {
	if s == nil {
		return 0
	}
	return len(s.v4) + len(s.v6)
}
