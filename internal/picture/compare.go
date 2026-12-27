package picture

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"image"
	"maps"
	"math"
	"slices"

	"github.com/gotry-io/webb/internal/diff"
)

// An Area is a place that looks different: where it is in the picture before and in the
// one after. What is new has no height before, and what is gone has none after: it stands
// or stood between two rows there.
type Area struct{ Before, After image.Rectangle }

func (a Area) with(b Area) Area {
	return Area{both(a.Before, b.Before), both(a.After, b.After)}
}

// both is the smallest rectangle with two in it, which may have no height.
func both(a, b image.Rectangle) image.Rectangle {
	return image.Rect(min(a.Min.X, b.Min.X), min(a.Min.Y, b.Min.Y), max(a.Max.X, b.Max.X), max(a.Max.Y, b.Max.Y))
}

const (
	// brief is a stretch of equal rows that says nothing of where the rows around it belong:
	// two lines of text have as many alike by chance.
	brief = 8
	// finest is how finely the places of a picture are told apart, in pixels, and mostCells
	// how many can be: where more look different, larger ones are told apart.
	finest    = 16
	mostCells = 10_000
	// faint is a difference in a color, of 255, that is not seen.
	faint = 8
	// effort is how much is looked at to find out which pixels look different, in pixels
	// that are unpacked, and closely what one costs that is judged by those around it. What
	// is left when that is used up looks different when its rows are not the same.
	effort  = 1 << 30
	closely = 100
	// mostSpans is how many pairs of rows are remembered.
	mostSpans = 100_000
)

// An alignment says which rows of a strip are which: all but those of its hunks are, in
// their order.
type alignment []diff.Hunk

// A Comparison is one of two pictures. It holds where they differ, by the cells of the
// second that show some of it.
type Comparison struct {
	a, b  *Picture
	empty []int32     // the marks of a strip that is white
	found []alignment // of each strip
	cell  int         // pixels across and down that are one place
	cells map[image.Point]Area
	seen  [2]window
	spans map[pair][together][2]uint8
	left  int // of the effort
}

// Compare finds where two pictures differ. Much of a page is often further down, or up,
// than it was, since something came in above it, which is no difference: so rows are found
// again first, and pixels compared where they belong.
func Compare(a, b *Picture) *Comparison { return compared(a, b, effort) }

func compared(a, b *Picture, effort int) *Comparison {
	c := &Comparison{a: a, b: b, cell: finest, cells: map[image.Point]Area{}, left: effort,
		seen: [2]window{{p: a}, {p: b}}, spans: map[pair][together][2]uint8{}}
	c.found = make([]alignment, max(len(a.marks), len(b.marks)))
	for s := range c.found {
		c.found[s] = aligned(c.strip(a, s), c.strip(b, s))
	}
	c.agree()
	for from := 0; from < len(c.found); {
		to := from + 1
		for to < len(c.found) && slices.Equal(c.found[from], c.found[to]) {
			to++
		}
		c.column(from, to, c.found[from])
		from = to
	}
	c.specks()
	return c
}

// specks drops the places in which a single pixel looks different, with nothing near it: a
// letter that is drawn a little higher or lower has one now and then.
func (c *Comparison) specks() {
	one := image.Pt(1, 1)
	for _, group := range c.areas() {
		if a := union(c.cells, group); a.Before.Size() == one && a.After.Size() == one {
			delete(c.cells, group[0])
		}
	}
}

// strip is what a strip of a picture shows, white where the picture is narrower.
func (c *Comparison) strip(p *Picture, s int) []int32 {
	if s < len(p.marks) {
		return p.marks[s]
	}
	if len(c.empty) < p.Height {
		c.empty = slices.Repeat([]int32{mark(bytes.Repeat([]byte{255}, strip*depth))}, p.Height)
	}
	return c.empty[:p.Height]
}

// aligned finds the rows that are the same.
func aligned(a, b []int32) (out alignment) {
	hunks := diff.Of(a, b)
	for i, h := range hunks {
		same := len(a) - h.A1 // below it
		if i+1 < len(hunks) {
			same = hunks[i+1].A0 - h.A1
		}
		// Of rows that are all alike, the last ones are those that went or came.
		for ; same > 0 && (h.A0 == h.A1 && b[h.B0] == b[h.B1] || h.B0 == h.B1 && a[h.A0] == a[h.A1]); same-- {
			h.A0, h.A1, h.B0, h.B1 = h.A0+1, h.A1+1, h.B0+1, h.B1+1
		}
		if n := len(out); n > 0 {
			last := &out[n-1]
			// White that goes above a bar and color that comes below it are the bar growing.
			if h.A0-last.A1 < brief || bare(a[last.A1:h.A0]) && moves(*last)+moves(h) == 0 {
				last.A1, last.B1 = h.A1, h.B1
				continue
			}
		}
		out = append(out, h)
	}
	return out
}

