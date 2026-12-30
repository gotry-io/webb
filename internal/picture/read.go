// Package picture compares pictures of a page (docs/design/screenshots.md): where they
// differ, what two of three agree on, and how a person is shown it. It knows only the
// pictures it is given.
package picture

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/maphash"
	"image"
	"io"

	"github.com/klauspost/compress/snappy"
)

const (
	depth = 4  // bytes of a pixel: red, green, blue, and one that is always 255
	strip = 16 // pixels across that are looked at together
	band  = 64 // rows that are kept together
	most  = 200_000_000
)

// A Picture is one that was taken of a page. A page of 20,000 rows has 100 MB of them, so
// they are kept compressed, and a few are open at a time. It is of use to one goroutine
// at a time.
type Picture struct {
	Width, Height int
	marks         [][]int32 // for each strip, a digest of its pixels in each row
	bands         [][]byte
	open          [2]struct {
		n    int // of the band, from 1
		rows []byte
	}
	unpacked int // how many pixels have been
}

var seed = maphash.MakeSeed()

// mark is a digest of pixels, which two pictures of one process can be compared by.
func mark(pixels []byte) int32 { return int32(maphash.Bytes(seed, pixels)) }

// row is one row of pixels, which stays as it is until rows of two other bands are asked
// for.
func (p *Picture) row(y int) []byte {
	n, size := y/band, p.Width*depth
	at := y % band * size
	for i := range p.open {
		if p.open[i].n == n+1 {
			p.open[0], p.open[i] = p.open[i], p.open[0]
			return p.open[0].rows[at : at+size]
		}
	}
	p.open[0], p.open[1] = p.open[1], p.open[0]
	o := &p.open[0]
	rows, err := snappy.Decode(o.rows[:cap(o.rows)], p.bands[n])
	if err != nil {
		panic(err) // it was written by keep
	}
	o.n, o.rows = n+1, rows
	p.unpacked += len(rows) / depth
	return rows[at : at+size]
}

var white = []byte{255, 255, 255, 255}

// at is a pixel, white outside of the picture.
func (p *Picture) at(x, y int) []byte {
	if x < 0 || y < 0 || x >= p.Width || y >= p.Height {
		return white
	}
	return p.row(y)[x*depth : (x+1)*depth]
}

// Blank says whether there is nothing to see: one color.
func (p *Picture) Blank() bool {
	first := bytes.Clone(p.at(0, 0))
	for y := range p.Height {
		row := p.row(y)
		if !bytes.Equal(row[:depth], first) || !bytes.Equal(row[depth:], row[:len(row)-depth]) {
			return false
		}
	}
	return true
}

// Digest is a short name for what a part of the picture shows, the same wherever that is.
func (p *Picture) Digest(of image.Rectangle) string {
	sum := sha256.New()
	fmt.Fprintln(sum, of.Dx(), of.Dy())
	of = of.Intersect(image.Rect(0, 0, p.Width, p.Height))
	for y := of.Min.Y; y < of.Max.Y; y++ {
		sum.Write(p.row(y)[of.Min.X*depth : of.Max.X*depth])
	}
	return string(sum.Sum(nil))
}

// Read reads a PNG as Chromium writes it: 8 bits for each of three or four colors, not
// interlaced. It takes little more memory than the PNG.
func Read(png []byte) (*Picture, error) {
	p, err := read(png)
	if err != nil {
		return nil, fmt.Errorf("reading a picture: %w", err)
	}
	return p, nil
}

func read(png []byte) (*Picture, error) {
	const signature = "\x89PNG\r\n\x1a\n"
	in := chunks{data: png}
	if !bytes.HasPrefix(png, []byte(signature)) {
		return nil, errors.New("it is no PNG")
	}
	in.data = png[len(signature):]
	kind, head, err := in.next()
	if err != nil || kind != "IHDR" || len(head) != 13 {
		return nil, errors.New("it has no header")
	}
	width, height := binary.BigEndian.Uint32(head), binary.BigEndian.Uint32(head[4:])
	from := map[byte]int{2: 3, 6: 4}[head[9]] // bytes of a pixel, for the types that are read
	if from == 0 || head[8] != 8 || head[10] != 0 || head[11] != 0 || head[12] != 0 {
		return nil, errors.New("it is a PNG of another kind than Chromium writes")
	}
	if width == 0 || height == 0 || uint64(width)*uint64(height) > most {
		return nil, fmt.Errorf("it is %d by %d pixels", width, height)
	}
	p := &Picture{Width: int(width), Height: int(height)}
	return p, p.fill(&in, from)
}

