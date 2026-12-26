package compare

import sequences "github.com/gotry-io/webb/internal/diff"

// A hunk is a stretch in which two sequences differ: a[a0:a1] stands where the other has
// b[b0:b1].
type hunk struct{ a0, a1, b0, b1 int }

// diff finds the stretches in which a and b differ, in order and never touching.
func diff(a, b []int32) []hunk {
	found := sequences.Of(a, b)
	out := make([]hunk, len(found))
	for i, h := range found {
		out[i] = hunk{h.A0, h.A1, h.B0, h.B1}
	}
	return out
}
