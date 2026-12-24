package identity

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Match says how close two names are.
type Match int

// Possible matches, from weakest to strongest.
const (
	Different Match = iota
	Similar         // looks like the same name with small changes
	Same            // equal apart from case, accents, symbols and look-alike letters
)

// minLength is the shortest name compared. Shorter ones match by accident.
const minLength = 3

// Name is a name prepared for comparing. Prepare each name once.
type Name struct {
	plain    []rune // letters and digits only, folded
	skeleton []rune // plain without number tricks and repeated letters
}

// lookalikes maps letters of other alphabets to the Latin letter they
// look like, and stylistic letters that Unicode does not decompose.
var lookalikes = map[rune]rune{
	// Cyrillic
	'а': 'a', 'в': 'b', 'е': 'e', 'к': 'k', 'м': 'm', 'н': 'h', 'о': 'o', 'р': 'p',
	'с': 'c', 'т': 't', 'у': 'y', 'х': 'x', 'і': 'i', 'ј': 'j', 'ѕ': 's',
	// Greek
	'α': 'a', 'β': 'b', 'ε': 'e', 'ι': 'i', 'κ': 'k', 'ν': 'v', 'ο': 'o', 'ρ': 'p',
	'τ': 't', 'υ': 'u', 'χ': 'x',
	// Latin
	'ı': 'i', 'ø': 'o', 'đ': 'd', 'ł': 'l',
}

// numberTricks maps digits and symbols to the letter they stand for.
// l becomes i as well, because l, I and 1 look the same.
var numberTricks = map[rune]rune{
	'0': 'o', '1': 'i', '3': 'e', '4': 'a', '5': 's', '7': 't', '8': 'b',
	'@': 'a', '$': 's', '!': 'i', 'l': 'i',
}

// PrepareName folds a name for comparing.
func PrepareName(name string) Name {
	// NFKD splits accents from letters and turns styled letters, such
	// as full-width or mathematical ones, into plain ones.
	var folded []rune
	for _, r := range norm.NFKD.String(strings.ToLower(norm.NFKD.String(name))) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if l, ok := lookalikes[r]; ok {
			r = l
		}
		folded = append(folded, r)
	}

	var n Name
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n.plain = append(n.plain, r)
		}
	}

	// "tom_99" and "tom2" are "tom" with something added.
	end := len(folded)
	for end > 0 && !unicode.IsLetter(folded[end-1]) {
		end--
	}
	for _, r := range folded[:end] {
		if l, ok := numberTricks[r]; ok {
			r = l
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if k := len(n.skeleton); k > 0 && n.skeleton[k-1] == r {
			continue
		}
		n.skeleton = append(n.skeleton, r)
	}
	return n
}

// Compare says how close two names are.
func Compare(a, b Name) Match {
	if len(a.plain) >= minLength && slices.Equal(a.plain, b.plain) {
		return Same
	}
	short, long := a.skeleton, b.skeleton
	if len(short) > len(long) {
		short, long = long, short
	}
	// Three letters are enough if only decoration differs: Tom, T0m_99.
	if len(short) >= minLength && slices.Equal(short, long) {
		return Similar
	}
	if limit := typos(len(short)); limit > 0 && len(long)-len(short) <= limit && within(short, long, limit) {
		return Similar
	}
	return Different
}

// typos is how many letters may differ in a name of n letters. Short
// names get none: Maria and Mario are different people.
func typos(n int) int {
	switch {
	case n >= 10:
		return 2
	case n >= 6:
		return 1
	default:
		return 0
	}
}

// within reports whether a can become b by adding, removing or changing
// at most limit letters (Levenshtein distance). It gives up as soon as
// the limit is passed, because almost all pairs of names are different.
func within(a, b []rune, limit int) bool {
	var buf [64]int // enough for almost every name without allocating
	row := buf[:0]
	for j := range len(b) + 1 {
		row = append(row, j)
	}
	for i, ra := range a {
		diag := row[0]
		row[0] = i + 1
		best := row[0]
		for j, rb := range b {
			cost := diag
			if ra != rb {
				cost++
			}
			diag = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
			best = min(best, row[j+1])
		}
		if best > limit {
			return false
		}
	}
	return row[len(b)] <= limit
}
