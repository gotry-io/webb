package picture

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"testing"
)

// A page is one that is drawn for a test: text is black marks that depend on what it says,
// so that lines are told apart as those of a real one.
type page struct{ *image.RGBA }

func blank(width, height int) page {
	p := page{image.NewRGBA(image.Rect(0, 0, width, height))}
	p.fill(p.Bounds(), color.RGBA{255, 255, 255, 255})
	return p
}

func (p page) fill(at image.Rectangle, with color.Color) {
	draw.Draw(p, at, image.NewUniform(with), image.Point{}, draw.Src)
}

func random(of string) *rand.Rand {
	h := fnv.New64()
	h.Write([]byte(of))
	return rand.New(rand.NewPCG(h.Sum64(), 1))
}

// text writes characters 8 pixels wide and 10 high, of strokes 2 pixels wide.
func (p page) text(x, y int, says string) { p.ink(x, y, says, color.RGBA{30, 30, 30, 255}) }

func (p page) ink(x, y int, says string, with color.RGBA) {
	for _, r := range says {
		if r != ' ' {
			glyph := random(string(r))
			for at := range 15 {
				if glyph.IntN(2) == 0 {
					dx, dy := at%3*2, at/3*2
					p.fill(image.Rect(x+dx, y+dy, x+dx+2, y+dy+2), with)
				}
			}
		}
		x += 8
	}
}

// lines writes a paragraph of 20 pixels a line.
func (p page) lines(x, y, count, chars int, of string) {
	from := random(of)
	for i := range count {
		says := make([]byte, chars)
		for c := range says {
			says[c] = "abcdefghijklmnopqrstuvwxyz    "[from.IntN(30)]
		}
		p.text(x, y+i*20, string(says))
	}
}

// photo is one with fine detail.
func (p page) photo(at image.Rectangle, of string) {
	from := random(of)
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for x := at.Min.X; x < at.Max.X; x++ {
			n := uint8(60 + (x*7+(y-at.Min.Y)*3+int(from.Uint64()%40))%120)
			p.Set(x, y, color.RGBA{n, n / 2, 200 - n, 255})
		}
	}
}

