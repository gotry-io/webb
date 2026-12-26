// Package diff finds where two sequences differ, for texts by their lines and for pictures
// by their rows.
package diff

import "slices"

// A Hunk is a stretch in which two sequences differ: a[A0:A1] stands where the other has
// b[B0:B1].
type Hunk struct{ A0, A1, B0, B1 int }

// The work a comparison may take, in steps of a few nanoseconds: a fixed number, which
// compares some thousand changes exactly, and share for each element. A stretch that needs
// more is split at the elements that each side holds once, and what lies between those has
// its own share, so the whole stays linear. One that cannot be split is told as replaced
// whole.
const (
	effort = 2_000_000
	share  = 32
	splits = 6 // how deep stretches are split
)

// Of finds the stretches in which a and b differ, in order and never touching: a
// shortest edit script by Myers' algorithm in linear space ("An O(ND) Difference
// Algorithm and Its Variations", 1986, section 4b).
func Of(a, b []int32) []Hunk {
	d := &differ{a: a, b: b, work: effort + share*(len(a)+len(b))}
	d.run(0, len(a), 0, len(b), 0)
	return d.settled()
}

type differ struct {
	a, b              []int32
	forward, backward []int // the furthest x reached on each diagonal
	work              int
	out               []Hunk
}

func (d *differ) add(h Hunk) {
	if n := len(d.out); n > 0 && d.out[n-1].A1 == h.A0 && d.out[n-1].B1 == h.B0 {
		d.out[n-1].A1, d.out[n-1].B1 = h.A1, h.B1
		return
	}
	d.out = append(d.out, h)
}

func (d *differ) run(a0, a1, b0, b1, depth int) {
	for a0 < a1 && b0 < b1 && d.a[a0] == d.b[b0] {
		a0, b0 = a0+1, b0+1
	}
	for a0 < a1 && b0 < b1 && d.a[a1-1] == d.b[b1-1] {
		a1, b1 = a1-1, b1-1
	}
	if a0 == a1 && b0 == b1 {
		return
	}
	if a0 == a1 || b0 == b1 {
		d.add(Hunk{a0, a1, b0, b1})
		return
	}
	if s, ok := d.middle(a0, a1, b0, b1); ok {
		d.run(a0, s.A0, b0, s.B0, depth)
		d.run(s.A1, a1, s.B1, b1, depth)
		return
	}
	d.split(a0, a1, b0, b1, depth)
}

// unreached marks a diagonal no path has come to.
const unreached = -1 << 40

// middle finds the run of equal elements, maybe an empty one, in the middle of a shortest
// path from one corner to the other. It gives up when there is no work left to spend.
// The stretch begins and ends with elements that differ.
func (d *differ) middle(a0, a1, b0, b1 int) (Hunk, bool) {
	n, m := a1-a0, b1-b0
	delta, most := n-m, (n+m+1)/2
	if size := 2*most + 3; len(d.forward) < size {
		d.forward, d.backward = make([]int, size), make([]int, size)
	}
	mid := most + 1
	fv, bv := d.forward, d.backward
	// step goes one edit further on diagonal k and along what is equal there.
	step := func(v []int, k, e int, same func(x, y int) bool) (from, to int) {
		x := unreached
		if e == 0 {
			x = 0
		}
		if k < e && k < n && v[mid+k+1] != unreached && v[mid+k+1]-k <= m {
			x = v[mid+k+1]
		}
		if k > -e && k > -m && v[mid+k-1] != unreached && v[mid+k-1]+1 <= n {
			x = max(x, v[mid+k-1]+1)
		}
		if from = x; x != unreached {
			for x < n && x-k < m && same(x, x-k) {
				x++
			}
		}
		v[mid+k] = x
		d.work -= 1 + x - from
		return from, x
	}
	ahead := func(x, y int) bool { return d.a[a0+x] == d.b[b0+y] }
	behind := func(x, y int) bool { return d.a[a1-1-x] == d.b[b1-1-y] }
	for e := 0; e <= most; e++ {
		if d.work < 0 {
			return Hunk{}, false
		}
		low, high := -e, e
		if low < -m {
			low = -m + (e-m)&1
		}
		if high > n {
			high = n - (e-n)&1
		}
		for k := low; k <= high; k += 2 {
			from, to := step(fv, k, e, ahead)
			if other := delta - k; delta&1 != 0 && other >= -(e-1) && other <= e-1 && other >= -m && other <= n && bv[mid+other]+to >= n {
				return Hunk{a0 + from, a0 + to, b0 + from - k, b0 + to - k}, true
			}
		}
		for k := low; k <= high; k += 2 {
			from, to := step(bv, k, e, behind)
			if other := delta - k; delta&1 == 0 && other >= -e && other <= e && other >= -m && other <= n && fv[mid+other]+to >= n {
				return Hunk{a1 - to, a1 - from, b1 - (to - k), b1 - (from - k)}, true
			}
		}
	}
	return Hunk{}, false // the two paths always meet before this
}

