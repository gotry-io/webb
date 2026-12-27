// Package meant finds the name that a mistyped one probably stands for, among those there
// are: commands, options of a command line and options of a request.
package meant

import (
	"slices"
	"strings"
)

// Of is the name that a given one probably stands for: the only one that it begins, the
// only one that has it as a word, as max-depth has depth, or the one it is at most two
// letters away from. It is empty when there is none.
func Of(given string, names []string) string {
	if given == "" {
		return ""
	}
	parts := func(name string) []string {
		return strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	}
	for _, like := range []func(name string) bool{
		func(name string) bool { return strings.HasPrefix(name, given) },
		func(name string) bool { return slices.Contains(parts(name), given) },
	} {
		var found []string
		for _, name := range names {
			if like(name) {
				found = append(found, name)
			}
		}
		if len(found) == 1 {
			return found[0]
		}
	}
	near, least := "", min(3, len(given)-1)
	for _, name := range names {
		if n := apart(given, name); n < least {
			near, least = name, n
		}
	}
	return near
}

// apart counts the letters to add, leave out or replace to make one word of another.
func apart(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		before := row[0] // what was above and to the left
		row[0] = i + 1
		for j := range len(b) {
			n := before
			if a[i] != b[j] {
				n = 1 + min(before, row[j], row[j+1])
			}
			before, row[j+1] = row[j+1], n
		}
	}
	return row[len(b)]
}