func (p page) png(t testing.TB) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, p); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (p page) read(t testing.TB) *Picture {
	t.Helper()
	out, err := Read(p.png(t))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// shop is a page with a column of text, a price in it and a sidebar.
type shop struct {
	above   int // pixels that something above the column takes
	inside  int // and something in the middle of the column
	price   string
	button  color.RGBA
	photo   string
	sidebar string
	bar     int // the width of a chart's bar
	room    int // more empty room before the footer
}

var usual = shop{price: "$19.99", button: color.RGBA{20, 90, 200, 255}, photo: "cat", sidebar: "The news", bar: 100}

func (s shop) draw() page {
	p := blank(800, 900+s.above+s.inside+s.room)
	if s.above > 0 {
		p.fill(image.Rect(0, 0, 800, s.above), color.RGBA{250, 220, 120, 255})
		p.text(40, s.above/2-5, "Sale until Friday")
	}
	y := s.above
	p.lines(40, y+20, 5, 50, "intro")
	p.lines(600, y+20, 20, 18, "sidebar")
	p.text(600, y+460, s.sidebar)
	p.photo(image.Rect(40, y+140, 240, y+260), s.photo)
	p.text(260, y+150, "A thing of use")
	p.text(260, y+180, s.price)
	p.fill(image.Rect(260, y+210, 380, y+240), s.button)
	p.fill(image.Rect(40, y+280, 40+s.bar, y+296), color.RGBA{0, 150, 60, 255})
	if s.inside > 0 {
		p.lines(40, y+320, s.inside/20, 50, "inside")
	}
	y += s.inside
	p.lines(40, y+320, 20, 50, "story")
	y += s.room
	p.lines(40, y+800, 3, 60, "footer")
	return p
}

func rect(x0, y0, x1, y1 int) image.Rectangle { return image.Rect(x0, y0, x1, y1) }

func TestCompare(t *testing.T) {
	with := func(change func(*shop)) shop {
		s := usual
		change(&s)
		return s
	}
	tests := map[string]struct {
		was, is shop
		want    []Area // each within so many pixels
	}{
		"nothing": {usual, usual, nil},
		"a price": {usual, with(func(s *shop) { s.price = "$17.99" }), []Area{
			{rect(276, 180, 282, 190), rect(276, 180, 282, 190)}}},
		"a color": {usual, with(func(s *shop) { s.button = color.RGBA{20, 90, 170, 255} }), []Area{
			{rect(260, 210, 380, 240), rect(260, 210, 380, 240)}}},
		"a photo": {usual, with(func(s *shop) { s.photo = "dog" }), []Area{
			{rect(40, 140, 240, 260), rect(40, 140, 240, 260)}}},
		"a banner at the top": {usual, with(func(s *shop) { s.above = 60 }), []Area{
			{rect(0, 0, 800, 0), rect(0, 0, 800, 60)}}},
		"a banner that goes": {with(func(s *shop) { s.above = 60 }), usual, []Area{
			{rect(0, 0, 800, 60), rect(0, 0, 800, 0)}}},
		"a banner and a price below it": {usual, with(func(s *shop) { s.above, s.price = 60, "$17.99" }), []Area{
			{rect(0, 0, 800, 0), rect(0, 0, 800, 60)},
			{rect(276, 180, 282, 190), rect(276, 240, 282, 250)}}},
		"a paragraph beside a sidebar that stays": {usual, with(func(s *shop) { s.inside = 100 }), []Area{
			{rect(32, 320, 440, 320), rect(32, 320, 440, 420)}}},
		"a line of a sidebar beside a paragraph that is new": {usual, with(func(s *shop) { s.inside, s.sidebar = 100, "Sport news" }), []Area{
			{rect(32, 320, 440, 320), rect(32, 320, 440, 420)},
			{rect(600, 460, 680, 470), rect(600, 460, 680, 470)}}},
		"a bar that grows": {usual, with(func(s *shop) { s.bar = 180 }), []Area{
			{rect(140, 280, 220, 296), rect(140, 280, 220, 296)}}},
		"more room": {usual, with(func(s *shop) { s.room = 77 }), nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := Compare(test.was.draw().read(t), test.is.draw().read(t)).Areas()
			ok := len(got) == len(test.want)
			for i := range min(len(got), len(test.want)) {
				ok = ok && close(got[i].Before, test.want[i].Before) && close(got[i].After, test.want[i].After)
			}
			if !ok {
				t.Errorf("got %v, want about %v", got, test.want)
			}
		})
	}
}

// close allows for what looks the same by chance at an edge.
func close(a, b image.Rectangle) bool {
	near := func(m, n int) bool { return m-n <= 20 && n-m <= 20 }
	return near(a.Min.X, b.Min.X) && near(a.Max.X, b.Max.X) && near(a.Min.Y, b.Min.Y) && near(a.Max.Y, b.Max.Y) &&
		(a.Dy() == 0) == (b.Dy() == 0)
}

// The names in a table's first column say which row is new, and not a column of ticks.
func TestTable(t *testing.T) {
	draw := func(names ...string) page {
		p := blank(640, 40+len(names)*30)
		for i, name := range names {
			p.text(20, 20+i*30, name)
			for x := 200; x < 600; x += 100 {
				p.fill(image.Rect(x, 22+i*30, x+10, 32+i*30), color.RGBA{0, 150, 60, 255})
			}
		}
		return p
	}
	was, is := draw("Import", "Export", "Search", "Sharing", "Backup"), draw("Import", "Export", "Audit log", "Search", "Sharing", "Backup")
	got := Compare(was.read(t), is.read(t)).Areas()
	if len(got) != 1 || !close(got[0].Before, rect(16, 80, 512, 80)) || !close(got[0].After, rect(16, 80, 512, 110)) {
		t.Errorf("got %v", got)
	}
}

