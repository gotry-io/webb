package picture

import (
	"cmp"
	"image"
	"maps"
	"slices"
	"sort"

	"github.com/gotry-io/webb/internal/diff"
)

// Take takes the differences at places out of a comparison, and gives them as one of their
// own. The places are of the first picture and of the second.
//
// What is close together is one thing, and is taken as a whole when a good part of it is at the
// places. Two pictures of a carousel have here and there the same color, and each letter of
// two names may have a stroke of the other's.
func (c *Comparison) Take(before, after []image.Rectangle) *Comparison {
	at := func(r image.Rectangle, places []image.Rectangle) bool {
		return slices.ContainsFunc(places, func(p image.Rectangle) bool { return Near(r, p) })
	}
	out := *c
	out.cells = map[image.Point]Area{}
	touch := func(a, b Area) bool { return Near(a.Before, b.Before) || Near(a.After, b.After) }
	for _, thing := range grouped(c.cells, 1, touch) {
		there := slices.Clone(thing)
		there = slices.DeleteFunc(there, func(p image.Point) bool { return !at(c.cells[p].Before, before) && !at(c.cells[p].After, after) })
		if len(there)*goodPart >= len(thing) {
			there = thing
		}
		for _, p := range there {
			out.cells[p] = c.cells[p]
			delete(c.cells, p)
		}
	}
	return &out
}

const goodPart = 4 // of so many

// TakeWithin takes those out that lie within one place of the first picture and one of the
// second.
func (c *Comparison) TakeWithin(within Area) *Comparison {
	out := *c
	out.cells = map[image.Point]Area{}
	for at, of := range c.cells {
		if of.with(within) == within {
			out.cells[at] = of
			delete(c.cells, at)
		}
	}
	return &out
}

// None says whether nothing differs.
func (c *Comparison) None() bool { return len(c.cells) == 0 }

// Near says whether two places meet, or lie closer together than what belongs to one thing
// does. A place may have no height.
func Near(a, b image.Rectangle) bool {
	const by = 8
	return a.Min.X < b.Max.X+by && b.Min.X < a.Max.X+by && a.Min.Y <= b.Max.Y+by && b.Min.Y <= a.Max.Y+by
}

// Give puts the differences of another part of the same comparison back.
func (c *Comparison) Give(part *Comparison) { maps.Copy(c.cells, part.cells) }

// To is where in the second picture a place of the first is, and Back the other way.
func (c *Comparison) To(r image.Rectangle) image.Rectangle {
	return c.follow(r, func(h diff.Hunk) diff.Hunk { return h })
}

func (c *Comparison) Back(r image.Rectangle) image.Rectangle {
	return c.follow(r, func(h diff.Hunk) diff.Hunk { return diff.Hunk{A0: h.B0, A1: h.B1, B0: h.A0, B1: h.A1} })
}

func (c *Comparison) follow(r image.Rectangle, way func(diff.Hunk) diff.Hunk) image.Rectangle {
	out := r
	first, last := c.nearest(r.Min.X), c.nearest(r.Max.X-1)
	for s := first; s <= max(first, last); s++ {
		top, bottom := r.Min.Y, r.Max.Y
		al := c.found[s]
		// The last hunk that begins before a row says where the row is. Where something came in
		// at a place, it is there now.
		if i := sort.Search(len(al), func(i int) bool { return way(al[i]).A0 > r.Min.Y }); i > 0 {
			if h := way(al[i-1]); r.Min.Y >= h.A1 {
				top = r.Min.Y + h.B1 - h.A1
			} else {
				top = h.B0
			}
		}
		if i := sort.Search(len(al), func(i int) bool { return way(al[i]).A0 >= r.Max.Y }); i > 0 {
			if h := way(al[i-1]); r.Max.Y >= h.A1 {
				bottom = r.Max.Y + h.B1 - h.A1
			} else {
				bottom = h.B1
			}
		}
		top, bottom = min(top, bottom), max(top, bottom)
		if s == first {
			out.Min.Y, out.Max.Y = top, bottom
		} else {
			out.Min.Y, out.Max.Y = min(out.Min.Y, top), max(out.Max.Y, bottom)
		}
	}
	return out
}

// nearest is the strip an x lies in, or the first or last one for an x beside the pictures.
func (c *Comparison) nearest(x int) int { return min(max(x/strip, 0), len(c.found)-1) }

// Moved counts the differences that cannot be undone in the second picture, since what is
// there has another height than in the first.
func (c *Comparison) Moved() (n int) {
	for _, of := range c.cells {
		if of.Before.Size() != of.After.Size() {
			n++
		}
	}
	return n
}

// Undone is the second picture as a PNG, with what the first shows in the places in which
// they differ, but for another part of the same comparison, which is left alone. It says
// which places it had to leave as they are, too.
func (c *Comparison) Undone(but *Comparison) (data []byte, left []Area) {
	places := make([][]Area, len(c.b.bands)) // by the rows that are kept together
	undo := func(a Area) {
		for n := a.After.Min.Y / band; n*band < a.After.Max.Y; n++ {
			places[n] = append(places[n], a)
		}
	}
	rest := *c
	rest.cells = map[image.Point]Area{}
	others := slices.Collect(maps.Values(but.cells))
	for _, group := range grouped(c.cells, 1, func(a, b Area) bool { return true }) {
		spot := union(c.cells, group)
		meets := func(a Area) bool { return a.Before.Overlaps(spot.Before) || a.After.Overlaps(spot.After) }
		// All of it, where pixels between are the same only nearly.
		if spot.Before.Size() == spot.After.Size() && !slices.ContainsFunc(others, meets) {
			undo(spot)
			continue
		}
		for _, at := range group {
			if of := c.cells[at]; of.Before.Size() == of.After.Size() {
				undo(of)
			} else {
				rest.cells[at] = of
			}
		}
	}
	var rows []byte
	size := c.b.Width * depth
	return written(c.b.Width, c.b.Height, func(y int) []byte {
		at := y % band * size
		if at == 0 {
			rows = rows[:0]
			for i := y; i < min(y+band, c.b.Height); i++ {
				rows = append(rows, c.b.row(i)...)
			}
			c.under(rows, y, places[y/band])
		}
		return rows[at : at+size]
	}), rest.Areas()
}

// under writes what the first picture shows in some places into rows of the second, which
// begin at top. It goes through them as they stand in the first, whose rows then are
// unpacked once.
func (c *Comparison) under(rows []byte, top int, places []Area) {
	slices.SortFunc(places, func(a, b Area) int { return cmp.Compare(a.Before.Min.Y, b.Before.Min.Y) })
	size := c.b.Width * depth
	for _, of := range places {
		for y := max(of.After.Min.Y, top); y < min(of.After.Max.Y, top+len(rows)/size); y++ {
			for x := of.After.Min.X; x < min(of.After.Max.X, c.b.Width); x++ {
				copy(rows[(y-top)*size+x*depth:], c.a.at(of.Before.Min.X+x-of.After.Min.X, of.Before.Min.Y+y-of.After.Min.Y))
			}
		}
	}
}
