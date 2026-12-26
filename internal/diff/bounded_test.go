//go:build !race

package diff

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// Texts that share little are compared within the bound, and still give one the other.
func TestDiffIsBounded(t *testing.T) {
	size := 250_000
	r := rand.New(rand.NewPCG(3, 4))
	few, many := make([]int32, size), make([]int32, size)
	for i := range few {
		few[i], many[i] = r.Int32N(50), int32(i)
	}
	shuffled := slices.Clone(many)
	r.Shuffle(size, func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	other := make([]int32, size)
	for i := range other {
		other[i] = r.Int32N(50)
	}
	edited := slices.Clone(many) // every tenth line is another
	for i := 0; i < size; i += 10 {
		edited[i] = int32(size + i)
	}
	for name, pair := range map[string][2][]int32{
		"lines of few kinds": {few, other}, "in another order": {many, shuffled}, "nothing in common": {few, many[50:]}, "every tenth": {many, edited},
	} {
		start := time.Now()
		changed := checkDiff(t, pair[0], pair[1])
		t.Logf("%s: %d lines changed, in %v", name, changed, time.Since(start))
		if name == "every tenth" && changed != 2*size/10 {
			t.Errorf("%s: %d lines changed, want %d", name, changed, 2*size/10)
		}
	}
}