// Signs of any height, in rows with much room and a thin line between them, change where they
// stand. That the room below one is less now does not move the line, or the next sign.
func TestSigns(t *testing.T) {
	sign := func(x, y int) image.Rectangle {
		return image.Rect(0, 0, 128, 80).Add(image.Pt(x/160*160+16, y/120*120+60))
	}
	wall := func(of string, above int) *Picture {
		p := blank(640, above+620)
		p.fill(image.Rect(0, 0, 640, above), color.RGBA{250, 220, 120, 255})
		for y := 0; y < 600; y += 120 {
			p.fill(image.Rect(0, above+y+20, 640, above+y+21), color.RGBA{225, 225, 225, 255})
			for x := 0; x < 640; x += 160 {
				from, at := random(fmt.Sprint(of, x, y)), sign(x, y).Add(image.Pt(0, above))
				for x := at.Min.X; x < at.Max.X; x += 16 {
					room := from.IntN(32)
					for y := at.Min.Y + room; y < at.Max.Y-room; y += 2 {
						p.fill(image.Rect(x, y, x+from.IntN(17), y+2), color.Black)
					}
				}
			}
		}
		return p.read(t)
	}
	was := wall("one", 0)
	for n := range 40 {
		above := n % 2 * 50
		for _, a := range Compare(was, wall(fmt.Sprint(n), above)).Spots() {
			after := a.After.Sub(image.Pt(0, above))
			if at := sign(after.Min.X, after.Min.Y); after.Max.Y > 0 && !(a.Before.In(at) && after.In(at)) {
				t.Errorf("%d: %v is no sign", n, a)
			}
		}
	}
}

func TestSeemsTheSame(t *testing.T) {
	was := usual.draw()
	t.Run("a photo that was encoded again", func(t *testing.T) {
		is, from := usual.draw(), random("noise")
		for y := 140; y < 260; y++ {
			for x := 40; x < 240; x++ {
				c := is.RGBAAt(x, y)
				by := uint8(from.IntN(14))
				is.Set(x, y, color.RGBA{c.R + by, c.G + by, c.B + by, 255})
			}
		}
		if got := Compare(was.read(t), is.read(t)).Areas(); got != nil {
			t.Errorf("got %v", got)
		}
	})
	t.Run("a line half a pixel further", func(t *testing.T) {
		was, is := usual.draw(), usual.draw()
		was.fill(image.Rect(40, 310, 440, 311), color.RGBA{100, 100, 100, 255})
		is.fill(image.Rect(40, 310, 440, 311), color.RGBA{177, 177, 177, 255})
		is.fill(image.Rect(40, 311, 440, 312), color.RGBA{177, 177, 177, 255})
		if got := Compare(was.read(t), is.read(t)).Areas(); got != nil {
			t.Errorf("got %v", got)
		}
	})
	t.Run("a single pixel", func(t *testing.T) {
		was, is := usual.draw(), usual.draw()
		is.fill(image.Rect(300, 310, 301, 311), color.RGBA{30, 30, 30, 255})
		if got := Compare(was.read(t), is.read(t)).Areas(); got != nil {
			t.Errorf("got %v", got)
		}
		is.fill(image.Rect(302, 310, 303, 311), color.RGBA{30, 30, 30, 255}) // another one near it
		if got := Compare(was.read(t), is.read(t)).Areas(); len(got) != 1 || got[0].After != image.Rect(300, 310, 303, 311) {
			t.Errorf("got %v", got)
		}
	})
}

