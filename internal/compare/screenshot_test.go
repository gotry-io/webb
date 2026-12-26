package compare

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/picture"
)

// A window is the page of a shop as a browser would draw it: a price beside a photo, with the line below
// it, and what stands above all of it.
type window struct {
	banner int // its height
	photo  string
	price  string
	line   string
	notice string // under all of it
}

var open = window{photo: "cat", price: "$20", line: "in stock"}

func (s window) with(change func(*window)) window {
	change(&s)
	return s
}

func (s window) content(t *testing.T) Content {
	t.Helper()
	from := func(of string) *rand.Rand {
		h := fnv.New64()
		h.Write([]byte(of))
		return rand.New(rand.NewPCG(h.Sum64(), 1))
	}
	img := image.NewRGBA(image.Rect(0, 0, 640, 400+s.banner))
	fill := func(r image.Rectangle, with color.Color) {
		draw.Draw(img, r, image.NewUniform(with), image.Point{}, draw.Src)
	}
	fill(img.Rect, color.White)
	var lines []Spoken
	write := func(x, y int, says string) {
		lines = append(lines, Spoken{says, Place{x, y, len(says) * 8, 10}})
		for i, r := range says {
			glyph := from(string(r))
			for at := range 15 {
				if r != ' ' && glyph.IntN(2) == 0 {
					dx, dy := x+i*8+at%3*2, y+at/3*2
					fill(image.Rect(dx, dy, dx+2, dy+2), color.Black)
				}
			}
		}
	}
	if s.banner > 0 {
		fill(image.Rect(0, 0, 640, s.banner), color.RGBA{250, 220, 120, 255})
		write(20, s.banner/2-5, "Sale until Friday")
	}
	photo, y := from(s.photo), s.banner
	for by := range 6 {
		for bx := range 10 {
			c := color.RGBA{uint8(photo.IntN(256)), uint8(photo.IntN(256)), uint8(photo.IntN(256)), 255}
			fill(image.Rect(20+bx*20, y+40+by*20, 40+bx*20, y+60+by*20), c)
		}
	}
	write(20, y+10, "The shop of a page")
	write(300, y+60, s.price)
	write(300, y+200, s.line)
	write(20, y+300, "All that is below it")
	write(20, y+340, s.notice)
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return Content{Screenshot: &Screenshot{Digest: NameOf(data.Bytes()), Width: 640, Height: img.Rect.Dy(), Lines: Speaking(lines), PNG: data.Bytes()}}
}

// A viewing checks a page by what it looks like, and keeps the pictures as a server does.
type viewing struct {
	*watch
	pictures map[string]*Screenshot
}

func viewed(t *testing.T, s window) *viewing {
	v := &viewing{pictures: map[string]*Screenshot{}}
	c := v.keep(s.content(t))
	c.Screenshot.At = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	v.watch = watching(t, c)
	return v
}

func (v *viewing) keep(c Content) Content {
	kept := *c.Screenshot
	v.pictures[kept.Digest] = &kept
	c.Screenshot.PNG = nil
	return c
}

func (v *viewing) look(after time.Duration, readings ...window) Result {
	v.t.Helper()
	load := func(s *Screenshot) {
		kept := v.pictures[s.Digest]
		p, err := picture.Read(kept.PNG)
		if err != nil {
			v.t.Fatal(err)
		}
		s.Picture, s.Lines = p, kept.Lines
	}
	load(v.held.Screenshot)
	before := *v.held.Screenshot
	var all []Content
	for i, s := range readings {
		c := v.keep(s.content(v.t))
		c.Screenshot.At = v.at.Add(after + time.Duration(i)*time.Minute)
		load(c.Screenshot)
		all = append(all, c)
	}
	r := v.check(after, all...)
	if s := r.Held.Screenshot; s.PNG != nil {
		kept := *s
		v.pictures[s.Digest] = &kept
	}
	// Whatever is held anew was told, and nothing else.
	load(v.held.Screenshot)
	var told []string
	if r.Difference != nil {
		for _, a := range r.Difference.Areas {
			told = append(told, fmt.Sprint(a.After.Rect()))
		}
	}
	var changed []string
	differ := picture.Compare(before.Picture, v.held.Screenshot.Picture)
	for _, l := range likenesses(before.Lines, v.held.Screenshot.Lines, differ, v.at.Sub(before.At)) {
		if l.clock {
			differ.TakeWithin(l.within())
		}
	}
	for _, a := range differ.Areas() {
		changed = append(changed, fmt.Sprint(a.After))
	}
	if strings.Join(told, " ") != strings.Join(changed, " ") {
		v.t.Errorf("%s: told of %v, and what is held changed in %v", v.at.Format("Jan 2 15:04"), told, changed)
	}
	return r
}

