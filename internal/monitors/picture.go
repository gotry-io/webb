package monitors

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"image/png"
	"slices"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/picture"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/store"
)

// maxPicture is how large a PNG may be that is compared and kept, in bytes. Ten checks may
// each have one that waits to be compared.
const maxPicture = 20 << 20

// looks is what a page that was read looks like, nil when that is not asked for. held is
// the digest of the picture the monitor holds: another one is opened.
func (d *Definition) looks(page *scrape.Page, held string) (*compare.Screenshot, error) {
	if page.Picture == nil {
		return nil, nil
	}
	data := page.Picture.PNG
	if len(data) > maxPicture {
		return nil, failure.New(failure.TooLarge, "the page's screenshot is larger than %d MB, and is not compared; leave a part of the page out with exclude, or name one with include", maxPicture>>20)
	}
	size, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, failure.New(failure.Browser, "the page's screenshot cannot be read: %s", failure.Said(err.Error()))
	}
	lines := make([]compare.Spoken, len(page.Picture.Lines))
	for i, l := range page.Picture.Lines {
		lines[i] = compare.Spoken{Text: l.Text, Place: compare.Place{X: l.X, Y: l.Y, Width: l.Width, Height: l.Height}}
	}
	s := &compare.Screenshot{Digest: compare.NameOf(data), Width: size.Width, Height: size.Height, At: page.ReadAt, ConsentBanner: page.ConsentBanner, Lines: compare.Speaking(lines), PNG: data}
	if s.Digest == held {
		return s, nil
	}
	if s.Picture, err = picture.Read(data); err != nil {
		return nil, failure.New(failure.Browser, "the page's screenshot cannot be read: %s", failure.Said(err.Error()))
	}
	// An element that include names may well be of one color, such as a light that says how
	// something stands.
	if len(d.Page.Include) == 0 && s.Picture.Blank() {
		return nil, failure.New(failure.Empty, "the page's screenshot shows one color and nothing else")
	}
	return s, nil
}

// open has at hand what is needed to compare pictures, which is nothing when all are the
// same.
func (r *Runner) open(ctx context.Context, all ...*compare.Screenshot) error {
	if !slices.ContainsFunc(all, func(s *compare.Screenshot) bool { return s.Digest != all[0].Digest }) {
		return nil
	}
	have := map[string]*compare.Screenshot{}
	for _, s := range all {
		if s.Picture != nil {
			have[s.Digest] = s
		}
	}
	for _, s := range all {
		if other := have[s.Digest]; other != nil {
			s.Picture, s.Lines = other.Picture, other.Lines
			continue
		}
		stored, err := r.store.Picture(ctx, s.Digest)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(stored.Lines, &s.Lines); err != nil {
			return err
		}
		if s.Picture, err = picture.Read(stored.PNG); err != nil {
			return err
		}
		have[s.Digest] = s
	}
	return nil
}

// hang has a picture stored with what a monitor holds of a page, unless it is one that is
// stored, and gives its digest.
func hang(p *store.Watched, s *compare.Screenshot) (string, error) {
	if s == nil {
		return "", nil
	}
	s.Picture = nil // it has been compared
	if s.PNG == nil {
		return s.Digest, nil
	}
	lines, err := written(s.Lines)
	if err != nil {
		return "", err
	}
	if p.Pictures == nil {
		p.Pictures = map[string]store.Picture{}
	}
	p.Pictures[s.Digest] = store.Picture{PNG: s.PNG, Lines: []byte(lines)}
	return s.Digest, nil
}

// The pictures there are of a change.
const (
	Before     = "before"
	After      = "after"
	Difference = "difference" // both, where they differ, or the one where what changed stands
)

// Picture is one of a change's, with its type, or store.ErrNotFound.
func (r *Runner) Picture(ctx context.Context, c *store.Change, which string) (data []byte, kind string, err error) {
	digest := ""
	switch which {
	case Before:
		digest = c.Was
	case After:
		digest = c.Shows
	case Difference:
		shown, err := r.drawn(ctx, c)
		if shown == nil && err == nil {
			err = store.ErrNotFound
		}
		if err != nil {
			return nil, "", err
		}
		return shown.Data, shown.Type, nil
	}
	if digest == "" {
		return nil, "", store.ErrNotFound
	}
	p, err := r.store.Picture(ctx, digest)
	if err != nil {
		return nil, "", err
	}
	return p.PNG, "image/png", nil
}

// drawn is a change as a picture for a person, nil when there is none of it.
func (r *Runner) drawn(ctx context.Context, c *store.Change) (*notify.Picture, error) {
	if c.Screenshot != nil {
		return r.marked(ctx, c)
	}
	if c.Difference == nil || c.Was == "" || c.Shows == "" {
		return nil, nil
	}
	var difference compare.Difference
	if err := json.Unmarshal(c.Difference, &difference); err != nil || len(difference.Areas) == 0 {
		return nil, err
	}
	done, err := r.turn(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	was, is := &compare.Screenshot{Digest: c.Was}, &compare.Screenshot{Digest: c.Shows}
	if err := r.open(ctx, was, is); err != nil {
		return nil, err
	}
	areas := make([]picture.Area, len(difference.Areas))
	for i, a := range difference.Areas {
		areas[i] = picture.Area{Before: a.Before.Rect(), After: a.After.Rect()}
	}
	out := picture.Show(was.Picture, is.Picture, areas)
	return &notify.Picture{Change: c.ID, Data: out.Data, Type: out.Type, Says: "Before and after"}, nil
}
