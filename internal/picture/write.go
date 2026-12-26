package picture

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
)

// Stacked is one PNG of those of one width, below each other. A large one takes seconds, and
// ctx ends that.
func Stacked(ctx context.Context, parts [][]byte) ([]byte, error) {
	var all []*Picture
	height := 0
	for _, part := range parts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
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
	out := &until{ctx: ctx}
	err := write(out, all[0].Width, height, func(y int) []byte {
		if y-from == all[0].Height {
			from += all[0].Height
			all = all[1:]
		}
		return all[0].row(y - from)
	})
	return out.data.Bytes(), err
}

// until is a buffer that takes nothing more once ctx has ended.
type until struct {
	ctx  context.Context
	data bytes.Buffer
}

func (u *until) Write(data []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.data.Write(data)
}

// written is a PNG of rows, which are asked for from the top down.
func written(width, height int, row func(y int) []byte) []byte {
	var out bytes.Buffer
	if err := write(&out, width, height, row); err != nil {
		panic(err) // a buffer takes everything, and the size was one of a PNG
	}
	return out.Bytes()
}

// write packs them at the usual level. The fastest leaves a photograph with grain in it as
// large as it is.
func write(to io.Writer, width, height int, row func(y int) []byte) error {
	return png.Encode(to, &rows{Rectangle: image.Rect(0, 0, width, height), row: row, y: -1})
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