func areasFor(r Result, why Reason) string {
	for _, a := range r.Aside {
		if a.Reason == why {
			return fmt.Sprint(a.Areas)
		}
	}
	return ""
}

const priceChanged = "The page looks different in one place:\n~ 14 × 10, 60 pixels down, 308 across"

func TestAPictureThatChanged(t *testing.T) {
	w := viewed(t, open)
	w.tells(w.look(time.Hour, open), "")
	dearer := open.with(func(s *window) { s.price = "$35" })
	w.tells(w.look(time.Hour, dearer), priceChanged)
	w.tells(w.look(time.Hour, dearer), "")
	w.tells(w.look(time.Hour, dearer.with(func(s *window) { s.banner, s.price = 40, "$20" })),
		"The page looks different in 2 places:\n+ 640 × 40, at the top\n~ 14 × 10, 100 pixels down, 308 across")
	r := w.look(time.Hour, open)
	w.tells(r, "The page looks different in one place:\n- 640 × 40, at the top")
	text, err := json.Marshal(r.Difference)
	if want := `{"areas":[{"before":{"x":0,"y":0,"width":640,"height":40},"after":{"x":0,"y":0,"width":640,"height":0}}]}`; err != nil || string(text) != want {
		t.Errorf("as JSON %s, %v", text, err)
	}
}

func TestAPriceBesideACarousel(t *testing.T) {
	photo := func(name string) window { return open.with(func(s *window) { s.photo = name }) }
	dearer := func(name string) window { return photo(name).with(func(s *window) { s.price = "$35" }) }
	w := viewed(t, photo("1"))
	r := w.look(time.Hour, photo("2"), photo("3"))
	w.tells(r, "")
	if got := areasFor(r, Unstable); got != "[{20 40 200 120}]" {
		t.Errorf("set aside as unstable: %q", got)
	}
	r = w.look(time.Hour, dearer("4"), dearer("5"))
	w.tells(r, priceChanged)
	if got := areasFor(r, Unstable); got != "[{20 40 200 120}]" {
		t.Errorf("set aside beside a price: %q", got)
	}
	// Both readings show one photo by chance.
	r = w.look(time.Hour, dearer("6"))
	w.tells(r, "")
	if got := areasFor(r, Waiting); got != "[{20 40 200 120}]" {
		t.Errorf("waits: %q", got)
	}
	// The shop has found the photo it stays with.
	w.tells(w.look(12*time.Hour, dearer("6")), "")
	w.tells(w.look(12*time.Hour, dearer("6")), "The page looks different in one place:\n~ 200 × 120, 40 pixels down, 20 across")
	w.tells(w.look(time.Hour, dearer("6")), "")
}

func TestABlockThatDidNotLoad(t *testing.T) {
	w := viewed(t, open)
	lacks := open.with(func(s *window) { s.line = "" })
	r := w.look(time.Hour, lacks, open)
	w.tells(r, "")
	if got := areasFor(r, Unstable); got != "[{300 200 62 10}]" {
		t.Errorf("set aside: %q", got)
	}
	// Once is what a change looks like that a site's servers take over one by one.
	w.tells(w.look(time.Hour, lacks), "The page looks different in one place:\n~ 62 × 10, 200 pixels down, 300 across")
}

// What only one reading has is not held, also when something else is told. So the next check
// finds it.
func TestAChangeInOneOfTwoReadings(t *testing.T) {
	for name, more := range map[string]struct {
		change func(*window)
		later  string
	}{
		"in its place":      {func(s *window) { s.line = "sold out" }, "The page looks different in one place:\n~ 62 × 10, 200 pixels down, 300 across"},
		"which moves all":   {func(s *window) { s.banner = 40 }, "The page looks different in one place:\n+ 640 × 40, at the top"},
		"where nothing was": {func(s *window) { s.notice = "Closed" }, "The page looks different in one place:\n~ 46 × 10, 340 pixels down, 20 across"},
	} {
		for order := range 2 {
			w := viewed(t, open)
			one := open.with(func(s *window) { s.price = "$35" })
			readings := []window{one, one.with(more.change)}
			if order == 1 {
				readings[0], readings[1] = readings[1], readings[0]
			}
			w.tells(w.look(time.Hour, readings...), priceChanged)
			if t.Failed() {
				t.Fatalf("%s, %d", name, order)
			}
			w.tells(w.look(time.Hour, one.with(more.change)), more.later)
		}
	}
}

