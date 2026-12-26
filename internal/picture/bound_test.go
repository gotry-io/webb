//go:build !race

package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"
)

// drawn is a picture of any size, by the color of each pixel.
func drawn(t testing.TB, width, height int, of func(x, y int) [3]byte) *Picture {
	t.Helper()
	row := make([]byte, width*depth)
	p, err := Read(written(width, height, func(y int) []byte {
		for x := range width {
			c := of(x, y)
			copy(row[x*depth:], []byte{c[0], c[1], c[2], 255})
		}
		return row
	}))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func noise(seed uint64) func(x, y int) [3]byte {
	r := rand.New(rand.NewPCG(seed, 1))
	return func(int, int) [3]byte { return [3]byte{byte(r.Uint32()), byte(r.Uint32()), byte(r.Uint32())} }
}

// covers says whether each of some places is within one of others.
func covers(all, some []Area) bool {
	for _, a := range some {
		in := false
		for _, b := range all {
			in = in || b.with(a) == b
		}
		if !in {
			return false
		}
	}
	return true
}

// When there is too much to look at, more looks different than does, and never less.
func TestTheEffortIsBounded(t *testing.T) {
	photo := func(seed uint64) *Picture {
		noise := noise(seed)
		return drawn(t, 512, 200, func(x, y int) [3]byte {
			n := noise(x, y)
			for i := range n {
				n[i] = 120 + n[i]%16 // one photograph, packed in two ways
			}
			if seed == 2 && y >= 180 && x < 20 {
				return [3]byte{}
			}
			return n
		})
	}
	a, b := photo(1), photo(2)
	exact, most := compared(a, b, effort), 1<<20
	bounded := compared(a, b, most)
	if got := exact.Areas(); len(got) != 1 || !close(got[0].After, rect(0, 180, 20, 200)) {
		t.Errorf("looking closely took %d and shows %v", effort-exact.left, got)
	}
	if used := most - bounded.left; used < most || used > most+1<<18 {
		t.Errorf("it took %d of %d", used, most)
	}
	if got := bounded.Areas(); !covers(got, exact.Areas()) || !covers(got, []Area{{rect(480, 0, 512, 200), rect(480, 0, 512, 200)}}) {
		t.Errorf("%v look different", got)
	}
}

// However many places differ, there are so many that are told apart, and none is lost.
func TestPlacesAreBounded(t *testing.T) {
	dot := func(x, y int) image.Rectangle { return rect(x*16, y*16, x*16+4, y*16+4) }
	dots := func(there bool) *Picture {
		return drawn(t, 1280, 2100, func(x, y int) [3]byte {
			if there && x%16 < 4 && y%16 < 4 {
				return [3]byte{}
			}
			return [3]byte{255, 255, 255}
		})
	}
	white, black := dots(false), dots(true)
	c := Compare(white, black)
	if n := len(c.cells); n > mostCells || n < mostCells/8 {
		t.Errorf("%d places are told apart", n)
	}
	for _, at := range []image.Rectangle{dot(0, 0), dot(79, 0), dot(17, 51), dot(79, 130)} {
		if !covers(c.Spots(), []Area{{at, at}}) {
			t.Errorf("the dot at %v is lost", at)
		}
	}
	data, left := c.Undone(c.Take(nil, nil))
	if back, err := Read(data); err != nil || left != nil || !back.Blank() {
		t.Errorf("undone, it leaves %v, %v", left, err)
	}
}

// Places are taken from all over the other picture without unpacking it for each.
func TestUndoingIsBounded(t *testing.T) {
	const width, height = 20 * strip, 20 * band
	rows := make([][3]byte, 2*height)
	for y, of := 0, noise(3); y < len(rows); y++ {
		rows[y] = of(0, y)
	}
	page := func(moved, dots int) *Picture {
		return drawn(t, width, height, func(x, y int) [3]byte {
			from := y + moved*(x/strip)*24
			if from%64 < 4 && x%strip < 4 {
				return [3]byte{byte(dots), byte(dots), byte(dots)}
			}
			return rows[from]
		})
	}
	a, b := page(1, 0), page(0, 255)
	c := Compare(a, b)
	c.TakeWithin(Area{rect(0, 0, width, 5), rect(0, 0, width, height)})
	before := a.unpacked
	c.Undone(c.Take(nil, nil))
	if times := float64(a.unpacked-before) / (width * height); times > 10 {
		t.Errorf("the picture was unpacked %.0f times", times)
	}
}

// What a person is shown is as large as a telephone and a mailbox take, whatever differs.
func TestWhatIsShownIsBounded(t *testing.T) {
	a, b := drawn(t, 2560, 400, noise(4)), drawn(t, 2560, 400, noise(5))
	all := Area{rect(0, 0, 2560, 400), rect(0, 0, 2560, 400)}
	out := Show(a, b, []Area{all})
	if size, err := jpeg.DecodeConfig(bytes.NewReader(out.Data)); err != nil || size.Width != mostAcross || len(out.Data) > 5<<20 {
		t.Errorf("%d bytes of %s, %+v, %v", len(out.Data), out.Type, size, err)
	}
	p := blank(320, 6000)
	p.fill(rect(20, 100, 300, 5900), color.Black)
	q := p.read(t)
	place := Area{rect(100, 200, 150, 5800), rect(100, 200, 150, 5800)}
	before := q.unpacked
	Show(q, q, []Area{place})
	if times := float64(q.unpacked-before) / (320 * 6000); times > 5 {
		t.Errorf("the picture was unpacked %.0f times", times)
	}
}
