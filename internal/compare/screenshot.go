package compare

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/picture"
)

// How a page that is compared by what it looks like is judged is in
// docs/design/screenshots.md, Comparing. The words and the memory are those of texts.

// A Screenshot is what a page looked like: which picture shows it, and what is to be known
// of that to compare it with another one.
type Screenshot struct {
	Digest string    `json:"digest"` // of the PNG
	Width  int       `json:"width"`
	Height int       `json:"height"`
	At     time.Time `json:"read_at"` // when it was taken

	ConsentBanner string `json:"consent_banner,omitzero"` // that is not in it, as a selector

	// What is kept with the picture and not here. Two that have different digests are
	// compared by Picture and Lines. PNG is set in what is to be held when it is none of
	// those that were compared.
	Lines   []Spoken         `json:"-"`
	Picture *picture.Picture `json:"-"`
	PNG     []byte           `json:"-"`
}

// A Place is a part of a picture, in pixels. It has no height where there is nothing, and
// the other picture has something.
type Place struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

func placed(r image.Rectangle) Place { return Place{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} }

// Rect is the place as pictures have it.
func (p Place) Rect() image.Rectangle { return image.Rect(p.X, p.Y, p.X+p.Width, p.Y+p.Height) }

// Text says where the place is and how large, for people.
func (p Place) Text() string {
	where := "at the top"
	if p.Y > 0 {
		where = strconv.Itoa(p.Y) + " pixels down"
	}
	if p.X > 0 {
		where += ", " + strconv.Itoa(p.X) + " across"
	}
	return strconv.Itoa(p.Width) + " × " + strconv.Itoa(p.Height) + ", " + where
}

// Spoken is a line of text that a picture shows.
type Spoken struct {
	Text string `json:"text"`
	Place
}

// An Area is a place that looks different, in the picture before and in the one after.
type Area struct {
	Before Place `json:"before"`
	After  Place `json:"after"`
}

// NameOf is what a PNG is known by.
func NameOf(png []byte) string {
	sum := sha256.Sum256(png)
	return hex.EncodeToString(sum[:])
}

// Speaking are the lines a clock or a counter may be in, which are of use to compare
// pictures by.
func Speaking(lines []Spoken) (out []Spoken) {
	for _, l := range lines {
		said, moments := withoutClocks(plain(l.Text))
		if len(moments) > 0 || slices.ContainsFunc(words(said), func(w string) bool { _, ok := counted(w); return ok }) {
			out = append(out, l)
		}
	}
	return out
}

const mostAreas = 100

// A look compares two pictures, or three.
type look struct {
	*comparison
	held   *Screenshot
	now    *Screenshot         // the reading that is nearer to what is held
	differ *picture.Comparison // of the two, less what is set aside
	aside  map[Reason]*picture.Comparison
	doubts []image.Rectangle // where the readings disagree, in now
	counts []grown
	since  int64
}

// A grown line is one in which only whole numbers grew.
type grown struct {
	was, is Spoken
	id      uint64
	rests   bool
}

// pictures compares what the page looks like.
func (c *comparison) pictures() {
	held, first, second := c.held.Screenshot, c.first.Screenshot, (*Screenshot)(nil)
	if c.second != nil {
		second = c.second.Screenshot
	}
	if first.Digest == held.Digest && (second == nil || second.Digest == held.Digest) {
		return
	}
	l := &look{comparison: c, held: held, now: first, differ: picture.Compare(held.Picture, first.Picture), aside: map[Reason]*picture.Comparison{}}
	if second != nil && second.Digest != first.Digest {
		l.disagree(first, second)
	}
	if places := c.unsettled(); len(places) > 0 {
		l.leave(Waiting, l.differ.Take(places, nil))
	}
	l.lines()
	l.returning()
	l.stayed()
	told := l.differ.Areas()
	for _, g := range l.counts {
		if !g.rests {
			c.tells(g.id)
		}
	}
	l.setAside(len(told) > 0)
	if len(told) == 0 {
		return
	}
	c.changed = true
	if second == nil {
		return // it is to be read again
	}
	for _, a := range told {
		if a.Before.Dy() > 0 {
			c.went(l.shows(held, a.Before))
		}
	}
	next, left := l.next()
	c.held.Screenshot = next
	told = append(told, left...)
	slices.SortStableFunc(told, func(a, b picture.Area) int { return cmp.Or(a.After.Min.Y-b.After.Min.Y, a.After.Min.X-b.After.Min.X) })
	for i := range c.Places {
		c.Places[i].Place = placed(l.differ.To(c.Places[i].Rect()))
	}
	c.difference.look(told)
}

// shows is what a place of a picture is remembered by.
func (l *look) shows(s *Screenshot, at image.Rectangle) uint64 {
	return digest(3, s.Picture.Digest(at))
}

func (l *look) leave(why Reason, part *picture.Comparison) {
	if part.None() {
		return
	}
	if l.aside[why] == nil {
		l.aside[why] = part
	} else {
		l.aside[why].Give(part)
	}
}