func TestAPictureThatGoesBackAndForth(t *testing.T) {
	w := viewed(t, open)
	other := open.with(func(s *window) { s.price = "$35" })
	for range 2 {
		w.tells(w.look(time.Hour, other), priceChanged)
		w.tells(w.look(time.Hour, open), priceChanged)
	}
	r := w.look(time.Hour, other)
	w.tells(r, "")
	if got := areasFor(r, Waiting); got != "[{308 60 14 10}]" {
		t.Errorf("waits: %q", got)
	}
	since := w.at
	w.tells(w.look(12*time.Hour, other), "")
	r = w.look(11*time.Hour, other)
	w.tells(r, priceChanged)
	if since.Add(23 * time.Hour).After(w.at) {
		t.Error("it was told early")
	}
}

func TestClocksInPictures(t *testing.T) {
	says := func(line string) window { return open.with(func(s *window) { s.line = line }) }
	w := viewed(t, says("updated 3 hours ago by Ann"))
	r := w.look(2*time.Hour, says("updated 5 hours ago by Ann"))
	w.tells(r, "")
	if got := areasFor(r, Clock); got == "" {
		t.Errorf("set aside: %+v", r.Aside)
	}
	w.tells(w.look(8*time.Hour, says("updated 13 hours ago by Ann")), "")
	// The same words, and another moment.
	w.tells(w.look(time.Hour, says("updated 2 minutes ago by Ann")), "The page looks different in one place:\n~ 158 × 10, 200 pixels down, 364 across")
	// Another change beside it is told with a clock that goes on, or without.
	w.tells(w.look(time.Hour, says("updated 1 hour ago by Ann").with(func(s *window) { s.price = "$35" })), priceChanged)
	w.tells(w.look(time.Hour, says("updated 2 hours ago by Bob").with(func(s *window) { s.price = "$35" })), "The page looks different in one place:\n~ 142 × 10, 200 pixels down, 364 across")
	// Between two readings.
	w.tells(w.look(time.Hour, says("updated 3 hours ago by Bob").with(func(s *window) { s.price = "$20" }), says("updated 180 minutes ago by Bob").with(func(s *window) { s.price = "$20" })), priceChanged)
}

func TestCountersInPictures(t *testing.T) {
	stars := func(n int) window { return open.with(func(s *window) { s.line = fmt.Sprint(n, " stars") }) }
	w := viewed(t, stars(10))
	told := 0
	for n := 1; n <= 30; n++ {
		if r := w.look(time.Hour, stars(10+n*11)); r.Verdict == Changed {
			told++
		} else if got := areasFor(r, Counter); n < 28 && got == "" {
			t.Errorf("not set aside: %+v", r.Aside)
		}
	}
	if told != 4 { // three at once, and one a day later
		t.Errorf("told %d times", told)
	}
	w.tells(w.look(time.Hour, stars(12)), "The page looks different in one place:\n~ 70 × 10, 200 pixels down, 300 across")
}

func TestPicturesAndText(t *testing.T) {
	both := func(s window, markdown string) Content {
		c := s.content(t)
		p, err := picture.Read(c.Screenshot.PNG)
		if err != nil {
			t.Fatal(err)
		}
		c.Markdown, c.Screenshot.Picture = markdown, p
		return c
	}
	w := watching(t, both(open, "# Shop\n\nOpen"))
	w.held.Screenshot.Picture, _ = picture.Read(open.content(t).Screenshot.PNG)
	w.tells(w.check(time.Hour, both(open.with(func(s *window) { s.price = "$35" }), "# Shop\n\nClosed")),
		strings.Replace(priceChanged, "The page", "The page", 1)+"\n\nShop\n- Open\n+ Closed")
	if w.held.Markdown != "# Shop\n\nClosed" || w.held.Screenshot.Digest == open.content(t).Screenshot.Digest {
		t.Errorf("held: %+v", w.held.Content)
	}
	r := Held{Content: both(open, "a")}.Remade(Content{Markdown: "b"})
	if r.Screenshot == nil || r.Markdown != "b" {
		t.Error("what a page looked like is not made of its response")
	}
}
