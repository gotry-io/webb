package compare

import "slices"

// A region is a stretch in which one of two readings, or both, differ from what is held.
type region struct{ h0, h1, a0, a1, b0, b1 int }

// regions joins the hunks that lead from what is held to one reading and to the other,
// where they overlap or touch.
func regions(toA, toB []hunk) []region {
	var out []region
	byA, byB := 0, 0 // how far the readings are ahead of what is held
	for len(toA) > 0 || len(toB) > 0 {
		var r region
		if len(toB) == 0 || len(toA) > 0 && toA[0].a0 <= toB[0].a0 {
			r.h0 = toA[0].a0
		} else {
			r.h0 = toB[0].a0
		}
		r.h1, r.a0, r.b0 = r.h0, r.h0+byA, r.h0+byB
		for {
			if len(toA) > 0 && toA[0].a0 <= r.h1 {
				r.h1, byA = max(r.h1, toA[0].a1), toA[0].b1-toA[0].a1
				toA = toA[1:]
			} else if len(toB) > 0 && toB[0].a0 <= r.h1 {
				r.h1, byB = max(r.h1, toB[0].a1), toB[0].b1-toB[0].a1
				toB = toB[1:]
			} else {
				break
			}
		}
		r.a1, r.b1 = r.h1+byA, r.h1+byB
		out = append(out, r)
	}
	return out
}

// An agreement is what two readings say together.
type agreement struct {
	lines []line // what both say, and what is held where they disagree
	loose []spot
	// The lines that come and go: those that each reading has one of its own beside, and
	// those that are new in both by chance.
	never strays
	// The lines that only one reading has, where the other says what is held. A site whose
	// servers take over a change one by one looks the same.
	once strays
}

// Strays are lines that are there in one text and not in another, by their places in each.
type strays struct{ held, a, b, agreed []int }

// A spot is a held line in whose place each reading has another one.
type spot struct {
	held, at int // its place in what is held, and among the agreed lines
	// The words that the readings disagree about, in the held line and in the agreed one,
	// nil for the whole line.
	was, is []wordAt
}

// A wordAt is a word by its place in a line, or the gap before it.
type wordAt struct {
	at  int
	gap bool
}

// A merger finds what two readings say together.
type merger struct {
	held, a, b []line
	h, ka, kb  []int32          // their keys
	left       map[int32]int    // how many of a line are still to be placed
	surplus    [3]map[int32]int // how many more what is held and each reading have of it
	keep       []bool           // of the held lines
	take       []bool           // of the first reading's
	out        agreement
}

// agree takes a line for there when two of three have it: both readings, or one of them
// and what is held. Where each reading has a line of its own in the place of a held one,
// the held one stays, unless both changed some of its words alike. Lines are in the
// readings' order where they agree on one, and in the held order elsewhere.
func agree(held, a, b []line) agreement {
	m := &merger{held: held, a: a, b: b, h: keys(held), ka: keys(a), kb: keys(b),
		left: map[int32]int{}, keep: make([]bool, len(held)), take: make([]bool, len(a))}
	found := regions(diff(m.h, m.ka), diff(m.h, m.kb))
	m.vote()
	m.place(found)
	at := 0
	for _, r := range found {
		m.out.lines = append(m.out.lines, a[at:r.a0]...)
		at = r.a1
		if m.agreed(r) {
			for i := r.h0; i < r.h1; i++ {
				if m.keep[i] {
					m.out.lines = append(m.out.lines, held[i])
				}
			}
			for j := r.a0; j < r.a1; j++ {
				if m.take[j] {
					m.out.lines = append(m.out.lines, a[j])
				}
			}
			continue
		}
		m.settle(r)
	}
	m.out.lines = append(m.out.lines, a[at:]...)
	return m.out
}

func (m *merger) agreed(r region) bool { return slices.Equal(m.ka[r.a0:r.a1], m.kb[r.b0:r.b1]) }