// disagree leaves out the places in which the readings differ from each other, but for a
// clock that went on between them.
func (l *look) disagree(first, second *Screenshot) {
	between := picture.Compare(first.Picture, second.Picture)
	for _, p := range likenesses(first.Lines, second.Lines, between, second.At.Sub(first.At)) {
		if p.clock {
			between.TakeWithin(p.within())
		}
	}
	doubts := between.Spots()
	if len(doubts) == 0 {
		return
	}
	var inFirst, inSecond []image.Rectangle
	for _, d := range doubts {
		inFirst, inSecond = append(inFirst, d.Before), append(inSecond, d.After)
	}
	toFirst, toSecond := l.differ, picture.Compare(l.held.Picture, second.Picture)
	offFirst, offSecond := toFirst.Take(nil, inFirst), toSecond.Take(nil, inSecond)
	spotsFirst, spotsSecond := offFirst.Spots(), offSecond.Spots()
	for i := range doubts {
		// Where each of the readings shows something of its own, it is another one each time.
		own := at(spotsFirst, inFirst[i]) && at(spotsSecond, inSecond[i])
		l.disputed(toFirst.Back(inFirst[i]), own)
	}
	l.doubts = inFirst
	off := offFirst
	if offSecond.Moved() < offFirst.Moved() {
		l.now, l.differ, l.doubts, off = second, toSecond, inSecond, offSecond
	}
	l.leave(Unstable, off)
}

func at(spots []picture.Area, place image.Rectangle) bool {
	return slices.ContainsFunc(spots, func(s picture.Area) bool { return picture.Near(s.After, place) })
}

// A likeness is that of two lines that stand in one place and say the same of another
// moment, or with numbers that grew.
type likeness struct {
	was, is Spoken
	clock   bool
	id      uint64 // of the counter
}

// within is the place of both lines, the longer of which needs more room, with what sticks
// out of the letters.
func (p likeness) within() picture.Area {
	was, is := p.was.Rect().Inset(-4), p.is.Rect().Inset(-4)
	was.Min.X, was.Max.X = min(was.Min.X, is.Min.X), max(was.Max.X, is.Max.X)
	is.Min.X, is.Max.X = was.Min.X, was.Max.X
	return picture.Area{Before: was, After: is}
}

// alikes is how many lines that stand in the place of one, and say the same but for numbers
// and moments, are looked at closely.
const alikes = 20

// likenesses finds the lines of two pictures that differ only so, one at most for each line
// of the first.
func likenesses(was, is []Spoken, of *picture.Comparison, passed time.Duration) (out []likeness) {
	if of.None() || len(was) == 0 || len(is) == 0 {
		return nil
	}
	names := table{}
	read := func(from []Spoken) []line {
		out := make([]line, len(from))
		for i, s := range from {
			out[i], _ = names.line(strings.Join(strings.Fields(s.Text), " "))
		}
		return out
	}
	held, now := read(was), read(is)
	ownStamps(names, held, now)
	shapes := make([]string, len(now))
	for k := range now {
		shapes[k] = uncounted(now[k].said)
	}
	j := &judge{passed: passed}
	for i, w := range was {
		to, shape, looked := of.To(w.Rect()), uncounted(held[i].said), 0
		for k, n := range is {
			if held[i].text == now[k].text || !to.Overlaps(n.Rect()) || held[i].key != now[k].key && shape != shapes[k] {
				continue
			}
			if held[i].key == now[k].key && sameMoments(held[i], now[k], passed) {
				out = append(out, likeness{was: w, is: n, clock: true})
				break
			}
			if j.grew(held[i], now[k]) {
				out = append(out, likeness{was: w, is: n, id: digest(4, shape)})
				break
			}
			if looked++; looked == alikes {
				break
			}
		}
	}
	return out
}

// lines leaves out those in which only a clock went on, and the counters that rest.
func (l *look) lines() {
	for _, p := range likenesses(l.held.Lines, l.now.Lines, l.differ, l.now.At.Sub(l.held.At)) {
		if p.clock {
			l.leave(Clock, l.differ.TakeWithin(p.within()))
			continue
		}
		g := grown{p.was, p.is, p.id, l.rests(p.id)}
		if part := l.differ.TakeWithin(p.within()); part.None() {
			continue
		} else if g.rests {
			l.leave(Counter, part)
		} else {
			l.differ.Give(part)
		}
		l.counts = append(l.counts, g)
	}
}

// returning leaves out what the page went back to before.
func (l *look) returning() {
	knows := func(s *Screenshot, at image.Rectangle) bool { return at.Dy() == 0 || l.knows(l.shows(s, at)) }
	for _, a := range l.differ.Areas() {
		if was, is := knows(l.held, a.Before), knows(l.now, a.After); was && is {
			l.leave(Waiting, l.differ.TakeWithin(a))
		}
	}
}

// stayed gives back what waited for long enough, and notes since when the rest does.
func (l *look) stayed() {
	waiting := l.aside[Waiting]
	if waiting == nil {
		return
	}
	l.since = l.mind.now
	for _, a := range waiting.Areas() {
		id := digest(l.shows(l.held, a.Before), "gone")
		if a.After.Dy() > 0 {
			id = digest(l.shows(l.now, a.After), "came")
		}
		since := l.mind.since(id)
		if l.stood(since) {
			l.differ.Give(waiting.TakeWithin(a))
			continue
		}
		l.Waiting[id] = since
		l.since = min(l.since, since)
	}
	l.again(waiting)
}