// bare says whether rows show next to nothing but what the first or the last of them does.
func bare(marks []int32) bool {
	first, last := 0, 0
	for _, m := range marks {
		if m != marks[0] {
			first++
		}
		if m != marks[len(marks)-1] {
			last++
		}
	}
	return min(first, last) < brief
}

func uniform(marks []int32) bool {
	return !slices.ContainsFunc(marks, func(m int32) bool { return m != marks[0] })
}

// moves is how far a hunk moves the rows below it.
func moves(h diff.Hunk) int { return h.B1 - h.B0 - h.A1 + h.A0 }

// between goes through an alignment: through the stretches whose rows are each to be
// compared with one of the other picture, and through those of another height there.
func between(al alignment, height int, same func(a0, a1, b0 int), other func(h diff.Hunk)) {
	i, j := 0, 0
	for _, h := range al {
		if moves(h) == 0 {
			continue
		}
		same(i, h.A0, j)
		other(h)
		i, j = h.A1, h.B1
	}
	same(i, height, j)
}

// cost is how many rows of a strip an alignment leaves without one that looks the same on
// the other side. Room costs nothing, whether there is more of it between two things or
// something stands there now, unless less of it further down makes up for it: then nothing
// has moved. Past most, it is not counted any further.
func (c *Comparison) cost(s int, al alignment, most int) (n int) {
	a, b := c.strip(c.a, s), c.strip(c.b, s)
	by, before, free := 0, []int{0}, []int{0}
	between(al, len(a), func(a0, a1, b0 int) {
		for y := a0; y < a1 && n <= most; y++ {
			if a[y] != b[b0+y-a0] {
				if from, to := c.pixels(s, y, b0+y-a0); from < to {
					n++
					if !goesOn(a, y) && !goesOn(b, b0+y-a0) {
						n++
					}
				}
			}
		}
	}, func(h diff.Hunk) {
		rows := h.A1 - h.A0 + h.B1 - h.B0
		if !room(a, h.A0, h.A1) || !room(b, h.B0, h.B1) {
			n, rows = n+rows, 0
		}
		by += moves(h)
		before, free = append(before, by), append(free, rows)
		if i := slices.Index(before, by) + 1; i < len(before) {
			for _, rows := range free[i:] {
				n += rows
			}
			before, free = before[:i], free[:i]
		}
	})
	return n
}

// goesOn says whether a row is like the one above or below it.
func goesOn(of []int32, y int) bool {
	return y > 0 && of[y-1] == of[y] || y+1 < len(of) && of[y+1] == of[y]
}

// room says whether rows only go on with what is above or below them.
func room(of []int32, from, to int) bool {
	if from == to {
		return true
	}
	return uniform(of[from:to]) && (from > 0 && of[from-1] == of[from] || to < len(of) && of[to] == of[from])
}

// agree gives neighbors one alignment where it explains both as well as their own do. So
// a tick that stands in each row of a table is found to be new in the row whose name is.
func (c *Comparison) agree() {
	found := c.found
	take := func(s int, other alignment) {
		if slices.Equal(found[s], other) {
			return
		}
		if most := c.cost(s, found[s], math.MaxInt); c.cost(s, other, most) <= most {
			found[s] = other
		}
	}
	for s := range found {
		if c.a.Height == c.b.Height {
			take(s, nil) // everything is where it was
		}
		if s > 0 {
			take(s, found[s-1])
		}
	}
	for s := len(found) - 2; s >= 0; s-- {
		take(s, found[s+1])
	}
}

// column compares strips that share an alignment.
func (c *Comparison) column(from, to int, al alignment) {
	between(al, c.a.Height, func(a0, a1, b0 int) {
		for s := from; s < to; s++ {
			a, b := c.strip(c.a, s), c.strip(c.b, s)
			for y := a0; y < a1; y++ {
				if a[y] == b[b0+y-a0] {
					continue
				}
				if x0, x1 := c.pixels(s, y, b0+y-a0); x0 < x1 {
					c.add(Area{image.Rect(x0, y, x1, y+1), image.Rect(x0, b0+y-a0, x1, b0+y-a0+1)})
				}
			}
		}
	}, func(h diff.Hunk) {
		// All of it is one thing, such as a table's row, but for the empty room at its sides.
		empty := func(s int) bool {
			return room(c.strip(c.a, s), h.A0, h.A1) && room(c.strip(c.b, s), h.B0, h.B1)
		}
		first, last := from, to
		for first < last && empty(first) {
			first++
		}
		for first < last && empty(last-1) {
			last--
		}
		if first < last {
			c.add(Area{image.Rect(first*strip, h.A0, last*strip, h.A1), image.Rect(first*strip, h.B0, last*strip, h.B1)})
		}
	})
}

