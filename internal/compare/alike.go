package compare

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

// Two lines are alike when half of their words or more are the same: one took the place
// of the other.
const alike = 0.5

// The most work that goes into finding which lines are alike.
const (
	pairings = 250_000   // pairs of lines
	readings = 5_000_000 // words, each as often as its line is compared
)

// pairs finds which lines of b took the place of which of a: those most alike, in the
// order of both. It gives the place in b for each line of a, or -1. Where there is too
// much to compare none are found, and the lines are told as gone and new. With numbers, a
// line that says nothing but one is like any other such line.
func pairs(a, b []line, numbers bool) []int {
	to := make([]int, len(a))
	for i := range to {
		to[i] = -1
	}
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > pairings {
		return to
	}
	names := table{}
	inA, na := spoken(a, names, numbers)
	inB, nb := spoken(b, names, numbers)
	if na*len(b)+nb*len(a) > readings {
		return to
	}
	// best[i][j] is how alike the lines from a[i] and b[j] on can be together.
	wide := len(b) + 1
	best, like := make([]float32, (len(a)+1)*wide), make([]float32, len(a)*wide)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			most := max(best[(i+1)*wide+j], best[i*wide+j+1])
			if s := overlap(inA[i], inB[j]); s >= alike {
				like[i*wide+j] = s
				most = max(most, s+best[(i+1)*wide+j+1])
			}
			best[i*wide+j] = most
		}
	}
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch s := like[i*wide+j]; {
		case s > 0 && best[i*wide+j] == s+best[(i+1)*wide+j+1]:
			to[i] = j
			i, j = i+1, j+1
		case best[i*wide+j] == best[(i+1)*wide+j]:
			i++
		default:
			j++
		}
	}
	return to
}

// spoken gives the words of lines as sorted numbers, without white space and signs.
func spoken(lines []line, names table, numbers bool) (out [][]int32, total int) {
	for _, l := range lines {
		var said []int32
		number := false
		for _, w := range words(plain(l.text)) {
			if first, _ := utf8.DecodeRuneInString(w); kindOf(first) == 'w' || kindOf(first) == 'c' {
				said = append(said, names.number(w))
				number = unicode.IsDigit(first)
			}
		}
		if numbers && number && len(said) == 1 {
			said[0] = names.number("0")
		}
		slices.Sort(said)
		out = append(out, said)
		total += len(said)
	}
	return out, total
}

// overlap is how much of two sorted lists of words is in both.
func overlap(a, b []int32) float32 {
	both, i, j := 0, 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			i++
		case a[i] > b[j]:
			j++
		default:
			both, i, j = both+1, i+1, j+1
		}
	}
	if both == 0 {
		return 0
	}
	return 2 * float32(both) / float32(len(a)+len(b))
}