// Whatever two pictures show, all that differs is found, the same either way, and undone.
func TestAnyTwo(t *testing.T) {
	for n := range 100 {
		from := random(fmt.Sprint(n))
		draw := func() page {
			p := blank(96, 100+from.IntN(3)*from.IntN(60))
			for range from.IntN(12) {
				at := image.Pt(from.IntN(96), from.IntN(p.Rect.Dy()))
				shade := uint8(from.IntN(4) * 60)
				p.fill(image.Rectangle{at, at.Add(image.Pt(4+from.IntN(60), 4+from.IntN(30)))}, color.RGBA{shade, shade, shade, 255})
			}
			return p
		}
		was, is := draw(), draw()
		a, b := was.read(t), is.read(t)
		c := Compare(a, b)
		if was.Rect == is.Rect && c.None() != bytes.Equal(was.Pix, is.Pix) {
			t.Fatalf("%d: %v differ", n, c.Areas())
		}
		moved := c.Moved()
		data, left := c.Undone(c.Take(nil, nil))
		undone, err := Read(data)
		if err != nil {
			t.Fatal(err)
		}
		if left != nil && moved == 0 || left == nil && was.Rect == is.Rect && !Compare(a, undone).None() {
			t.Fatalf("%d: of %d that moved, %v are left, and %v", n, moved, left, Compare(a, undone).Areas())
		}
	}
}

// The pixels are those of "5" and "6" in print 9 pixels high, as Chromium draws them.
func TestSmallPrint(t *testing.T) {
	digit := func(rows [8][5]uint8) page {
		p := blank(400, 200)
		p.fill(p.Bounds(), color.RGBA{246, 246, 246, 255})
		p.lines(20, 20, 7, 40, "a story")
		for y, row := range rows {
			for x, n := range row {
				p.Set(145+x, 160+y, color.RGBA{n, n, n, 255})
			}
		}
		return p
	}
	five := digit([8][5]uint8{{246, 192, 133, 133, 133}, {246, 185, 162, 244, 244}, {246, 185, 147, 200, 226}, {246, 205, 161, 160, 132},
		{246, 246, 246, 246, 201}, {246, 222, 246, 246, 181}, {246, 160, 132, 138, 135}, {246, 246, 237, 231, 246}})
	six := digit([8][5]uint8{{246, 246, 187, 135, 131}, {246, 197, 136, 214, 246}, {246, 144, 164, 185, 199}, {246, 134, 152, 180, 141},
		{246, 135, 224, 246, 226}, {246, 152, 184, 246, 199}, {246, 224, 135, 140, 140}, {246, 246, 245, 232, 246}})
	if got := Compare(five.read(t), six.read(t)).Areas(); len(got) != 1 || !close(got[0].After, rect(145, 160, 150, 168)) {
		t.Errorf("got %v", got)
	}
}

// Text and small things that only change their color.
func TestColors(t *testing.T) {
	colors := func(link, gray, light color.RGBA) page {
		p := blank(640, 200)
		p.lines(20, 20, 7, 40, "a story")
		p.ink(400, 40, "a link to follow", link)
		p.ink(400, 80, "Payment is due", gray)
		p.fill(rect(400, 120, 410, 130), light)
		return p
	}
	was := [3]color.RGBA{{0, 0, 238, 255}, {119, 119, 119, 255}, {30, 160, 80, 255}}
	for name, test := range map[string]struct {
		which int
		to    color.RGBA
		want  image.Rectangle
	}{
		"a link that was visited": {0, color.RGBA{85, 26, 139, 255}, rect(400, 40, 526, 50)},
		"a gray that is darker":   {1, color.RGBA{60, 60, 60, 255}, rect(400, 80, 510, 90)},
		"a light":                 {2, color.RGBA{130, 130, 40, 255}, rect(400, 120, 410, 130)},
	} {
		is := was
		is[test.which] = test.to
		got := Compare(colors(was[0], was[1], was[2]).read(t), colors(is[0], is[1], is[2]).read(t)).Areas()
		if len(got) != 1 || !got[0].After.In(test.want.Inset(-1)) || !test.want.In(got[0].After.Inset(-2)) {
			t.Errorf("%s: %v, want %v", name, got, test.want)
		}
	}
}

