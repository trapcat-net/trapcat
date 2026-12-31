package identity

import (
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want Match
	}{
		{"Tom", "tom", Same},
		{"Tom", "T-o-m!", Same},
		{"José", "jose", Same},
		{"Tom", "Ｔｏｍ", Same},       // full-width letters
		{"Tomcat", "Тоmсаt", Same}, // Cyrillic Т, о, с, а
		{"Tommy", "ΤΟΜΜΥ", Same},   // Greek capital letters
		{"Henry", "ΗΕΝRY", Same},
		{"Tommy", "ᴛᴏᴍᴍʏ", Same},
		{"Tommy", "🅃🄾🄼🄼🅈", Same},
		{"Tommy", "🆃🅾🅼🅼🆈", Same},
		{"Tommy", "🅣🅞🅜🅜🅨", Same},
		{"Tom", "T0m", Similar},
		{"Tom", "Tom_99", Similar},
		{"Tom", "Toommm", Similar},
		{"Alley", "A11ey", Similar},
		{"Nightpaw", "Nightpav", Similar},
		{"Nightpaw", "xNightpaw", Similar},
		{"NightpawHunter", "NlghtpawHnter", Similar},
		{"Maria", "Mario", Different},
		{"Tom", "Tim", Different},
		{"Nightpaw", "Daybreak", Different},
		{"Al", "Al", Different}, // too short to mean anything
		{"12345", "12345", Same},
		{"12345", "67890", Different},
		{"★★★", "★★★", Different},
		{"", "", Different},
	}
	for _, c := range cases {
		a, b := PrepareName(c.a), PrepareName(c.b)
		if got := Compare(a, b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if Compare(a, b) != Compare(b, a) {
			t.Errorf("Compare(%q, %q) depends on the order", c.a, c.b)
		}
	}
}

func TestParseClientID(t *testing.T) {
	a, err := ParseClientID(" a1b2c3 ")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(a), "a1b2c3") {
		t.Fatal("the ID must be hashed")
	}
	if b, _ := ParseClientID("a1b2c3"); a != b {
		t.Fatal("the same ID must give the same hash")
	}
	if b, _ := ParseClientID("A1B2C3"); a == b {
		t.Fatal("IDs are case-sensitive")
	}
	for _, ok := range []string{"7", "11", "777", "42", "110"} {
		if _, err := ParseClientID(ok); err != nil {
			t.Errorf("%q is a valid ID: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "  ", "0", "Unknown", "null", "-", "00000000-0000-0000-0000-000000000000", "ffffffff", strings.Repeat("ab", 200)} {
		if _, err := ParseClientID(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestParseName(t *testing.T) {
	if n, err := ParseName(" Tom "); err != nil || n != "Tom" {
		t.Fatalf("got %q %v", n, err)
	}
	// Nobody hides behind a name that is too long or has invisible parts.
	for raw, want := range map[string]string{
		"To\x01m\n": "Tom", "\u202eTom": "Tom", "T\u200bo\ufeffm": "Tom", "To\xffm": "Tom", "a\x1b[31mb": "a[31mb",
		strings.Repeat("x", 300): strings.Repeat("x", 256), strings.Repeat("ë", 200): strings.Repeat("ë", 128), "👩\u200d💻": "👩\u200d💻",
	} {
		if n, err := ParseName(raw); err != nil || n != want {
			t.Errorf("%q: got %q %v, want %q", raw, n, err, want)
		}
	}
	for _, bad := range []string{"", " ", "\x00\x01", "\xff\xfe", "\u200b\u200b"} {
		if _, err := ParseName(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func FuzzCompare(f *testing.F) {
	f.Add("Tom", "T0m_99")
	f.Add("\xff", "🐾")
	f.Fuzz(func(t *testing.T, a, b string) {
		x, y := PrepareName(a), PrepareName(b)
		if Compare(x, y) != Compare(y, x) {
			t.Fatalf("Compare(%q, %q) depends on the order", a, b)
		}
	})
}

func FuzzParseName(f *testing.F) {
	f.Add("Tom\u202e\x00")
	f.Fuzz(func(t *testing.T, raw string) {
		n, err := ParseName(raw)
		if err == nil && (n == "" || len(n) > MaxLength || !Printable(n)) {
			t.Fatalf("%q became %q", raw, n)
		}
		if again, err2 := ParseName(n); err == nil && (err2 != nil || again != n) {
			t.Fatalf("%q became %q, then %q", raw, n, again)
		}
		if c := CleanText(raw, 100); len(c) > 100 || !Printable(c) {
			t.Fatalf("%q became %q", raw, c)
		}
	})
}