// fill reads the rows.
func (p *Picture) fill(in *chunks, from int) error {
	z, err := zlib.NewReader(in)
	if err != nil {
		return err
	}
	rows := bufio.NewReaderSize(z, 1<<16)
	p.marks = make([][]int32, (p.Width+strip-1)/strip)
	for s := range p.marks {
		p.marks[s] = make([]int32, p.Height)
	}
	line, above := make([]byte, 1+p.Width*from), make([]byte, 1+p.Width*from)
	size := p.Width * depth
	open, packed := make([]byte, 0, size*band), make([]byte, snappy.MaxEncodedLen(size*band))
	last := bytes.Repeat([]byte{255}, strip*depth) // the last strip, filled up with white
	for y := range p.Height {
		if _, err := io.ReadFull(rows, line); err != nil {
			return fmt.Errorf("row %d: %w", y, err)
		}
		if err := unfilter(line[0], line[1:], above[1:], from); err != nil {
			return err
		}
		at := len(open)
		open = open[:at+size]
		to := open[at:]
		for x, i := 0, 1; x < size; x, i = x+depth, i+from {
			to[x], to[x+1], to[x+2], to[x+3] = line[i], line[i+1], line[i+2], 255
		}
		for s := range p.marks {
			pixels := to[s*strip*depth:]
			if len(pixels) >= strip*depth {
				pixels = pixels[:strip*depth]
			} else {
				copy(last, pixels)
				pixels = last
			}
			p.marks[s][y] = mark(pixels)
		}
		if len(open) == cap(open) || y == p.Height-1 {
			p.bands = append(p.bands, bytes.Clone(snappy.Encode(packed, open)))
			open = open[:0]
		}
		line, above = above, line
	}
	return nil
}

// unfilter undoes what a PNG does to a row before it is compressed (PNG, third edition,
// section 9).
func unfilter(kind byte, row, above []byte, step int) error {
	switch kind {
	case 0:
	case 1:
		for i := step; i < len(row); i++ {
			row[i] += row[i-step]
		}
	case 2:
		for i := range row {
			row[i] += above[i]
		}
	case 3:
		for i := range row {
			left := 0
			if i >= step {
				left = int(row[i-step])
			}
			row[i] += byte((left + int(above[i])) / 2)
		}
	case 4:
		for i := range row {
			var a, c int
			if i >= step {
				a, c = int(row[i-step]), int(above[i-step])
			}
			b := int(above[i])
			pa, pb, pc := size(b-c), size(a-c), size(a+b-2*c)
			switch {
			case pa <= pb && pa <= pc:
				row[i] += byte(a)
			case pb <= pc:
				row[i] += byte(b)
			default:
				row[i] += byte(c)
			}
		}
	default:
		return errors.New("a row has an unknown filter")
	}
	return nil
}

func size(n int) int { return max(n, -n) }

// chunks reads what a PNG's chunks of image data hold, one behind the other.
type chunks struct {
	data []byte
	rest []byte
}

func (c *chunks) next() (kind string, body []byte, err error) {
	if len(c.data) < 12 {
		return "", nil, io.ErrUnexpectedEOF
	}
	n := int(binary.BigEndian.Uint32(c.data))
	if n > len(c.data)-12 {
		return "", nil, io.ErrUnexpectedEOF
	}
	kind, body = string(c.data[4:8]), c.data[8:8+n]
	c.data = c.data[12+n:]
	return kind, body, nil
}

func (c *chunks) Read(to []byte) (int, error) {
	for len(c.rest) == 0 {
		kind, body, err := c.next()
		if err != nil {
			return 0, err
		}
		if kind == "IEND" {
			return 0, io.EOF
		}
		if kind == "IDAT" {
			c.rest = body
		}
	}
	n := copy(to, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}