func count(of []int32) map[int32]int {
	out := make(map[int32]int, len(of))
	for _, k := range of {
		out[k]++
	}
	return out
}

func (m *merger) vote() {
	all := [3]map[int32]int{count(m.h), count(m.ka), count(m.kb)}
	for i := range all {
		m.surplus[i] = map[int32]int{}
	}
	for _, some := range all {
		for k := range some {
			n := []int{all[0][k], all[1][k], all[2][k]}
			slices.Sort(n)
			m.left[k] = n[1]
			for i := range all {
				m.surplus[i][k] = all[i][k] - n[1]
			}
		}
	}
}

// place finds each line that is to be there at the place that has the most to say for it:
// where all three have it; where it is held and a reading has it there too; where both
// readings have it; and else where it is held, or in the first reading.
func (m *merger) place(found []region) {
	at := 0
	for _, r := range append(slices.Clone(found), region{h0: len(m.h)}) {
		for ; at < r.h0; at++ {
			m.left[m.h[at]]--
		}
		at = r.h1
	}
	pick := func(from []int32, i0, i1 int, picked []bool, also func(int32) bool) {
		for i := i0; i < i1; i++ {
			if k := from[i]; !picked[i] && m.left[k] > 0 && also(k) {
				m.left[k]--
				picked[i] = true
			}
		}
	}
	always := func(int32) bool { return true }
	disputed := slices.DeleteFunc(slices.Clone(found), m.agreed)
	for _, r := range disputed {
		inA, inB := count(m.ka[r.a0:r.a1]), count(m.kb[r.b0:r.b1])
		pick(m.h, r.h0, r.h1, m.keep, func(k int32) bool { return inA[k] > 0 || inB[k] > 0 })
	}
	for _, r := range found {
		if m.agreed(r) {
			pick(m.ka, r.a0, r.a1, m.take, always)
		}
	}
	for _, r := range disputed {
		inB := count(m.kb[r.b0:r.b1])
		pick(m.ka, r.a0, r.a1, m.take, func(k int32) bool { return inB[k] > 0 })
	}
	for _, r := range found {
		pick(m.h, r.h0, r.h1, m.keep, always)
	}
	for _, r := range found {
		pick(m.ka, r.a0, r.a1, m.take, always)
	}
}

// A dispute is a region in which the readings differ from each other. Its lines that may
// go into the text are nodes: the held ones by their place in the region, and behind them
// those of the first reading.
type dispute struct {
	*merger
	region
	nh, na   int // lines that are held, and in the first reading
	inA, inB map[int32]int

	stays  []bool // the held lines that go into the text
	nodeOf []int  // the node of each of the first reading's lines, or -1
	stands []line // what is written for each node
	loose  []spot // for a held line, the words the readings disagree about

	// The held lines that neither reading has, and the lines only one has.
	gone, onlyA, onlyB []int
	// The lines of each reading by their keys, but by the held line for those that took the
	// place of the same one.
	likeA, likeB []int32
}

// settle writes the lines of a region in which the readings differ from each other.
func (m *merger) settle(r region) {
	nh, na := r.h1-r.h0, r.a1-r.a0
	d := &dispute{merger: m, region: r, nh: nh, na: na, inA: count(m.ka[r.a0:r.a1]), inB: count(m.kb[r.b0:r.b1]),
		stays: make([]bool, nh), nodeOf: make([]int, na), stands: make([]line, nh+na), loose: make([]spot, nh),
		likeA: slices.Clone(m.ka[r.a0:r.a1]), likeB: slices.Clone(m.kb[r.b0:r.b1])}
	d.sort()
	d.replace()
	d.write(d.doubts())
}

