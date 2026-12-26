package picture

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
)

// Stacked puts PNGs of one width below each other.
func Stacked(parts [][]byte) ([]byte, error) {
	if len(parts) == 1 {
		return parts[0], nil
	}
	var all []*Picture
	height := 0
	for _, part := range parts {
		p, err := Read(part)
		if err != nil {
			return nil, err
		}
		if len(all) > 0 && p.Width != all[0].Width {
			return nil, errors.New("the parts of a picture are not of one width")
		}
		all = append(all, p)
		height += p.Height
	}
	if len(all) == 0 {
		return nil, errors.New("a picture without a part")
	}
	from := 0 // of the first that is left
	return written(all[0].Width, height, func(y int) []byte {
		if y-from == all[0].Height {
			from += all[0].Height
			all = all[1:]
		}
		return all[0].row(y - from)
	}), nil
}

// written is a PNG of rows, which are asked for from the top down.
func written(width, height int, row func(y int) []byte) []byte {
	var out bytes.Buffer
	r := &rows{Rectangle: image.Rect(0, 0, width, height), row: row, y: -1}
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, r); err != nil {
		panic(err) // a buffer takes everything, and the size was one of a PNG
	}
	return out.Bytes()
}

type rows struct {
	image.Rectangle
	row func(y int) []byte
	y   int
	now []byte
}

func (*rows) ColorModel() color.Model   { return color.RGBAModel }
func (*rows) Opaque() bool              { return true }
func (r *rows) Bounds() image.Rectangle { return r.Rectangle }

func (r *rows) At(x, y int) color.Color {
	if y != r.y {
		r.y, r.now = y, r.row(y)
	}
	of := r.now[x*depth:]
	return color.RGBA{of[0], of[1], of[2], 255}
}