func TestTakeAndUndo(t *testing.T) {
	changed := usual
	changed.price, changed.photo, changed.above = "$17.99", "dog", 60
	was, is := usual.draw().read(t), changed.draw().read(t)
	c := Compare(was, is)
	if part := c.TakeWithin(Area{rect(270, 170, 290, 200), rect(270, 230, 290, 260)}); len(part.Areas()) != 1 || c.None() {
		t.Errorf("the price: %v", part.Areas())
	} else {
		c.Give(part)
	}
	photo := c.Take([]image.Rectangle{rect(40, 140, 240, 250)}, nil)
	if got := photo.Areas(); len(got) != 1 || !close(got[0].After, rect(40, 200, 240, 320)) {
		t.Fatalf("taken out: %v", got)
	}
	if got := c.Areas(); len(got) != 2 {
		t.Fatalf("left: %v", got)
	}
	data, left := photo.Undone(c)
	if left != nil {
		t.Errorf("could not undo %v", left)
	}
	without, err := Read(data)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprint(Compare(was, without).Areas()), fmt.Sprint(c.Areas()); got != want {
		t.Errorf("without the photo %v differ, want %v", got, want)
	}

	photo.Give(c)
	nothing := c.Take([]image.Rectangle{}, nil)
	if got := len(photo.Areas()); got != 2 { // the price stands beside the photo
		t.Errorf("%d areas together", got)
	}
	if got := photo.Moved(); got == 0 {
		t.Error("a banner can be undone in place")
	}
	if _, left := photo.Undone(nothing); len(left) != 1 || left[0].Before.Dy() != 0 {
		t.Errorf("left after undoing all: %v", left)
	}
	// What a page has beside the picture follows its edge.
	for _, r := range []image.Rectangle{rect(260, 180, 300, 190), rect(0, 700, 800, 720), rect(-40, 700, 60, 720), rect(-90, 700, -40, 720), rect(900, 700, 950, 720)} {
		to := c.To(r)
		if to != r.Add(image.Pt(0, 60)) || c.Back(to) != r {
			t.Errorf("%v is at %v and back at %v", r, to, c.Back(to))
		}
	}
}

// A good part of a thing takes the rest with it, and a small one does not. What stands 20
// pixels below is another one.
func TestTakeAThing(t *testing.T) {
	was, is := blank(800, 600), blank(800, 600)
	is.fill(rect(96, 96, 256, 128), color.Black)
	is.fill(rect(96, 148, 256, 158), color.Black)
	for width, from := range map[int]int{32: 96, 64: 148} {
		c := Compare(was.read(t), is.read(t))
		part := c.Take(nil, []image.Rectangle{rect(0, 96, 96+width-8, 128)})
		left := c.Areas()
		if len(left) != 1 || left[0].After.Min.Y != from || part.None() {
			t.Errorf("%d pixels of it: took %v and left %v", width, part.Areas(), left)
		}
	}
}

func TestDigestAndBlank(t *testing.T) {
	moved := usual
	moved.above = 60
	a, b := usual.draw().read(t), moved.draw().read(t)
	if a.Digest(rect(40, 140, 240, 260)) != b.Digest(rect(40, 200, 240, 320)) {
		t.Error("the same photo has two digests")
	}
	if a.Digest(rect(40, 140, 240, 260)) == a.Digest(rect(41, 140, 241, 260)) {
		t.Error("two places have one digest")
	}
	if a.Blank() || !blank(100, 100).read(t).Blank() {
		t.Error("what is blank is not known")
	}
}

