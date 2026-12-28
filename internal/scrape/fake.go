package scrape

import (
	"bytes"
	"cmp"
	"context"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"regexp"
	"strings"

	"github.com/gotry-io/webb/internal/fetch"
)

// Fake is a browser for tests. It runs no scripts, and draws each paragraph of a page as a
// block of 100 by 20 pixels, 40 below each other, whose color is that of its text.
type Fake struct {
	Client *fetch.Client
}

func (*Fake) Turn(context.Context, bool) (func(), error) { return func() {}, nil }

func (*Fake) Spare() (func(), <-chan struct{}) { return nil, nil }

var tag = regexp.MustCompile(`<[^>]*>`)

func (f *Fake) Show(ctx context.Context, v View) (*Rendering, error) {
	if err := v.Wait(ctx); err != nil {
		return nil, err
	}
	sent, err := cmp.Or(v.Client, f.Client).Get(ctx, fetch.Request{URL: v.URL, Answers: v.Answers})
	if err != nil {
		return nil, err
	}
	out := &Rendering{Response: *sent}
	if !v.Image {
		return out, nil
	}
	all := strings.Split(string(sent.Body), "<p>")[1:]
	img := image.NewRGBA(image.Rect(0, 0, 200, 40+40*len(all)))
	draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
	out.Picture = &Picture{}
	for i, text := range all {
		text = strings.TrimSpace(tag.ReplaceAllString(text, " "))
		h := fnv.New32a()
		h.Write([]byte(text))
		n := h.Sum32()
		at := image.Rect(20, 20+40*i, 120, 40+40*i)
		if text != "" {
			draw.Draw(img, at, image.NewUniform(color.RGBA{uint8(n), uint8(n >> 8), uint8(n >> 16), 255}), image.Point{}, draw.Src)
		}
		out.Picture.Lines = append(out.Picture.Lines, Line{Text: text, X: at.Min.X, Y: at.Min.Y, Width: at.Dx(), Height: at.Dy()})
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		return nil, err
	}
	out.Picture.PNG = data.Bytes()
	return out, nil
}