// add notes an area in the cells it covers.
func (c *Comparison) add(a Area) {
	at, cell := a.After, c.cell
	for y := at.Min.Y / cell; y <= max(at.Max.Y-1, at.Min.Y)/cell; y++ {
		for x := at.Min.X / cell; x <= (at.Max.X-1)/cell; x++ {
			part := a
			part.After.Min.X, part.After.Max.X = max(at.Min.X, x*cell), min(at.Max.X, (x+1)*cell)
			part.Before.Min.X, part.Before.Max.X = part.After.Min.X, part.After.Max.X
			if at.Dy() > 0 {
				part.After.Min.Y, part.After.Max.Y = max(at.Min.Y, y*cell), min(at.Max.Y, (y+1)*cell)
			}
			c.note(image.Pt(x, y), part)
		}
	}
	for len(c.cells) > mostCells {
		cells := c.cells
		c.cell, c.cells = 2*c.cell, map[image.Point]Area{}
		for at, of := range cells {
			c.note(at.Div(2), of)
		}
	}
}

func (c *Comparison) note(at image.Point, part Area) {
	if held, ok := c.cells[at]; ok {
		part = part.with(held)
	}
	c.cells[at] = part
}

// A pair is two rows, one of each picture, by the strips that are looked at together:
// neighbors mostly ask for the same rows, which then are unpacked once.
type pair struct{ side, a, b int }

const together = 16

// pixels finds the stretch of a strip in which pixels differ in one row.
func (c *Comparison) pixels(s, ya, yb int) (from, to int) {
	key := pair{s / together, ya, yb}
	spans, ok := c.spans[key]
	if !ok && c.left <= 0 {
		return s * strip, (s + 1) * strip
	}
	if !ok {
		c.left -= c.seen[0].at(ya) + c.seen[1].at(yb) + 2*together*strip
		if len(c.spans) == mostSpans {
			clear(c.spans)
		}
		for i := range spans {
			spans[i] = c.span(key.side*together+i, ya, yb)
		}
		c.spans[key] = spans
	}
	of := spans[s%together]
	return s*strip + int(of[0]), s*strip + int(of[1])
}

// span is where pixels differ within a strip, empty where none do.
func (c *Comparison) span(s, ya, yb int) (of [2]uint8) {
	if s >= len(c.found) || c.strip(c.a, s)[ya] == c.strip(c.b, s)[yb] {
		return of
	}
	from, to := 0, strip
	for from < to && !c.differ(s*strip+from) {
		from++
	}
	for to > from && !c.differ(s*strip+to-1) {
		to--
	}
	if from == to {
		return of
	}
	return [2]uint8{uint8(from), uint8(to)}
}

// differ says whether a pixel looks different: by more than half of what sets things off
// from each other around it. On one background, where text is, that is enough, so that a 5
// is told from a 6 in the smallest print. Less is enough there, too, where all around it is
// darker or lighter than before, so that a text in another color is told: one that is drawn
// half a pixel further is as dark as it was.
//
// A photograph that was made smaller, or packed, in another way has such pixels by chance. There, none
// next to it may have had about its color, and the place as a whole has to be darker or
// lighter.
func (c *Comparison) differ(x int) bool {
	a, b := &c.seen[0], &c.seen[1]
	here := a.from(b, x, 0, 0)
	if here <= faint {
		return false
	}
	c.left -= closely
	was, is := a.near(x), b.near(x)
	contrast := max(was.contrast(), is.contrast())
	least := faint + contrast/2
	if was.flat(&is) {
		return here > least || a.shade(b, x, around) > max(contrast/16, 1)
	}
	return here > least && max(a.apart(b, x), b.apart(a, x)) > least && a.shade(b, x, 1) > contrast/4
}

// A window is on the rows around one of a picture, which is white outside.
type window struct {
	p    *Picture
	y    int // from 1
	rows [2*around + 1][]byte
}

// How many pixels around one are looked at: for its background, and for the light there.
const (
	sight  = 2
	around = 4
)

// at goes to a row, and says how many pixels were unpacked for it.
func (w *window) at(y int) int {
	if w.y == y+1 {
		return 0
	}
	w.y = y + 1
	before := w.p.unpacked
	for i := range w.rows {
		w.rows[i] = nil
		if at := y + i - around; at >= 0 && at < w.p.Height {
			w.rows[i] = w.p.row(at) // of two bands at most, so that they stay
		}
	}
	return w.p.unpacked - before
}

// pixel gives a pixel's red, green and blue, in the row that is dy below.
func (w *window) pixel(x, dy int) (r, g, b int) {
	row := w.rows[dy+around]
	if x < 0 || row == nil || x >= w.p.Width {
		return 255, 255, 255
	}
	of := row[x*depth : x*depth+3]
	return int(of[0]), int(of[1]), int(of[2])
}

