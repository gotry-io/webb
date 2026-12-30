package browser

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/chromedp/cdproto/emulation"
	devpage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/picture"
	"github.com/gotry-io/webb/internal/scrape"
)

const (
	// The most there is of a screenshot, in pixels: across, which is what the widest window
	// has, down, and in all.
	widest     = 7_680
	tallest    = 20_000
	mostPixels = 40_000_000
	// The most that is taken at once. A browser that draws with a graphics chip, or as if it
	// had one, begins again from the top of the page after 8,192 or 16,384 rows, and any of
	// them needs memory for all of what it draws.
	partly = 8_000 // rows
	atOnce = 10_240_000
	// The bytes that a screenshot may have, and its parts before webb packs them again. The
	// browser packs in little time, and photographs then have an eighth more.
	heavy   = 50 << 20
	loose   = 60 << 20
	resting = 3 * time.Second // fonts, images and videos are given to be ready for one
	takes   = 5               // at most, until two in a row are the same

	// Lines are for clocks and counters, which stand in short ones.
	mostLines   = 5000
	longestLine = 300 // characters
	// Each text is for who looks for one.
	mostTexts   = 20_000
	longestText = 10_000 // characters
	mostLetters = 2_000_000
)

//go:embed picture.js
var picturing string

// A pose is what a picture asks of the page, and a part of the page what it answers
// (picture.js).
type pose struct {
	Do       string   `json:"do"`
	Whole    bool     `json:"whole"` // and not only what the window shows
	Include  []string `json:"include"`
	Exclude  []string `json:"exclude"`
	Most     int      `json:"most"`
	Dwell    int64    `json:"dwell"`    // in each window that is passed, in milliseconds
	Patience int64    `json:"patience"` // in milliseconds
	Each     bool     `json:"each"`     // text of the page is a line of its own
	Lines    int      `json:"lines"`    // the most
	Longest  int      `json:"longest"`  // of them
	Letters  int      `json:"letters"`  // of all of them, when each text is one
}

type part struct {
	X      float64       `json:"x"`
	Y      float64       `json:"y"`
	Width  float64       `json:"width"`
	Height float64       `json:"height"`
	Lacks  int           `json:"lacks"` // images and fonts that did not come, or not in time
	Lines  []scrape.Line `json:"lines"`
	Why    string        `json:"why"` // there is none
}

// still asks a page, before it loads, to do without motion.
func (p *page) still() error {
	_, err := chromedp.Call(p.ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
		Features: []*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: "reduce"}},
	})
	return err
}

// picture takes one of the window, of the whole page, or of the elements that include
// names (docs/design/screenshots.md).
func (p *page) picture() (*scrape.Picture, error) {
	q := pose{Whole: p.Options.FullPage || len(p.Options.Include) > 0, Include: p.Options.Include, Exclude: p.Options.Exclude, Most: tallest, Dwell: dwelling.Milliseconds(), Patience: resting.Milliseconds(),
		Lines: mostLines, Longest: longestLine}
	if p.Options.Texts {
		q.Each, q.Lines, q.Longest, q.Letters = true, mostTexts, longestText, mostLetters
	}
	if q.Whole {
		q.Do = "pass"
		if _, err := p.pose(q); err != nil {
			return nil, err
		}
		if err := p.did(quiet); err != nil {
			return nil, err
		}
	}
	if err := p.clear(p.Options.Include, true); err != nil {
		return nil, err
	}
	q.Do = "rest"
	of, err := p.pose(q)
	if err != nil {
		return nil, err
	}
	if of.Why != "" {
		return nil, failure.New(failure.Empty, "%s", failure.Said(of.Why))
	}
	out := &scrape.Picture{Lines: of.Lines}
	if of.Lacks > 0 {
		out.Lacks = append(out.Lacks, fmt.Sprintf("the screenshot lacks images or fonts of the page: %d", of.Lacks))
	}
	if !q.Whole {
		window, err := p.shoot(nil)
		if err == nil {
			out.PNG, err = picture.Stacked(p.ctx, [][]byte{window})
		}
		return out, cmp.Or(err, light(len(out.PNG), heavy))
	}
	width := min(of.Width, widest)
	height := min(of.Height, tallest, math.Floor(mostPixels/width))
	if width < of.Width || height < of.Height {
		out.Lacks = append(out.Lacks, fmt.Sprintf("the screenshot is of the first %.0f by %.0f pixels, and the page has %.0f by %.0f", width, height, of.Width, of.Height))
		of.Width, of.Height = width, height
	}
	if width*height > atOnce {
		// Drawing and packing one takes hundreds of megabytes, so it is done one after the other.
		select {
		case p.large <- struct{}{}:
			defer func() { <-p.large }()
		case <-p.ctx.Done():
			return nil, p.ctx.Err()
		}
	}
	parts, err := inParts(of, p.shoot)
	if err != nil {
		return nil, err
	}
	if out.PNG, err = picture.Stacked(p.ctx, parts); err != nil {
		return nil, err
	}
	return out, light(len(out.PNG), heavy)
}