// sort finds which lines of the region are which.
func (d *dispute) sort() {
	placed := map[int32]int{}
	toFind := map[int32][]int{} // held lines that stay
	for i := range d.nh {
		k := d.h[d.h0+i]
		d.stands[i] = d.held[d.h0+i]
		if d.keep[d.h0+i] {
			d.stays[i] = true
			placed[k]++
			toFind[k] = append(toFind[k], i)
		} else if d.surplus[0][k] > 0 {
			d.surplus[0][k]--
			d.gone = append(d.gone, i)
		}
	}
	for j := range d.na {
		k := d.ka[d.a0+j]
		d.nodeOf[j] = -1
		switch {
		case d.take[d.a0+j]:
			d.nodeOf[j] = d.nh + j
			placed[k]++
		case len(toFind[k]) > 0:
			d.nodeOf[j] = toFind[k][0]
			toFind[k] = toFind[k][1:]
		case d.surplus[1][k] > 0:
			d.surplus[1][k]--
			d.onlyA = append(d.onlyA, j)
		}
		if d.nodeOf[j] >= 0 {
			d.stands[d.nodeOf[j]] = d.a[d.a0+j]
		}
	}
	for j := range d.b1 - d.b0 {
		if k := d.kb[d.b0+j]; placed[k] > 0 {
			placed[k]--
		} else if d.surplus[2][k] > 0 {
			d.surplus[2][k]--
			d.onlyB = append(d.onlyB, j)
		}
	}
}

// replace finds the held lines in whose place each reading has a line of its own. They
// stay: they are what the readings disagree about.
func (d *dispute) replace() {
	from := func(of []line, places []int) []line {
		out := make([]line, len(places))
		for i, at := range places {
			out[i] = of[at]
		}
		return out
	}
	gone := from(d.held[d.h0:d.h1], d.gone)
	toA := pairs(gone, from(d.a[d.a0:d.a1], d.onlyA), false)
	toB := pairs(gone, from(d.b[d.b0:d.b1], d.onlyB), false)
	var others []int
	for g, i := range d.gone {
		if toA[g] < 0 || toB[g] < 0 {
			others = append(others, i)
			continue
		}
		a, b := d.onlyA[toA[g]], d.onlyB[toB[g]]
		d.stays[i], d.nodeOf[a] = true, i
		d.likeA[a], d.likeB[b] = int32(-1-i), int32(-1-i)
		d.stands[i], d.loose[i] = words3(d.stands[i], d.a[d.a0+a], d.b[d.b0+b])
	}
	// Lines that are not alike are taken for replaced where each reading has as many, or half
	// as many where they are several: some of a block that is chosen anew each time are the
	// same by chance.
	if own := min(len(d.onlyA), len(d.onlyB)) - (len(d.gone) - len(others)); len(others) <= own || own > 1 && len(others) <= 2*own {
		for _, i := range others {
			d.stays[i] = true
		}
	}
}

// flickers says whether only one of the readings has a held line.
func (d *dispute) flickers(i int) bool {
	k := d.h[d.h0+i]
	return d.keep[d.h0+i] && (d.inA[k] == 0 || d.inB[k] == 0)
}

// doubts notes the lines that come and go, and says which of the first reading's new
// lines may be in both by chance.
func (d *dispute) doubts() []bool {
	// Where held lines come and go and each reading has some of its own besides, they show
	// a choice from more. What they have or lack together is chance.
	to, chance := &d.out.once, false
	each := len(d.onlyA) > 0 && len(d.onlyB) > 0
	if each {
		to = &d.out.never
	}
	for i := range d.nh {
		if d.flickers(i) {
			to.held = append(to.held, d.h0+i)
			chance = each
		}
	}
	for _, i := range d.gone {
		if chance && !d.stays[i] {
			to.held = append(to.held, d.h0+i)
		}
	}
	for _, j := range d.onlyA {
		to.a = append(to.a, d.a0+j)
	}
	for _, j := range d.onlyB {
		to.b = append(to.b, d.b0+j)
	}
	doubtful := make([]bool, d.na)
	if !each {
		return doubtful
	}
	// What both have from an edge of the region on is theirs. Between what differs, a line of
	// few words is soon the same by chance.
	before, behind, both := 0, 0, min(len(d.likeA), len(d.likeB))
	for before < both && d.likeA[before] == d.likeB[before] {
		before++
	}
	for behind < both-before && d.likeA[len(d.likeA)-1-behind] == d.likeB[len(d.likeB)-1-behind] {
		behind++
	}
	for j := range d.na {
		doubtful[j] = chance || j >= before && j < d.na-behind
	}
	return doubtful
}

