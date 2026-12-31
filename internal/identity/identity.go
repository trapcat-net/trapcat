// Package identity compares what a service knows about a user, such as
// names and client IDs, with what it knew about banned users.
package identity

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLength is the longest name or client ID accepted, in bytes.
const MaxLength = 256

// ClientID is the hash of a client ID. Trapcat stores and compares only
// this, never the ID itself.
type ClientID string

// placeholders are values that integrations send when they have no real
// ID. Banning one would block everyone else without an ID.
var placeholders = map[string]bool{
	"unknown": true, "undefined": true, "null": true, "nil": true, "none": true,
	"nan": true, "n/a": true, "na": true, "default": true, "false": true, "true": true,
	"empty": true, "invalid": true, "error": true, "test": true,
}

// ParseClientID hashes a client ID. It refuses values that cannot
// identify one person, such as "unknown" or an all-zero ID.
func ParseClientID(raw string) (ClientID, error) {
	id := strings.TrimSpace(raw)
	switch {
	case id == "":
		return "", errors.New("client ID is empty")
	case len(id) > MaxLength:
		return "", fmt.Errorf("client ID is longer than %d bytes", MaxLength)
	case placeholders[strings.ToLower(id)] || oneCharacter(id):
		return "", fmt.Errorf("client ID %q is a placeholder, not a real ID", id)
	}
	sum := sha256.Sum256([]byte("trapcat client id\x00" + id))
	return ClientID(hex.EncodeToString(sum[:])), nil
}

// oneCharacter reports whether id is one letter or digit over and over,
// like "0", "00000000-0000-0000-0000-000000000000" or "ffffffff". Short
// IDs such as "7" or "11" can be real account numbers, so only zeros
// are refused at any length.
func oneCharacter(id string) bool {
	var first rune
	n := 0
	for _, r := range id {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		n++
		if first == 0 {
			first = r
		} else if r != first {
			return false
		}
	}
	return n == 0 || first == '0' || n >= 8
}

// ParseName makes a name safe to store and show. Users choose their names, so
// a strange one is cleaned and not refused: otherwise a banned user could hide
// behind a name that is too long or holds invisible characters.
func ParseName(raw string) (string, error) {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		// U+200C and U+200D belong to some languages and to emoji.
		if r == unicode.ReplacementChar || unicode.IsControl(r) || (unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d') {
			return -1
		}
		return r
	}, raw))
	if name = strings.TrimSpace(Cut(name, MaxLength)); name == "" {
		return "", errors.New("name is empty")
	}
	return name, nil
}

// Cut shortens s to at most n bytes without cutting a character in half.
func Cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// CleanText makes a text such as a reason safe to store and show, in at most
// n bytes. A line break becomes a space.
func CleanText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	return strings.TrimSpace(Cut(strings.TrimSpace(s), n))
}

// Printable reports whether s is valid text that is safe to show in a
// terminal or log.
func Printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