// setAside lists what is not told, in the picture that is held from now on.
func (l *look) setAside(changed bool) {
	list := func(why Reason, places []image.Rectangle) {
		if len(places) == 0 {
			return
		}
		a := l.comparison.setAside(why)
		for _, p := range places {
			if !changed {
				p = l.differ.Back(p)
			}
			if len(a.Areas) == asideLines {
				a.CutCount++
				continue
			}
			a.Areas = append(a.Areas, placed(p))
		}
		if why == Waiting {
			a.since(l.since)
		}
	}
	list(Unstable, l.doubts)
	for _, why := range []Reason{Waiting, Counter, Clock} {
		if part := l.aside[why]; part != nil {
			var places []image.Rectangle
			for _, a := range part.Areas() {
				places = append(places, a.After)
			}
			list(why, places)
		}
	}
}

// next is what to hold: what the page looks like now, and before in what is set aside. It
// says which of this cannot be shown so.
func (l *look) next() (*Screenshot, []picture.Area) {
	next := *l.now
	stays := l.aside[Unstable]
	for _, why := range []Reason{Waiting, Counter} {
		if part := l.aside[why]; stays == nil {
			stays = part
		} else if part != nil {
			stays.Give(part)
		}
	}
	if stays == nil || stays.None() {
		return &next, nil
	}
	var places []image.Rectangle
	for _, a := range stays.Spots() {
		places = append(places, a.After)
	}
	next.Lines = slices.DeleteFunc(slices.Clone(next.Lines), func(s Spoken) bool {
		return slices.ContainsFunc(places, func(p image.Rectangle) bool { return p.Overlaps(s.Rect()) })
	})
	for _, g := range l.counts {
		if g.rests {
			next.Lines = append(next.Lines, Spoken{g.was.Text, g.is.Place})
		}
	}
	data, left := stays.Undone(l.differ)
	next.PNG, next.Digest, next.Picture = data, NameOf(data), nil
	return &next, left
}

// look puts what looks different into the difference.
func (d *Difference) look(areas []picture.Area) {
	for _, a := range areas {
		if len(d.Areas) == mostAreas {
			d.CutCount++
			continue
		}
		d.Areas = append(d.Areas, Area{placed(a.Before), placed(a.After)})
	}
}

// text is what an area is for a person.
func (a Area) text() string {
	op, of := "~ ", a.After
	switch {
	case a.Before.Height == 0:
		op = "+ "
	case a.After.Height == 0:
		op, of = "- ", a.Before
	}
	return op + of.Text()
}

// Unsettled is a place in which the readings of a page disagreed.
type Unsettled struct {
	Place       // in the picture that is held
	At    int64 `json:"at"`             // the last time
	Known bool  `json:"known,omitzero"` // it is another one each time, or was so in two checks
}

const maxPlaces = 200

// unsettled are the places whose looks come and go.
func (m *mind) unsettled() (out []image.Rectangle) {
	for _, p := range m.Places {
		if p.Known && m.fresh(p.At) {
			out = append(out, p.Rect())
		}
	}
	return out
}

// disputed notes a place in which two readings disagree. own is that each had something
// there that nobody saw before.
func (m *mind) disputed(at image.Rectangle, own bool) {
	known := own
	for _, p := range m.Places {
		// In a second check, that is no change that a site's servers take over one by one.
		known = known || m.fresh(p.At) && picture.Near(p.Rect(), at) && (p.Known || p.At != m.now)
	}
	within := func(a, b image.Rectangle) bool {
		return a.Min.X >= b.Min.X && a.Max.X <= b.Max.X && a.Min.Y >= b.Min.Y && a.Max.Y <= b.Max.Y
	}
	for i, p := range m.Places {
		if within(at, p.Rect()) {
			m.Places[i].At, m.Places[i].Known = m.now, known
			return
		}
	}
	m.Places = slices.DeleteFunc(m.Places, func(p Unsettled) bool { return within(p.Rect(), at) })
	m.Places = append(m.Places, Unsettled{placed(at), m.now, known})
}

// again notes that the looks of places came or went once more.
func (m *mind) again(what *picture.Comparison) {
	spots := what.Spots()
	for i, p := range m.Places {
		if p.Known && slices.ContainsFunc(spots, func(s picture.Area) bool { return picture.Near(s.Before, p.Rect()) }) {
			m.Places[i].At = m.now
		}
	}
}

func (m *mind) settle() {
	m.Places = slices.DeleteFunc(m.Places, func(p Unsettled) bool { return !m.fresh(p.At) })
	if more := len(m.Places) - maxPlaces; more > 0 {
		slices.SortStableFunc(m.Places, func(a, b Unsettled) int { return cmp.Compare(a.At, b.At) })
		m.Places = m.Places[more:]
	}
	if len(m.Places) == 0 {
		m.Places = nil
	}
}
