package store

import (
	"crypto/rand"
	"strings"
)

// codeLetters has no letters and digits that are easily confused.
const codeLetters = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

// newCode returns a random appeal code such as "K7M-4QX". A blocked user
// gives it to an admin, who can look up the attempt with it. It says
// nothing about the reasons.
func newCode() string {
	b := make([]byte, 0, 7)
	for len(b) < 7 {
		if len(b) == 3 {
			b = append(b, '-')
			continue
		}
		var r [1]byte
		_, _ = rand.Read(r[:]) // never fails
		// Skipping the highest values makes all letters equally likely.
		if int(r[0]) < 256/len(codeLetters)*len(codeLetters) {
			b = append(b, codeLetters[int(r[0])%len(codeLetters)])
		}
	}
	return string(b)
}

// cleanCode turns what somebody typed into the form newCode returns, or
// "" if it cannot be a code.
func cleanCode(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
	if len(s) != 6 || strings.Trim(s, codeLetters) != "" {
		return ""
	}
	return s[:3] + "-" + s[3:]
}
