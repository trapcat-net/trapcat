package iplist

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
)

const providerTable = "1.0.0.0\t1.0.0.255\t10\tUS\tTEN - Ten\x1b[2J Inc.\n" +
	"1.0.1.0\t1.0.3.255\t0\tNone\tNot routed\n" +
	"1.0.4.0\t1.0.7.255\t20\tAL\tTWENTY\n" +
	"1.0.9.0\t1.0.9.255\t20\tAL\tTWENTY\n" + // gap before this one
	"1.0.9.7\t1.0.9.8\t30\tAL\tOVERLAP\n" +
	"broken line\n" +
	"::\t2000:ffff:ffff:ffff:ffff:ffff:ffff:ffff\t0\tNone\tNot routed\n" +
	"2001:db8::\t2001:db8:ffff:ffff:ffff:ffff:ffff:ffff\t10\tUS\tTEN\n"

func TestProvidersLookup(t *testing.T) {
	p, st, err := ParseProviders(strings.NewReader(providerTable))
	if err != nil || st.Entries != 6 || st.Skipped != 2 {
		t.Fatalf("got %+v %v", st, err)
	}
	cases := map[string]uint32{
		"0.0.0.1": 0, "1.0.0.0": 10, "1.0.0.255": 10, "::ffff:1.0.0.9": 10, "1.0.2.1": 0, "1.0.4.1": 20,
		"1.0.8.1": 0, "1.0.9.7": 20, "1.0.10.0": 0, "255.255.255.255": 0,
		"::1": 0, "2001:db8::1": 10, "2001:db9::1": 0,
	}
	for ip, want := range cases {
		if got, ok := p.Lookup(netip.MustParseAddr(ip)); got.ASN != want || ok != (want != 0) {
			t.Errorf("%s: got %+v %v, want AS%d", ip, got, ok, want)
		}
	}
	if got, _ := p.Lookup(netip.MustParseAddr("1.0.0.1")); got.Name != "Ten[2J Inc." || got.Country != "US" {
		t.Errorf("name should have no control characters: %q", got.Name)
	}
	if got, _ := p.Lookup(netip.MustParseAddr("1.0.4.1")); got.Name != "TWENTY" || got.Country != "AL" {
		t.Errorf("got %+v", got)
	}
	if _, ok := (*Providers)(nil).Lookup(netip.MustParseAddr("1.0.0.1")); ok {
		t.Error("nil knows no providers")
	}
}

// One provider can have addresses in several countries.
func TestProvidersKeepTheCountry(t *testing.T) {
	p, _, err := ParseProviders(strings.NewReader("1.0.0.0\t1.0.0.255\t10\tNL\tTEN Ten\n1.0.1.0\t1.0.1.255\t10\tXK\tTEN Ten\n1.0.2.0\t1.0.2.255\t10\tUnknown\tTEN Ten\n"))
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]string{"1.0.0.1": "Netherlands", "1.0.1.1": "Kosovo", "1.0.2.1": ""} {
		if got, ok := p.Lookup(netip.MustParseAddr(ip)); !ok || got.ASN != 10 || CountryName(got.Country) != want {
			t.Errorf("%s: got %+v, want %q", ip, got, want)
		}
	}
	if got := CountryName("!!"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestFetchProviders(t *testing.T) {
	pack := func(s string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write([]byte(s))
		_ = z.Close()
		return b.Bytes()
	}
	var body []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "providers.tsv.gz")
	fetch := func(b []byte) error {
		body = b
		_, err := FetchProviders(context.Background(), srv.Client(), "test", srv.URL, path)
		return err
	}
	if err := fetch(pack(providerTable)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]byte{"not gzip": []byte("<html>"), "empty": pack(""), "cut off": pack(providerTable)[:60]} {
		if err := fetch(bad); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if p, _, err := LoadProviders(path); err != nil || p.Len() == 0 {
		t.Fatalf("a bad download must keep the old file: %v", err)
	}
}

func FuzzParseProviders(f *testing.F) {
	f.Add("1.0.0.0\t1.0.0.255\t13335\tUS\tHOME-NET\n2001:db8::\t2001:db8::ffff\t1\tDE\tX")
	f.Fuzz(func(_ *testing.T, list string) { _, _, _ = ParseProviders(strings.NewReader(list)) })
}
