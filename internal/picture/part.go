package picture

import (
	"image"
	"maps"
	"slices"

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
		// Where something came in at a place, it is there now.
		top, bottom := r.Min.Y, r.Max.Y
		for _, h := range c.found[s] {
			h = way(h)
			switch {
			case r.Min.Y >= h.A1:
				top = r.Min.Y + h.B1 - h.A1
			case r.Min.Y >= h.A0:
				top = h.B0
			}
			switch {
			case r.Max.Y == h.A0:
			case r.Max.Y >= h.A1:
				bottom = r.Max.Y + h.B1 - h.A1
			case r.Max.Y > h.A0:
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

func (c *Comparison) meets(place Area) bool {
	for _, of := range c.cells {
		if of.Before.Overlaps(place.Before) || of.After.Overlaps(place.After) {
			return true
		}
	}
	return false
}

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
	var places []Area
	rest := *c
	rest.cells = map[image.Point]Area{}
	for _, spot := range c.Spots() {
		// All of it, where pixels between are the same only nearly.
		if spot.Before.Size() == spot.After.Size() && !but.meets(spot) {
			places = append(places, spot)
			continue
		}
		for at, of := range c.cells {
			if of.with(spot) != spot {
				continue
			}
			if of.Before.Size() == of.After.Size() {
				places = append(places, of)
			} else {
				rest.cells[at] = of
			}
		}
	}
	var row []byte
	return written(c.b.Width, c.b.Height, func(y int) []byte {
		row = append(row[:0], c.b.row(y)...)
		for _, of := range places {
			if y < of.After.Min.Y || y >= of.After.Max.Y {
				continue
			}
			for x := of.After.Min.X; x < min(of.After.Max.X, c.b.Width); x++ {
				copy(row[x*depth:], c.a.at(of.Before.Min.X+x-of.After.Min.X, of.Before.Min.Y+y-of.After.Min.Y))
			}
		}
		return row
	}), rest.Areas()
}