// split compares what lies between the elements that hold a stretch in place: those that
// stand once on both sides, in the longest order both keep.
func (d *differ) split(a0, a1, b0, b1, depth int) {
	held := d.anchors(a0, a1, b0, b1)
	if len(held) == 0 || depth == splits {
		d.add(Hunk{a0, a1, b0, b1})
		return
	}
	for _, at := range append(held, [2]int{a1, b1}) {
		d.work = 1000 + share*(at[0]-a0+at[1]-b0)
		d.run(a0, at[0], b0, at[1], depth+1)
		a0, b0 = at[0]+1, at[1]+1
	}
}

func (d *differ) anchors(a0, a1, b0, b1 int) [][2]int {
	type places struct{ inA, inB, a, b int }
	found := map[int32]places{}
	for i := a0; i < a1; i++ {
		p := found[d.a[i]]
		p.inA, p.a = p.inA+1, i
		found[d.a[i]] = p
	}
	for j := b0; j < b1; j++ {
		if p, ok := found[d.b[j]]; ok {
			p.inB, p.b = p.inB+1, j
			found[d.b[j]] = p
		}
	}
	// The longest increasing run: ends[l] is the pair a run of l+1 ends with, where the
	// other side stands furthest to the front.
	var pairs [][2]int
	var ends, before []int
	for i := a0; i < a1; i++ {
		p := found[d.a[i]]
		if p.inA != 1 || p.inB != 1 {
			continue
		}
		at, _ := slices.BinarySearchFunc(ends, p.b, func(end, b int) int { return pairs[end][1] - b })
		if at == 0 {
			before = append(before, -1)
		} else {
			before = append(before, ends[at-1])
		}
		pairs = append(pairs, [2]int{i, p.b})
		if at == len(ends) {
			ends = append(ends, 0)
		}
		ends[at] = len(pairs) - 1
	}
	var held [][2]int
	if len(ends) > 0 {
		for at := ends[len(ends)-1]; at >= 0; at = before[at] {
			held = append(held, pairs[at])
		}
	}
	slices.Reverse(held)
	return held
}

// settled moves each insertion and deletion as far to the end as it can go, so that the
// same change is found in the same place whatever else differs. That place reads best
// too: an entry added to a list begins with its own first line, not with the last line of
// the one before.
func (d *differ) settled() []Hunk {
	next := Hunk{len(d.a), len(d.a), len(d.b), len(d.b)}
	settled := make([]Hunk, 0, len(d.out))
	for _, h := range slices.Backward(d.out) {
		for h.A0 == h.A1 && h.B1 < next.B0 && d.b[h.B0] == d.b[h.B1] || h.B0 == h.B1 && h.A1 < next.A0 && d.a[h.A0] == d.a[h.A1] {
			h = Hunk{h.A0 + 1, h.A1 + 1, h.B0 + 1, h.B1 + 1}
		}
		if len(settled) > 0 && h.A1 == next.A0 && h.B1 == next.B0 {
			h.A1, h.B1 = next.A1, next.B1
			settled = settled[:len(settled)-1]
		}
		settled = append(settled, h)
		next = h
	}
	slices.Reverse(settled)
	return settled
}
