package iplist

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// maxProvidersSize limits the unpacked provider table, so a small
// malicious download cannot fill the memory.
const maxProvidersSize = 256 << 20 // 256 MiB

// Provider is the network operator that an address belongs to, such as a
// home internet provider.
type Provider struct {
	ASN     uint32 // autonomous system number, the operator's identity
	Name    string
	Country string // two letters, where the address is registered; may be empty
}

// Providers knows which provider an address belongs to. It is immutable
// and safe for concurrent use. A nil *Providers knows none.
type Providers struct {
	v4, v6 []providerStart
	names  map[uint32]string
}

// providerStart says that addresses from lo on, up to the next entry,
// belong to asn. 0 means nobody.
type providerStart struct {
	lo      [16]byte
	asn     uint32
	country [2]byte // zero if unknown
}

// ParseProviders reads tab-separated lines of first address, last
// address, AS number, country and name, sorted by address within each
// address family. This is the format of iptoasn.com.
func ParseProviders(r io.Reader) (*Providers, Stats, error) {
	var st Stats
	p := &Providers{names: map[uint32]string{}}
	var end4, end6 netip.Addr // last address read so far
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.SplitN(sc.Text(), "\t", 5)
		if len(f) != 5 {
			st.Skipped++
			continue
		}
		lo, err1 := netip.ParseAddr(f[0])
		hi, err2 := netip.ParseAddr(f[1])
		asn64, err3 := strconv.ParseUint(f[2], 10, 32)
		if errors.Join(err1, err2, err3) != nil || lo.Is4() != hi.Is4() || hi.Less(lo) {
			st.Skipped++
			continue
		}
		asn := uint32(asn64)
		list, end := &p.v6, &end6
		if lo.Is4() {
			list, end = &p.v4, &end4
		}
		if end.IsValid() && !end.Less(lo) {
			st.Skipped++ // not sorted, or overlapping
			continue
		}
		if !end.IsValid() || end.Next() != lo {
			if end.IsValid() {
				*list = appendStart(*list, end.Next(), 0, "") // the gap belongs to nobody
			}
		}
		*list = appendStart(*list, lo, asn, f[3])
		*end = hi
		st.Entries++
		if _, ok := p.names[asn]; !ok && asn != 0 {
			p.names[asn] = cleanName(f[4])
		}
	}
	if err := sc.Err(); err != nil {
		return nil, st, fmt.Errorf("read providers: %w", err)
	}
	for _, l := range []struct {
		list *[]providerStart
		end  netip.Addr
	}{{&p.v4, end4}, {&p.v6, end6}} {
		if next := l.end.Next(); next.IsValid() {
			*l.list = appendStart(*l.list, next, 0, "")
		}
		*l.list = slices.Clip(*l.list)
	}
	st.Ranges = p.Len()
	return p, st, nil
}

// appendStart adds an entry unless the previous one says the same.
func appendStart(s []providerStart, lo netip.Addr, asn uint32, country string) []providerStart {
	next := providerStart{lo: lo.As16(), asn: asn}
	if asn != 0 && len(country) == 2 { // "None" and "Unknown" also occur
		next.country = [2]byte{country[0], country[1]}
	}
	if n := len(s); n > 0 && s[n-1].asn == next.asn && s[n-1].country == next.country {
		return s
	}
	return append(s, next)
}

// cleanName makes a downloaded name safe to show to admins, and leaves out
// the short handle in front of it: "HOMENET-AS Home Net" and
// "HOMENET-AS - Home Net" become "Home Net".
func cleanName(s string) string {
	if _, name, _ := strings.Cut(s, " "); strings.Trim(name, "- ") != "" {
		s = strings.TrimSpace(strings.TrimPrefix(name, "- "))
	}
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	return strings.Clone(s)
}

// Lookup returns the provider of ip, if it is known.
func (p *Providers) Lookup(ip netip.Addr) (Provider, bool) {
	if p == nil || !ip.IsValid() {
		return Provider{}, false
	}
	ip = ip.Unmap()
	list := p.v6
	if ip.Is4() {
		list = p.v4
	}
	want := ip.As16()
	i, found := slices.BinarySearchFunc(list, want, func(s providerStart, t [16]byte) int {
		return bytes.Compare(s.lo[:], t[:])
	})
	if !found {
		i--
	}
	if i < 0 || list[i].asn == 0 {
		return Provider{}, false
	}
	at := list[i]
	out := Provider{ASN: at.asn, Name: p.names[at.asn]}
	if at.country != [2]byte{} {
		out.Country = string(at.country[:])
	}
	return out, true
}

// CountryName returns the English name of a two-letter country code, or ""
// if there is none.
func CountryName(code string) string {
	region, err := language.ParseRegion(code)
	if err != nil || !region.IsCountry() {
		return ""
	}
	return display.English.Regions().Name(region)
}

// Len returns the number of address ranges.
func (p *Providers) Len() int {
	if p == nil {
		return 0
	}
	return len(p.v4) + len(p.v6)
}

// LoadProviders reads the gzip file that FetchProviders saved.
func LoadProviders(path string) (*Providers, Stats, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the path comes from the admin's config
	if err != nil {
		return nil, Stats{}, err
	}
	defer func() { _ = f.Close() }()
	p, st, err := parseGzip(f)
	if err != nil {
		return nil, st, fmt.Errorf("%s: %w", path, err)
	}
	return p, st, nil
}

// FetchProviders downloads the gzip-compressed provider table, checks it,
// and replaces the file at path in one step. If anything fails, the
// existing file is left untouched.
func FetchProviders(ctx context.Context, client *http.Client, userAgent, url, path string) (Stats, error) {
	body, err := download(ctx, client, userAgent, url)
	if err != nil {
		return Stats{}, err
	}
	_, st, err := parseGzip(bytes.NewReader(body))
	if err != nil {
		return st, fmt.Errorf("%s: %w", url, err)
	}
	return st, writeAtomic(path, body)
}

func parseGzip(r io.Reader) (*Providers, Stats, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, Stats{}, err
	}
	limited := &io.LimitedReader{R: z, N: maxProvidersSize}
	p, st, err := ParseProviders(limited)
	switch {
	case err != nil:
		return nil, st, err
	case limited.N == 0:
		return nil, st, fmt.Errorf("provider table is larger than %d MiB", maxProvidersSize>>20)
	case st.Entries == 0:
		return nil, st, errors.New("provider table is empty")
	}
	return p, st, nil
}
