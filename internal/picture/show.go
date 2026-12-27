package picture

import (
	"bytes"
	_ "embed"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// What a person is shown fits a telephone: few places, one below the other, and each cut to
// what is around it.
const (
	mostPlaces = 3
	mostRows   = 800 // of a place, before or after
	mostAcross = 1920
	apartRows  = 120 // between areas that are shown as one place
	heavy      = 1_000_000
)

// A cut says how much of a page is shown around a place: more where nothing but that says
// which part of the page it is.
type cut struct {
	leastAcross int
	margin      int // around an area
}

var (
	ofTwo = cut{480, 40}
	ofOne = cut{640, 120}
)

// labels holds the words "Before" and "After" in white on black, 40 rows each.
//
//go:embed labels.png
var labels []byte

var (
	dark  = color.RGBA{32, 33, 36, 255}
	light = color.RGBA{255, 255, 255, 255}
	inks  = [2]color.RGBA{{194, 24, 91, 255}, {0, 95, 204, 255}} // before and after
)

// A Shown picture is one for a person, with how many of the areas are in it, the first ones.
type Shown struct {
	Data  []byte
	Type  string // "image/png" or "image/jpeg"
	Areas int
}

// Show draws what a page looked like before above what it looks like after, where it
// differs. Words say which is which and lines run around what differs, so that no color
// has to be told from another. Without before, which is nil then, the areas are places in
// after, and those where something went have no height.
func Show(before, after *Picture, areas []Area) Shown {
	pictures, c := []*Picture{before, after}, ofTwo
	if before == nil {
		pictures, c = []*Picture{nil, after}, ofOne
	}
	var places [][]Area
	shown := 0
	for _, a := range areas {
		if n := len(places); n > 0 && c.fits(places[n-1], a) {
			places[n-1] = append(places[n-1], a)
		} else if n == mostPlaces {
			break
		} else {
			places = append(places, []Area{a})
		}
		shown++
	}
	across, widest := c.leastAcross, c.leastAcross
	for _, areas := range places {
		all := allOf(areas)
		across = max(across, both(all.Before, all.After).Dx()+2*c.margin)
	}
	for _, p := range pictures {
		if p != nil {
			widest = max(widest, p.Width)
		}
	}
	across = min(across, widest, mostAcross)
	var panels []panel
	down := 0
	for _, areas := range places {
		for i, p := range pictures {
			if p == nil {
				continue
			}
			at := c.view(p, areas, i, across)
			panels = append(panels, panel{p, i, at, areas})
			down += at.Dy()
		}
	}
	scale := 1
	if across > 900 {
		scale = 2 // since it is made smaller on a telephone
	}
	bar := 40 * scale
	out := image.NewRGBA(image.Rect(0, 0, across, down+len(panels)*bar))
	y := 0
	for _, p := range panels {
		p.draw(out, y, bar, scale)
		y += bar + p.at.Dy()
	}
	small := &upTo{left: heavy}
	if (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(small, out) == nil {
		return Shown{small.Bytes(), "image/png", shown}
	}
	var data bytes.Buffer
	_ = jpeg.Encode(&data, out, &jpeg.Options{Quality: 80}) // a buffer takes everything
	return Shown{data.Bytes(), "image/jpeg", shown}
}

// upTo takes so many bytes and no more.
type upTo struct {
	bytes.Buffer
	left int
}

func (u *upTo) Write(data []byte) (int, error) {
	if u.left -= len(data); u.left < 0 {
		return 0, errors.New("that is too much")
	}
	return u.Buffer.Write(data)
}

func allOf(areas []Area) Area {
	all := areas[0]
	for _, a := range areas[1:] {
		all = all.with(a)
	}
	return all
}

func (c cut) fits(place []Area, a Area) bool {
	so := allOf(place)
	all := so.with(a)
	return a.After.Min.Y-so.After.Max.Y <= apartRows && max(all.Before.Dy(), all.After.Dy()) <= mostRows-2*c.margin
}

// view is the part of one of the pictures that shows a place, with the place in the middle.
func (c cut) view(p *Picture, areas []Area, which, across int) image.Rectangle {
	all := allOf(areas)
	of := all.Before
	if which == 1 {
		of = all.After
	}
	at := both(all.Before, all.After)
	from := max(0, min((at.Min.X+at.Max.X-across)/2, p.Width-across))
	top := max(0, of.Min.Y-c.margin)
	return image.Rect(from, top, from+across, min(p.Height, of.Max.Y+c.margin, top+mostRows))
}

// A panel is a part of one of the two pictures.
type panel struct {
	of    *Picture
	which int
	at    image.Rectangle
	areas []Area
}

func (p panel) draw(out *image.RGBA, y, bar, scale int) {
	draw.Draw(out, image.Rect(0, y, out.Rect.Max.X, y+bar), image.NewUniform(dark), image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(0, y, 8*scale, y+bar), image.NewUniform(inks[p.which]), image.Point{}, draw.Src)
	words, _ := png.Decode(bytes.NewReader(labels))
	for dy := range bar {
		for dx := range words.Bounds().Dx() * scale {
			if lit, _, _, _ := words.At(dx/scale, p.which*40+dy/scale).RGBA(); lit > 0 {
				n := func(low uint8) uint8 { return low + uint8(uint32(255-low)*(lit>>8)/255) }
				out.SetRGBA(8*scale+dx, y+dy, color.RGBA{n(dark.R), n(dark.G), n(dark.B), 255})
			}
		}
	}
	y += bar
	to := image.Pt(-p.at.Min.X, y-p.at.Min.Y)
	for row := p.at.Min.Y; row < p.at.Max.Y; row++ {
		for x := p.at.Min.X; x < p.at.Max.X; x++ {
			copy(out.Pix[out.PixOffset(x+to.X, row+to.Y):], p.of.at(x, row))
		}
	}
	within := out.SubImage(image.Rect(0, y, p.at.Dx(), y+p.at.Dy())).(*image.RGBA)
	for _, a := range p.areas {
		of := a.Before
		if p.which == 1 {
			of = a.After
		}
		if of.Dy() == 0 {
			seam(within, of.Add(to), inks[p.which], scale)
		} else {
			outline(within, p.of.whole(of, p.at).Add(to), inks[p.which], scale)
		}
	}
}

// whole is a place with the rest of the words it cuts through: up to where there is
// nothing for some pixels, in what is shown of it.
func (p *Picture) whole(of, shown image.Rectangle) image.Rectangle {
	const gap, far = 4, 48
	grow := func(from, by, end int, empty func(at int) bool) int {
		free := 0
		for at := from; at != from+by*far && at >= 0 && at < end; at += by {
			if !empty(at) {
				free = 0
			} else if free++; free == gap {
				return at - by*(gap-1)
			}
		}
		return from
	}
	column := func(x int) bool {
		from, to := max(of.Min.Y, shown.Min.Y), min(of.Max.Y, shown.Max.Y)
		for y := from; y < to; y++ {
			if !bytes.Equal(p.at(x, y), p.at(x, from)) {
				return false
			}
		}
		return true
	}
	of.Min.X, of.Max.X = grow(of.Min.X-1, -1, p.Width, column)+1, grow(of.Max.X, 1, p.Width, column)
	row := func(y int) bool {
		for x := of.Min.X; x < of.Max.X; x++ {
			if !bytes.Equal(p.at(x, y), p.at(of.Min.X, y)) {
				return false
			}
		}
		return true
	}
	of.Min.Y, of.Max.Y = grow(of.Min.Y-1, -1, p.Height, row)+1, grow(of.Max.Y, 1, p.Height, row)
	return of
}

// outline draws a line around a place, between two white ones, so that it is seen on any
// background.
func outline(out *image.RGBA, of image.Rectangle, ink color.RGBA, scale int) {
	ring := func(from, to int, with color.RGBA) {
		in, around := of.Inset(-from).Intersect(out.Rect.Inset(to-from)), of.Inset(-to).Intersect(out.Rect)
		for _, side := range []image.Rectangle{
			{around.Min, image.Pt(around.Max.X, in.Min.Y)}, {image.Pt(around.Min.X, in.Max.Y), around.Max},
			{around.Min, image.Pt(in.Min.X, around.Max.Y)}, {image.Pt(in.Max.X, around.Min.Y), around.Max},
		} {
			draw.Draw(out, side, image.NewUniform(with), image.Point{}, draw.Src)
		}
	}
	ring(3, 3+5*scale, light)
	ring(3+scale, 3+4*scale, ink)
}

// seam draws a line with an arrowhead at each end where there is nothing, and something in
// the other picture.
func seam(out *image.RGBA, of image.Rectangle, ink color.RGBA, scale int) {
	y := min(max(of.Min.Y, out.Rect.Min.Y+2*scale), out.Rect.Max.Y-2*scale)
	from, to := max(of.Min.X, out.Rect.Min.X), min(of.Max.X, out.Rect.Max.X)
	line := func(half int, with color.RGBA) {
		draw.Draw(out, image.Rect(from, y-half, to, y+half), image.NewUniform(with), image.Point{}, draw.Src)
		for d := range 10*scale + half {
			tall := 10*scale + half - d
			draw.Draw(out, image.Rect(from+d, y-tall, from+d+1, y+tall), image.NewUniform(with), image.Point{}, draw.Src)
			draw.Draw(out, image.Rect(to-d-1, y-tall, to-d, y+tall), image.NewUniform(with), image.Point{}, draw.Src)
		}
	}
	line(2*scale, light)
	line(scale, ink)
}
