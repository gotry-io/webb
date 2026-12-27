package compare

import (
	"slices"
	"strconv"
	"time"
)

// A fate is what becomes of a stretch that differs.
type fate byte

const (
	dropped fate = iota // it says the same
	waits               // the page has said this before, or goes on as it did: told later
	told
)

// A state says why a line of a stretch differs.
type state byte

const (
	news   state = iota
	known        // it comes and goes
	moved        // it stands elsewhere and says the same there
	counts       // only its numbers grew, and it was told of that often enough lately
	leads        // only its addresses are others, and it was told of that often enough lately
)

// A change is a stretch in which the page differs from what is held.
type change struct {
	hunk
	fate       fate
	gone, came []state  // of each line
	pairs      []int    // for each line gone, the one that came in its place, or -1
	again      []uint64 // the lines in which something changes that may do so again and again
}

// A judge compares what a page says with what is held.
type judge struct {
	*mind
	held, now         []line
	heldAt, nowAt     []place
	heldMark, nowMark []mark
	passed            time.Duration // between the two
	awaited           bool          // nothing of it waits
}

// differences finds where two texts differ, and the lines in which only a clock does.
func differences(held, now []line, passed time.Duration) (hunks []hunk, clocks [][2]int) {
	add := func(h hunk) {
		if n := len(hunks); n > 0 && hunks[n-1].a1 == h.a0 && hunks[n-1].b1 == h.b0 {
			hunks[n-1].a1, hunks[n-1].b1 = h.a1, h.b1
			return
		}
		hunks = append(hunks, h)
	}
	i, j := 0, 0
	for _, h := range append(diff(keys(held), keys(now)), hunk{len(held), len(held), len(now), len(now)}) {
		for ; i < h.a0; i, j = i+1, j+1 {
			switch {
			case held[i].text == now[j].text:
			case !sameMoments(held[i], now[j], passed):
				add(hunk{i, i + 1, j, j + 1})
			case tight(plain(held[i].text)) != tight(plain(now[j].text)):
				clocks = append(clocks, [2]int{i, j})
			}
		}
		if h.a0 < h.a1 || h.b0 < h.b1 {
			add(h)
		}
		i, j = h.a1, h.b1
	}
	return hunks, clocks
}

// whole and word are what is remembered of a line, or of one of its words, that no two
// readings show alike.
func whole(id uint64) uint64 { return digest(id, "whole") }
func word(id uint64, w wordAt) uint64 {
	if w.gap {
		return digest(id, "gap "+strconv.Itoa(w.at))
	}
	return digest(id, "word "+strconv.Itoa(w.at))
}

// changes decides what becomes of each stretch.
func (j *judge) changes(hunks []hunk) []change {
	out := make([]change, len(hunks))
	group := make([]int, len(hunks)) // stretches that a moved line joins share one fate
	var first func(int) int
	first = func(i int) int {
		if group[i] != i {
			group[i] = first(group[i])
		}
		return group[i]
	}
	left := map[uint64][][2]int{} // the lines that went, by what they say: stretch and line
	for n, h := range hunks {
		out[n] = change{hunk: h, gone: make([]state, h.a1-h.a0), came: make([]state, h.b1-h.b0)}
		group[n] = n
		for i := h.a0; i < h.a1; i++ {
			left[j.heldAt[i].id] = append(left[j.heldAt[i].id], [2]int{n, i})
		}
	}
	went := map[int][2]int{} // where the lines that moved were: stretch and line
	for n, h := range hunks {
		for k := h.b0; k < h.b1; k++ {
			from := left[j.nowAt[k].id]
			if len(from) == 0 || j.held[from[0][1]].text != j.now[k].text && !sameMoments(j.held[from[0][1]], j.now[k], j.passed) {
				continue
			}
			left[j.nowAt[k].id] = from[1:]
			out[n].came[k-h.b0] = moved
			other := from[0][0]
			out[other].gone[from[0][1]-out[other].a0] = moved
			went[k] = from[0]
			group[first(n)] = first(other)
		}
	}
	j.unmove(out, went)
	fates := make([]fate, len(hunks))
	for n := range out {
		fates[first(n)] = max(fates[first(n)], j.fateOf(&out[n]))
	}
	// What waited for long enough is told, all of it.
	for n := range out {
		if g := first(n); fates[g] == waits && (j.awaited || j.stayed(&out[n])) {
			fates[g] = told
		}
	}
	for n := range out {
		c := &out[n]
		c.fate = fates[first(n)]
		switch c.fate {
		case waits:
			for _, id := range j.tracked(c) {
				j.Waiting[id] = j.since(id)
			}
		case told:
			fresh := slices.Contains(c.gone, news) || slices.Contains(c.came, news)
			for i, m := range c.gone {
				if m != moved {
					j.went(j.heldMark[c.a0+i].here)
				}
				if m != moved && !fresh {
					c.gone[i] = news
				}
			}
			for i, m := range c.came {
				if m != moved && !fresh {
					c.came[i] = news
				}
			}
			for _, id := range c.again {
				j.tells(id)
			}
		}
	}
	return out
}