// inParts takes the parts of a picture, from the top down.
func inParts(of part, shoot func(*devpage.Viewport) ([]byte, error)) (parts [][]byte, err error) {
	rows := min(partly, math.Floor(atOnce/of.Width))
	size := 0
	for y := 0.0; y < of.Height; y += rows {
		data, err := shoot(&devpage.Viewport{X: of.X, Y: of.Y + y, Width: of.Width, Height: min(of.Height-y, rows), Scale: 1})
		if err != nil {
			return nil, err
		}
		parts, size = append(parts, data), size+len(data)
		if err := light(size, loose); err != nil {
			return nil, err
		}
	}
	return parts, nil
}

// light refuses a picture of more bytes than there may be.
func light(size, most int) error {
	if size > most {
		return failure.New(failure.TooLarge, "the page's screenshot is larger than %d MB", heavy>>20)
	}
	return nil
}

// shoot takes what clip names, or the window. The PNG is packed in little time, and not well.
func (p *page) shoot(clip *devpage.Viewport) ([]byte, error) {
	return settled(func() ([]byte, error) {
		got, err := chromedp.Call(p.ctx, devpage.CaptureScreenshot, devpage.CaptureScreenshotParams{
			Format: devpage.CaptureScreenshotFormatPng, OptimizeForSpeed: new(true), Clip: clip, CaptureBeyondViewport: new(clip != nil),
		})
		if err != nil {
			return nil, err
		}
		return got.Data, nil
	})
}

// settled takes a picture until two in a row are the same, and gives the last. The browser
// may show a page before it has drawn all of it, most of all what comes into sight only as
// the picture is taken, and draws the rest right after. A page that keeps on moving is taken
// as it stands at last.
func settled(take func() ([]byte, error)) ([]byte, error) {
	var last []byte
	for range takes {
		data, err := take()
		if err != nil || bytes.Equal(data, last) {
			return data, err
		}
		last = data
	}
	return last, nil
}

// pose asks for one step of picture.js.
func (p *page) pose(q pose) (part, error) {
	text, err := json.Marshal(q)
	if err != nil {
		return part{}, err
	}
	out, err := evaluate[part](p, "("+picturing+")("+string(text)+")")
	if err == nil && !out.sound(q) {
		err = errors.New("the browser answered with a part of the page that cannot be")
	}
	return out, err
}

// sound says whether the answer keeps to what picture.js was asked for.
func (of part) sound(q pose) bool {
	return min(of.X, of.Y, of.Width, of.Height) >= 0 && len(of.Lines) <= q.Lines &&
		!slices.ContainsFunc(of.Lines, func(l scrape.Line) bool { return len(l.Text) > 4*q.Longest })
}
