package browser

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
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
	// partly is how many rows are taken at once. A browser that draws with a graphics chip,
	// or as if it had one, begins again from the top of the page after 8,192 or 16,384.
	partly  = 8_000
	resting = 3 * time.Second // fonts, images and videos are given to be ready for one

	// Lines are for clocks and counters, which stand in short ones.
	mostLines   = 5000
	longestLine = 300 // characters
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
	Patience int64    `json:"patience"` // in milliseconds
	Lines    int      `json:"lines"`    // the most
	Longest  int      `json:"longest"`  // of them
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
	q := pose{Whole: p.Options.FullPage || len(p.Options.Include) > 0, Include: p.Options.Include, Exclude: p.Options.Exclude, Most: tallest, Patience: resting.Milliseconds(),
		Lines: mostLines, Longest: longestLine}
	if q.Whole {
		q.Do = "pass"
		if _, err := p.pose(q); err != nil {
			return nil, err
		}
		if err := p.did(quiet); err != nil {
			return nil, err
		}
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
		out.Warning = fmt.Sprintf("the screenshot lacks images or fonts of the page: %d", of.Lacks)
	}
	if !q.Whole {
		out.PNG, err = p.shoot(nil)
		return out, err
	}
	if of.Height > tallest || of.Width > widest {
		if out.Warning != "" {
			out.Warning += "; "
		}
		out.Warning += fmt.Sprintf("the screenshot is of the first %d by %d pixels, and the page has %.0f by %.0f", min(int(of.Width), widest), min(int(of.Height), tallest), of.Width, of.Height)
		of.Width, of.Height = min(of.Width, widest), min(of.Height, tallest)
	}
	var parts [][]byte
	for y := 0.0; y < of.Height; y += partly {
		data, err := p.shoot(&devpage.Viewport{X: of.X, Y: of.Y + y, Width: of.Width, Height: min(of.Height-y, partly), Scale: 1})
		if err != nil {
			return nil, err
		}
		parts = append(parts, data)
	}
	out.PNG, err = picture.Stacked(parts)
	return out, err
}

func (p *page) shoot(clip *devpage.Viewport) ([]byte, error) {
	got, err := chromedp.Call(p.ctx, devpage.CaptureScreenshot, devpage.CaptureScreenshotParams{
		Format: devpage.CaptureScreenshotFormatPng, Clip: clip, CaptureBeyondViewport: new(clip != nil),
	})
	if err != nil {
		return nil, err
	}
	return got.Data, nil
}

// pose asks for one step of picture.js.
func (p *page) pose(q pose) (part, error) {
	text, err := json.Marshal(q)
	if err != nil {
		return part{}, err
	}
	out, err := evaluate[part](p, "("+picturing+")("+string(text)+")")
	if err == nil && !out.sound() {
		err = errors.New("the browser answered with a part of the page that cannot be")
	}
	return out, err
}

// sound says whether the answer keeps to what picture.js was asked for.
func (of part) sound() bool {
	return min(of.X, of.Y, of.Width, of.Height) >= 0 && len(of.Lines) <= mostLines &&
		!slices.ContainsFunc(of.Lines, func(l scrape.Line) bool { return len(l.Text) > 4*longestLine })
}