// unmove takes back that lines moved which left something behind that now speaks of
// something else: two headings that change places above their prices. went leads from each
// line that moved to the stretch and the place it was in.
func (j *judge) unmove(changes []change, went map[int][2]int) {
	if len(went) == 0 {
		return
	}
	// What stands below a line that is new, or gone, speaks of something else for that
	// reason, which is told.
	freshHeld, freshNow := make([]bool, len(j.held)), make([]bool, len(j.now))
	for _, c := range changes {
		for i, s := range c.gone {
			freshHeld[c.a0+i] = s != moved
		}
		for i, s := range c.came {
			freshNow[c.b0+i] = s != moved
		}
	}
	below(j.heldAt, freshHeld)
	below(j.nowAt, freshNow)

	// The lines that stayed and stand below others than before, each with the stretch
	// before it. Where as many say the same of the same thing, none was left behind.
	type stay struct{ at, after int }
	var stayed []stay
	says := map[uint64]int{}
	for n, c := range changes {
		end := len(j.held)
		if n+1 < len(changes) {
			end = changes[n+1].a0
		}
		for i, k := c.a1, c.b1; i < end; i, k = i+1, k+1 {
			if j.heldAt[i].id != j.nowAt[k].id && !freshHeld[i] && !freshNow[k] {
				stayed = append(stayed, stay{k, n})
				says[j.heldAt[i].id]++
			}
		}
	}
	left := map[int]bool{}
	for _, s := range stayed {
		if id := j.nowAt[s.at].id; says[id] > 0 {
			says[id]--
		} else {
			left[s.after] = true
		}
	}
	if len(left) == 0 {
		return
	}
	for n := range changes {
		c := &changes[n]
		for i, s := range c.came {
			from, ok := went[c.b0+i]
			if s == moved && ok && (left[n] || left[from[0]]) {
				c.came[i], changes[from[0]].gone[from[1]-changes[from[0]].a0] = news, news
			}
		}
	}
}

// below marks what speaks of a line that is marked, too.
func below(places []place, marked []bool) {
	for i, p := range places {
		for _, on := range p.on {
			marked[i] = marked[i] || on != none && marked[on]
		}
	}
}

// tracked are the digests by which a stretch that waits is found again: of what came, or
// of what went where nothing did.
func (j *judge) tracked(c *change) []uint64 {
	var out []uint64
	for i, m := range c.came {
		if m == known && len(out) < maxTracked {
			out = append(out, digest(j.nowMark[c.b0+i].here, "came"))
		}
	}
	if len(out) > 0 {
		return out
	}
	for i, m := range c.gone {
		if m == known && len(out) < maxTracked {
			out = append(out, digest(j.heldMark[c.a0+i].here, "gone"))
		}
	}
	return out
}

