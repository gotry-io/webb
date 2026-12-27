package browser

import (
	_ "embed"
	"encoding/json"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

//go:embed consent.js
var clearing string

// A clearance is what is asked of a page that may have a consent banner (consent.js).
type clearance struct {
	Known string   `json:"known"`
	Mark  string   `json:"mark"`
	Named []string `json:"named"`
	Last  bool     `json:"last"`
}

// clear puts a consent banner out of the page's way (docs/design/consent.md), but for one
// that somebody asks for, who names something in it. last is that only a picture is still to
// be taken. A page on which it cannot be done is read as it is.
func (p *page) clear(named []string, last bool) error {
	if p.Options.Banners {
		return nil
	}
	text, err := json.Marshal(clearance{Known: content.ConsentPlatforms, Mark: content.ConsentMark, Named: append([]string{}, named...), Last: last})
	if err != nil {
		return err
	}
	of := p.showing()
	banner, err := evaluate[string](p, "("+clearing+")("+string(text)+")")
	if failure.Of(err) != nil {
		return err
	}
	if err != nil {
		return p.ctx.Err()
	}
	if banner != "" {
		p.mu.Lock()
		of.banner = banner
		p.mu.Unlock()
	}
	return nil
}

// named are the selectors of what is to be read, and of what is still to be done.
func (p *page) named() []string {
	some := append([]string{}, p.Options.Include...)
	for _, a := range p.Options.Actions {
		for _, s := range []string{a.Click, a.Fill, a.Select, a.In, a.WaitFor} {
			if s != "" {
				some = append(some, s)
			}
		}
	}
	return some
}