func TestRead(t *testing.T) {
	want := usual.draw()
	want.Set(799, 5, color.RGBA{1, 2, 3, 255})
	data := want.png(t)
	got, err := Read(data)
	if err != nil {
		t.Fatal(err)
	}
	for y := range want.Bounds().Dy() {
		for x := range want.Bounds().Dx() {
			if w := want.RGBAAt(x, y); !bytes.Equal(got.at(x, y), []byte{w.R, w.G, w.B, w.A}) {
				t.Fatalf("%d,%d is %v, want %v", x, y, got.at(x, y), w)
			}
		}
	}
	for name, data := range map[string][]byte{
		"nothing":      nil,
		"no PNG":       []byte("<html>"),
		"cut short":    data[:len(data)/2],
		"only a start": data[:20],
		"gray": func() []byte {
			var out bytes.Buffer
			png.Encode(&out, image.NewGray(image.Rect(0, 0, 10, 10)))
			return out.Bytes()
		}(),
	} {
		if _, err := Read(data); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}

// A photograph with grain in it has little that comes twice, and is still smaller packed.
func TestStacked(t *testing.T) {
	grain := blank(400, 300)
	from := random("grain")
	for i := range grain.Pix {
		if i%4 < 3 {
			grain.Pix[i] = byte(120 + from.IntN(16))
		}
	}
	got, err := Stacked(t.Context(), [][]byte{grain.png(t), blank(400, 100).png(t)})
	if err != nil || len(got) > 400*300*3*2/3 {
		t.Fatalf("%d bytes, %v", len(got), err)
	}
	if p, err := Read(got); err != nil || p.Height != 400 || !bytes.Equal(p.at(7, 299), grain.Pix[grain.PixOffset(7, 299):][:4]) || !bytes.Equal(p.at(7, 300), white) {
		t.Errorf("%+v, %v", p, err)
	}
	for name, parts := range map[string][][]byte{"none": nil, "of two widths": {blank(400, 1).png(t), blank(401, 1).png(t)}} {
		if _, err := Stacked(t.Context(), parts); err == nil {
			t.Errorf("parts %s were stacked", name)
		}
	}
	for looks := range 5 { // before it is read, and while it is written
		if _, err := Stacked(&hurried{t.Context(), looks}, [][]byte{grain.png(t)}); err != context.DeadlineExceeded {
			t.Errorf("after %d looks at the time: %v", looks, err)
		}
	}
}

// hurried is a context that ends once it was looked at so many times.
type hurried struct {
	context.Context
	looks int
}

func (h *hurried) Err() error {
	if h.looks--; h.looks < 0 {
		return context.DeadlineExceeded
	}
	return nil
}

// A person sees both, one below the other, where they differ and with some of the page
// around it.
func TestShow(t *testing.T) {
	show := func(was, is shop) (Shown, *Picture) {
		a, b := was.draw().read(t), is.draw().read(t)
		out := Show(a, b, Compare(a, b).Areas())
		if out.Type != "image/png" {
			t.Fatalf("it is %s", out.Type)
		}
		p, err := Read(out.Data)
		if err != nil {
			t.Fatal(err)
		}
		return out, p
	}
	has := func(p *Picture, ink color.RGBA, from, to int) (rows int) {
		for y := from; y < min(to, p.Height); y++ {
			if bytes.Contains(p.row(y), bytes.Repeat([]byte{ink.R, ink.G, ink.B, 255}, 12)) {
				rows++
			}
		}
		return rows
	}
	dearer := usual
	dearer.price = "$17.99"
	out, p := show(usual, dearer)
	if half := p.Height / 2; out.Areas != 1 || p.Width != ofTwo.leastAcross || p.Height < 240 || p.Height > 2*(40+10+2*ofTwo.margin) || has(p, inks[0], 0, half) == 0 || has(p, inks[1], half, p.Height) == 0 {
		t.Errorf("a price: %d of the areas, %d by %d", out.Areas, p.Width, p.Height)
	}
	dearer.above = 60
	out, p = show(usual, dearer)
	if out.Areas != 2 || p.Width != 800 {
		t.Errorf("a banner and a price: %d of the areas, %d by %d", out.Areas, p.Width, p.Height)
	}
	// Places far from each other are shown apart, and the first ones only.
	a, b := blank(800, 4000), blank(800, 4000)
	for y := 100; y < 4000; y += 800 {
		b.text(40, y, "new")
	}
	was, is := a.read(t), b.read(t)
	if out := Show(was, is, Compare(was, is).Areas()); out.Areas != mostPlaces {
		t.Errorf("%d of 5 areas are shown", out.Areas)
	}
	// The words above an element that is narrower have their room.
	a, b = blank(20, 20), blank(20, 20)
	b.fill(b.Rect, color.RGBA{0, 200, 0, 255})
	if out := Show(a.read(t), b.read(t), []Area{{a.Rect, b.Rect}}); !bytes.Equal(out.Data[16:20], []byte{0, 0, byte(ofTwo.leastAcross >> 8), byte(ofTwo.leastAcross)}) {
		t.Errorf("a light is %x wide", out.Data[16:20])
	}
	// A photo that fills the page is no PNG for a message.
	a, b = blank(1280, 1000), blank(1280, 1000)
	a.photo(a.Rect, "cat")
	b.photo(b.Rect, "dog")
	if out := Show(a.read(t), b.read(t), []Area{{a.Rect, b.Rect}}); out.Type != "image/jpeg" || !bytes.HasPrefix(out.Data, []byte("\xff\xd8")) {
		t.Errorf("a photo is %d bytes of %s", len(out.Data), out.Type)
	}
}

// Of a page of which there is one picture, a person sees the places that are named, with more
// of the page around them, and a line where something went.
func TestShowOne(t *testing.T) {
	p := blank(1280, 4000)
	p.text(700, 1000, "new")
	page := p.read(t)
	show := func(places ...image.Rectangle) *Picture {
		var areas []Area
		for _, at := range places {
			areas = append(areas, Area{at, at})
		}
		out, err := Read(Show(nil, page, areas).Data)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	came, went := image.Rect(700, 1000, 740, 1020), image.Rect(100, 3000, 400, 3000)
	one := show(came)
	if one.Width != ofOne.leastAcross || one.Height != 40+20+2*ofOne.margin {
		t.Errorf("a place is shown in %d by %d", one.Width, one.Height)
	}
	marks := func(p *Picture) (rows int) {
		for y := range p.Height {
			if bytes.Contains(p.row(y), bytes.Repeat([]byte{inks[1].R, inks[1].G, inks[1].B, 255}, 12)) {
				rows++
			}
			if bytes.Contains(p.row(y), []byte{inks[0].R, inks[0].G, inks[0].B, 255}) {
				t.Fatalf("row %d has the mark of a picture before", y)
			}
		}
		return rows
	}
	bar := marks(one)
	if two := show(came, went); two.Height != 2*(40+2*ofOne.margin)+20 || marks(two) <= bar {
		t.Errorf("with one that is gone: %d by %d, the marks in %d rows and before in %d", two.Width, two.Height, marks(two), bar)
	}
}

// A page as tall as one can be: 20,000 rows, in which something came in at the top.
func BenchmarkTallPage(b *testing.B) {
	draw := func(above int, of string) []byte {
		p := blank(1280, 20_000)
		p.fill(image.Rect(0, 0, 1280, above), color.RGBA{250, 220, 120, 255})
		for y := above + 20; y < 19_000; y += 400 {
			p.lines(40, y, 9, 90, fmt.Sprint(of, y-above))
			p.photo(image.Rect(900, y, 1200, y+200), fmt.Sprint(y-above))
		}
		return p.png(b)
	}
	before, after, other := draw(0, "a"), draw(50, "a"), draw(0, "b")
	compare := func(b *testing.B, one, two []byte) {
		b.ReportAllocs()
		for b.Loop() {
			p, err := Read(one)
			if err != nil {
				b.Fatal(err)
			}
			q, err := Read(two)
			if err != nil {
				b.Fatal(err)
			}
			Compare(p, q).Areas()
		}
	}
	b.Run("the same", func(b *testing.B) { compare(b, before, before) })
	b.Run("a banner", func(b *testing.B) { compare(b, before, after) })
	b.Run("another text", func(b *testing.B) { compare(b, before, other) })
}