func (j *judge) stayed(c *change) bool {
	return slices.ContainsFunc(j.tracked(c), func(id uint64) bool { return j.stood(j.since(id)) })
}

func (j *judge) comesAndGoes(m mark) bool { return j.knows(m.here) || j.knows(m.near) }

// fateOf marks the lines of a stretch that come and go, and decides on it alone.
func (j *judge) fateOf(c *change) fate {
	var gone, came []int // those that did not only move
	var goneLines, cameLines []line
	for i, m := range c.gone {
		if m != moved {
			gone, goneLines = append(gone, i), append(goneLines, j.held[c.a0+i])
		}
	}
	for i, m := range c.came {
		if m != moved {
			came, cameLines = append(came, i), append(cameLines, j.now[c.b0+i])
		}
	}
	c.pairs = make([]int, len(c.gone))
	for i := range c.pairs {
		c.pairs[i] = -1
	}
	if len(gone)+len(came) == 0 {
		return dropped
	}
	paired := make([]bool, len(c.came))
	for n, to := range pairs(goneLines, cameLines, true) {
		if to >= 0 {
			c.pairs[gone[n]] = came[to]
			paired[came[to]] = true
		}
	}

	// A line that never stays is known by itself, whatever takes its place.
	unsettled, others := 0, 0
	for _, i := range gone {
		to := c.pairs[i]
		if to >= 0 && j.settled(j.heldMark[c.a0+i].here, j.held[c.a0+i], j.now[c.b0+to]) {
			c.gone[i], c.came[to] = known, known
			continue
		}
		if to >= 0 {
			if id, how := j.again(c.a0+i, c.b0+to); how != news {
				c.again = append(c.again, id)
				if j.rests(id) {
					c.gone[i], c.came[to] = how, how
					continue
				}
			}
		}
		if j.knows(whole(j.heldMark[c.a0+i].here)) {
			c.gone[i] = known
			unsettled++
		} else if j.comesAndGoes(j.heldMark[c.a0+i]) {
			c.gone[i] = known
		}
	}
	for _, i := range came {
		if c.came[i] == news && j.comesAndGoes(j.nowMark[c.b0+i]) {
			c.came[i] = known
		} else if c.came[i] == news {
			others++
		}
	}
	if others <= unsettled {
		for _, i := range came {
			if c.came[i] == news {
				c.came[i] = known
			}
		}
	}
	if slices.Contains(c.gone, news) || slices.Contains(c.came, news) {
		return told
	}
	return waits
}

// settled says whether a line differs from the one that came in its place only in words
// that never stay.
func (j *judge) settled(id uint64, gone, came line) bool {
	names := table{}
	differ := diff(names.words(words(gone.text)), names.words(words(came.text)))
	for _, h := range differ {
		if h.b1-h.b0 > max(h.a1-h.a0, 1) {
			return false // more was put there
		}
		for _, w := range wordsAt(h.a0, h.a1) {
			if !j.knows(word(id, w)) {
				return false
			}
		}
	}
	return len(differ) > 0
}

// remember marks what two readings disagree about. The judge has what they agree on.
func (j *judge) remember(a, b []line, said agreement) {
	inA, inB := marks(a), marks(b)
	each := func(note func(...uint64), of strays) {
		for _, l := range []struct {
			marks []mark
			at    []int
		}{{j.heldMark, of.held}, {inA, of.a}, {inB, of.b}, {j.nowMark, of.agreed}} {
			for _, i := range l.at {
				note(l.marks[i].here, l.marks[i].near)
			}
		}
	}
	each(j.mark, said.never)
	each(j.went, said.once)
	for _, s := range said.loose {
		was, is := j.heldMark[s.held].here, j.nowMark[s.at].here
		if s.was == nil {
			j.mark(whole(was), whole(is))
		}
		for _, w := range s.was {
			j.mark(word(was, w))
		}
		for _, w := range s.is {
			j.mark(word(is, w))
		}
	}
}