// from is how much a pixel differs from one of another picture, there or near it.
func (w *window) from(other *window, x, dx, dy int) int {
	r, g, b := w.pixel(x, 0)
	or, og, ob := other.pixel(x+dx, dy)
	return max(size(r-or), size(g-og), size(b-ob))
}

// apart is how much it differs from the one that is most like it, there or next to it:
// where a browser draws half a pixel further, there is one.
func (w *window) apart(other *window, x int) int {
	least := 255
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			least = min(least, w.from(other, x, dx, dy))
		}
	}
	return least
}

// A surrounding is what a pixel is seen with: the colors around it, and its own.
type surrounding [(2*sight + 1) * (2*sight + 1)]uint32

func (w *window) near(x int) (out surrounding) {
	for dy := range 2*sight + 1 {
		row, to := w.rows[dy+around-sight], out[dy*(2*sight+1):][:2*sight+1]
		for dx := range to {
			if at := x + dx - sight; row == nil || at < 0 || at >= w.p.Width {
				to[dx] = math.MaxUint32 // white
			} else {
				to[dx] = binary.LittleEndian.Uint32(row[at*depth:])
			}
		}
	}
	return out
}

// contrast is how much the colors differ.
func (s *surrounding) contrast() int {
	r, g, b, r1, g1, b1 := uint32(255), uint32(255), uint32(255), uint32(0), uint32(0), uint32(0)
	for _, of := range s {
		r, g, b = min(r, of&255), min(g, of>>8&255), min(b, of>>16&255)
		r1, g1, b1 = max(r1, of&255), max(g1, of>>8&255), max(b1, of>>16&255)
	}
	return int(max(r1-r, g1-g, b1-b))
}

// flat says whether two pictures have one background around a pixel, as text has and a
// photograph does not.
func (s *surrounding) flat(other *surrounding) bool {
	const enough = 5 // of 25
	for i, of := range s[:len(s)-enough+1] {
		if count(s[i:], of) >= enough && count(other[:], of) >= enough {
			return true
		}
	}
	return false
}

func count(all []uint32, of uint32) (n int) {
	for _, other := range all {
		if other == of {
			n++
		}
	}
	return n
}

// shade is how much the light up to so many pixels around one differs from that in another
// picture.
func (w *window) shade(other *window, x, far int) int {
	var by [3]int
	for dy := -far; dy <= far; dy++ {
		for dx := -far; dx <= far; dx++ {
			r, g, b := w.pixel(x+dx, dy)
			or, og, ob := other.pixel(x+dx, dy)
			by = [3]int{by[0] + r - or, by[1] + g - og, by[2] + b - ob}
		}
	}
	return max(size(by[0]), size(by[1]), size(by[2])) / ((2*far + 1) * (2*far + 1))
}

// Areas are the places in which the pictures differ, from the top of the page down. What is
// near each other is one, as the words of a line are.
func (c *Comparison) Areas() []Area { return c.joined(c.areas()) }

// Spots are the same places, each no larger than what touches.
func (c *Comparison) Spots() []Area { return c.joined(grouped(c.cells, 1, whatever)) }

func (c *Comparison) areas() [][]image.Point {
	return grouped(c.cells, max(3*finest/c.cell, 1), whatever)
}

func whatever(a, b Area) bool { return true }

func (c *Comparison) joined(groups [][]image.Point) (out []Area) {
	for _, group := range groups {
		out = append(out, union(c.cells, group))
	}
	return out
}

func union(cells map[image.Point]Area, group []image.Point) Area {
	area := cells[group[0]]
	for _, at := range group[1:] {
		area = area.with(cells[at])
	}
	return area
}

// grouped takes cells together that are up to so many apart, if what differs in them is one
// thing, from the top of the page down.
func grouped(cells map[image.Point]Area, near int, one func(a, b Area) bool) (out [][]image.Point) {
	left := maps.Clone(cells)
	for _, start := range slices.SortedFunc(maps.Keys(cells), func(p, q image.Point) int { return cmp.Or(p.Y-q.Y, p.X-q.X) }) {
		if _, ok := left[start]; !ok {
			continue
		}
		delete(left, start)
		group := []image.Point{start}
		for next := 0; next < len(group); next++ {
			for dy := -near; dy <= near; dy++ {
				for dx := -near; dx <= near; dx++ {
					to := group[next].Add(image.Pt(dx, dy))
					if other, ok := left[to]; ok && one(cells[group[next]], other) {
						delete(left, to)
						group = append(group, to)
					}
				}
			}
		}
		out = append(out, group)
	}
	return out
}
