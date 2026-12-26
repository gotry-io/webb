package compare

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// patched applies hunks to a.
func patched[T any](a, b []T, hunks []hunk) []T {
	out, at := []T{}, 0
	for _, h := range hunks {
		out = append(append(out, a[at:h.a0]...), b[h.b0:h.b1]...)
		at = h.a1
	}
	return append(out, a[at:]...)
}

// longest is the length of a longest common subsequence, found the slow way.
func longest(a, b []int32) int {
	row := make([]int, len(b)+1)
	for i := range a {
		diagonal := 0
		for j := range b {
			above := row[j+1]
			if a[i] == b[j] {
				row[j+1] = diagonal + 1
			} else {
				row[j+1] = max(row[j+1], row[j])
			}
			diagonal = above
		}
	}
	return row[len(b)]
}

func checkDiff(t *testing.T, a, b []int32) (changed int) {
	t.Helper()
	hunks := diff(a, b)
	if got := patched(a, b, hunks); !slices.Equal(got, b) {
		t.Fatalf("diff(%v, %v) = %v gives %v", a, b, hunks, got)
	}
	last := hunk{a1: -1, b1: -1}
	for _, h := range hunks {
		if h.a0 <= last.a1 || h.b0 <= last.b1 || h.a1 < h.a0 || h.b1 < h.b0 || h.a0 == h.a1 && h.b0 == h.b1 {
			t.Fatalf("diff(%v, %v) = %v: hunks are out of order, empty or touch", a, b, hunks)
		}
		changed += h.a1 - h.a0 + h.b1 - h.b0
		last = h
	}
	return changed
}

func TestDiffIsShortest(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 20_000 {
		a, b := make([]int32, r.IntN(14)), make([]int32, r.IntN(14))
		kinds := 1 + r.Int32N(6)
		for i := range a {
			a[i] = r.Int32N(kinds)
		}
		for i := range b {
			b[i] = r.Int32N(kinds)
		}
		if got, want := checkDiff(t, a, b), len(a)+len(b)-2*longest(a, b); got != want {
			t.Fatalf("diff(%v, %v) changes %d elements, want %d", a, b, got, want)
		}
	}
}

func FuzzDiff(f *testing.F) {
	f.Add([]byte("abcabba"), []byte("cbabac"))
	f.Add([]byte(""), []byte("a"))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		wide := func(s []byte) []int32 {
			out := make([]int32, len(s))
			for i, c := range s {
				out[i] = int32(c)
			}
			return out
		}
		checkDiff(t, wide(a), wide(b))
	})
}

// An insertion between equal lines stands in the same place whatever else changed.
func TestDiffSettles(t *testing.T) {
	for _, c := range []struct {
		a, b []int32
		want []hunk
	}{
		{[]int32{1, 9, 3, 9}, []int32{1, 9, 2, 9, 3, 9}, []hunk{{2, 2, 2, 4}}},
		{[]int32{1, 9, 2, 9, 3, 9}, []int32{1, 9, 3, 9}, []hunk{{2, 4, 2, 2}}},
		{[]int32{9, 9}, []int32{9, 9, 9}, []hunk{{2, 2, 2, 3}}},
	} {
		if got := diff(c.a, c.b); !slices.Equal(got, c.want) {
			t.Errorf("diff(%v, %v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// Texts that share little are compared within the bound, and still give one the other.
func TestDiffIsBounded(t *testing.T) {
	size := 250_000 / slower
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