func (d *dispute) write(doubtful []bool) {
	// The order of what both have is theirs where it is one; all else stays beside what it
	// stood behind.
	var heldOrder, readOrder, common []int
	for i := range d.nh {
		if d.stays[i] {
			heldOrder = append(heldOrder, i)
		}
	}
	for j, node := range d.nodeOf {
		if node >= 0 {
			readOrder = append(readOrder, node)
			if d.inB[d.ka[d.a0+j]] > 0 || node < d.nh && d.loose[node].was != nil {
				common = append(common, node)
			}
		}
	}
	if !d.sameOrder() {
		common = nil
	}
	for _, node := range weave(d.nh+d.na, common, heldOrder, readOrder) {
		at := len(d.out.lines)
		d.out.lines = append(d.out.lines, d.stands[node])
		switch {
		case node >= d.nh:
			if doubtful[node-d.nh] {
				d.out.never.agreed = append(d.out.never.agreed, at)
			}
		case !d.keep[d.h0+node] || d.flickers(node) && len(d.onlyA) > 0 && len(d.onlyB) > 0:
			s := d.loose[node]
			s.held, s.at = d.h0+node, at
			d.out.loose = append(d.out.loose, s)
		}
	}
}

// sameOrder says whether the lines both readings have are in the same order in both.
func (d *dispute) sameOrder() bool {
	a := slices.DeleteFunc(slices.Clone(d.ka[d.a0:d.a1]), func(k int32) bool { return d.inB[k] == 0 })
	b := slices.DeleteFunc(slices.Clone(d.kb[d.b0:d.b1]), func(k int32) bool { return d.inA[k] == 0 })
	return slices.Equal(a, b)
}

// weave puts orders of some of n nodes into one: the first, then what only the second has,
// each behind the node before it there, and so on.
func weave(n int, orders ...[]int) []int {
	const none = -1
	next, in := make([]int, n+1), make([]bool, n) // next[n] is the first of all
	next[n] = none
	for _, order := range orders {
		before := n
		for _, node := range order {
			if !in[node] {
				next[node], next[before], in[node] = next[before], node, true
			}
			before = node
		}
	}
	var out []int
	for node := next[n]; node != none; node = next[node] {
		out = append(out, node)
	}
	return out
}

// words3 finds what two readings say together of a held line that each changed, word by
// word. Where both changed something alike it is the first reading's line, and the held
// one otherwise.
func words3(held, a, b line) (line, spot) {
	names := table{}
	h, ka, kb := names.words(words(held.text)), names.words(words(a.text)), names.words(words(b.text))
	s := spot{was: []wordAt{}, is: []wordAt{}}
	said := held
	for _, r := range regions(diff(h, ka), diff(h, kb)) {
		if slices.Equal(ka[r.a0:r.a1], kb[r.b0:r.b1]) {
			said = a
			continue
		}
		s.was = append(s.was, wordsAt(r.h0, r.h1)...)
		s.is = append(s.is, wordsAt(r.a0, r.a1)...)
	}
	if said.key == held.key {
		s.is = s.was
	}
	return said, s
}

func wordsAt(from, to int) (out []wordAt) {
	if from == to {
		return []wordAt{{from, true}}
	}
	for at := from; at < to; at++ {
		out = append(out, wordAt{at, false})
	}
	return out
}
