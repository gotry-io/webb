package browser

import (
	_ "embed"
	"encoding/json"
	"html"
	"regexp"

	"github.com/chromedp/cdproto/network"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/fetch"
)

const (
	looksAt       = 1000   // frames, and text areas, to see whether they are seen
	looksBetween  = 20_000 // texts, to see whether they stand apart
	looksTwice    = 50_000 // elements, to see whether one that is not seen says what another does
	fewLetters    = 40     // are said on a page more than once without being the same part of it
	mostFrames    = 50     // of the page's own that are filled
	deepestFrames = 3      // in one another

	mostCompared = 500_000_000 // letters of a page, which takes half a second
)

//go:embed capture.js
var capturing string

// A wish is what is asked of a page that is to be read (capture.js).
type wish struct {
	Most           int      `json:"most"`
	Looks          int      `json:"looks"`
	Texts          int      `json:"texts"`
	Elements       int      `json:"elements"`
	Few            int      `json:"few"`
	Compared       int      `json:"compared"`
	Frames         int      `json:"frames"`
	Deep           int      `json:"deep"`
	Thinnest       int      `json:"thinnest"`
	Advertisements [][2]int `json:"advertisements"`
	Late           bool     `json:"late"`
	Typed          []string `json:"typed"`

	Part string    `json:"part"` // all that is to be read, the whole page when empty
	Kept []keeping `json:"kept"` // what stands in the place of parts
}

// A sight is the page's document as a script finds it.
type sight struct {
	HTML, URL, Type string
	Empty           bool   // it has no element
	Late            bool   // frames of its own are being loaded, that had waited to be scrolled to
	Gone            string // the selector of a part that is not there
	Heading         int    // the level of one above the part
	response        *network.Response
}

// look finds the document, for which it waits a little while there is none: another one
// may be about to take its place. With a part, a selector, that is all it reads.
func (p *page) look(part string) (sight, error) {
	w := wish{Part: part, Kept: []keeping{}, Most: content.MaxHTML, Looks: looksAt, Texts: looksBetween, Elements: looksTwice, Few: fewLetters, Compared: mostCompared, Frames: mostFrames, Deep: deepestFrames, Thinnest: content.Thinnest, Advertisements: content.Advertisements, Late: true, Typed: []string{}}
	for _, a := range p.Options.Actions {
		if a.Fill != "" {
			w.Typed = append(w.Typed, a.With)
		}
	}
	if part == "" {
		w.Kept = append(w.Kept, p.keeps...)
	}
	for began := p.clock.Now(); ; {
		text, err := json.Marshal(w)
		if err != nil {
			return sight{}, err
		}
		before := p.showing()
		now, err := evaluate[sight](p, "("+capturing+")("+string(text)+")")
		if err != nil {
			return now, err
		}
		same := before == p.showing() // or the answer may be another document's
		switch {
		case now.Late:
			w.Late = false
			if err := p.did(quiet); err != nil {
				return now, err
			}
			continue
		case same && (!now.Empty || p.clock.Now().Sub(began) >= doubt):
			p.mu.Lock()
			defer p.mu.Unlock()
			now.response = before.response
			return now, nil
		}
		if err := p.clock.Sleep(p.ctx, poll); err != nil {
			return now, err
		}
	}
}

// framed finds the pages that a page has in its frames.
var framed = regexp.MustCompile(` srcdoc="[^"]*"`)

// check is the failure that a page stands for, nil for a page. A challenge in one of its
// frames is none of the page's, and none of its content either: the frame stays unfilled.
func (p *page) check(r *fetch.Response) error {
	alone := *r
	alone.Body = framed.ReplaceAll(r.Body, nil)
	if err := p.client.Check(&alone); err != nil {
		return err
	}
	r.Body = framed.ReplaceAllFunc(r.Body, func(own []byte) []byte {
		if p.client.Check(&fetch.Response{URL: r.URL, Status: 200, Type: r.Type, Body: []byte(html.UnescapeString(string(own)))}) != nil {
			return nil
		}
		return own
	})
	return nil
}
