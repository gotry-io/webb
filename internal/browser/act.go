package browser

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

const (
	patience = 10 * time.Second       // an element is given to be ready to be used
	doubt    = 3 * time.Second        // one that may not be needed is given to show
	glimpse  = 200 * time.Millisecond // without a request, a window that is passed has settled
)

//go:embed act.js
var acting string

// keys are what the names of the options type.
var keys = map[string]string{
	"Enter": kb.Enter, "Tab": kb.Tab, "Escape": kb.Escape, "Backspace": kb.Backspace, "Delete": kb.Delete,
	"ArrowUp": kb.ArrowUp, "ArrowDown": kb.ArrowDown, "ArrowLeft": kb.ArrowLeft, "ArrowRight": kb.ArrowRight,
	"PageUp": kb.PageUp, "PageDown": kb.PageDown, "Home": kb.Home, "End": kb.End, "Space": " ",
}

// An ask is what an action asks of the page, and an element what the page answers
// (act.js).
type ask struct {
	Do       string `json:"do"`
	Selector string `json:"selector"`
	Text     string `json:"text"`
	On       string `json:"on"` // the origin that may have the text
}

type element struct {
	Why   string  `json:"why"`  // it cannot be used, empty when it can
	Idle  bool    `json:"idle"` // there is nothing to use: it is missing, hidden or disabled
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Set   bool    `json:"set"`   // the text is in the field already
	Moved bool    `json:"moved"` // there was more to scroll to, or is
}

// act does the actions of the options, one after the other.
func (p *page) act() error {
	if len(p.Options.Actions) == 0 {
		return nil
	}
	// Fields take what is typed in the page that has the focus, and several are open.
	if _, err := chromedp.Call(p.ctx, emulation.SetFocusEmulationEnabled, emulation.SetFocusEmulationEnabledParams{Enabled: true}); err != nil {
		return err
	}
	for i, a := range p.Options.Actions {
		p.doing = fmt.Sprintf("actions.%d, %s", i, a)
		if err := p.do(a); err != nil {
			return err
		}
	}
	p.doing = ""
	return nil
}

func (p *page) do(a scrape.Action) error {
	switch {
	case a.Wait > 0:
		return p.clock.Sleep(p.ctx, a.Wait)
	case a.WaitFor != "":
		return p.appears(a.WaitFor)
	case a.Click != "":
		return p.click(a)
	case a.Scroll > 0:
		return p.scroll(a)
	case a.Press != "":
		key, named := keys[a.Press]
		if !named {
			key = a.Press
		}
		if err := chromedp.Do(p.ctx, chromedp.KeyEvent(key)); err != nil {
			return err
		}
		return p.did(quiet)
	case a.Fill != "":
		e, err := p.ready(ask{Do: "fill", Selector: a.Fill, Text: a.With}, a.Optional)
		if err != nil || e == nil {
			return err
		}
		if !e.Set {
			if err := p.enter(a.With); err != nil {
				return err
			}
		}
		return p.did(quiet)
	}
	e, err := p.ready(ask{Do: "select", Selector: a.Select, Text: a.Option}, a.Optional)
	if err != nil || e == nil {
		return err
	}
	return p.did(quiet)
}

// enter types a text into the field that has the focus, for as long as that is one of this
// page and the page is on the site that the text is for. A key goes to whatever has the
// focus, and a frame of somebody else's can take it at any moment.
func (p *page) enter(text string) error {
	for _, r := range text {
		e, err := p.ask(ask{Do: "type"})
		if err != nil {
			return err
		}
		if e.Why != "" {
			return failure.New(failure.Action, "%s: %s", p.doing, failure.Said(e.Why))
		}
		if err := chromedp.Do(p.ctx, chromedp.KeyEvent(string(r))); err != nil {
			return err
		}
	}
	return nil
}

// astray says why nothing that is for the site a page was asked of may be typed at an
// origin, and is empty when it may: that is another site, or a connection that anybody can
// read.
func (p *page) astray(origin string) string {
	at, err := url.Parse(origin)
	if err != nil || at.Host == "" {
		return "the page went to a place that is on no site"
	}
	if address.Site(at.Hostname()) != address.Site(p.URL.Hostname()) {
		return fmt.Sprintf("the page went to %s, and what is typed for %s goes to no other site; webb session login takes over a login on one", at.Host, p.URL.Host)
	}
	if at.Scheme != "https" && at.Scheme != p.URL.Scheme {
		return fmt.Sprintf("the page went to %s, where anybody on the way can read what is typed", origin)
	}
	return ""
}

// did waits, once something was done to the page, until it is ready again.
func (p *page) did(still time.Duration) error {
	p.mu.Lock()
	p.acted = p.clock.Now()
	p.mu.Unlock()
	return p.settle(still)
}

func (p *page) click(a scrape.Action) error {
	times := 1
	if a.Times != nil {
		times = *a.Times
	}
	for n := range times {
		e, err := p.ready(ask{Do: "click", Selector: a.Click}, a.Optional || n > 0)
		if err != nil || e == nil {
			return err
		}
		if err := chromedp.Do(p.ctx, chromedp.MouseEvent(chromedp.MouseMoved, e.X, e.Y), chromedp.MouseClickXY(e.X, e.Y)); err != nil {
			return err
		}
		if err := p.did(quiet); err != nil {
			return err
		}
	}
	if a.Times == nil {
		return nil
	}
	e, err := p.ask(ask{Do: "find", Selector: a.Click})
	if err == nil && e.Why == "" {
		p.short = append(p.short, p.doing+": the element was still there after the last click, so the page may hold more")
	}
	return err
}

// scroll goes down a window at a time, and is done early at an end where nothing more
// comes.
func (p *page) scroll(a scrape.Action) error {
	if err := p.clear(p.named(), false); err != nil {
		return err
	}
	for range a.Scroll {
		e, err := p.ready(ask{Do: "scroll", Selector: a.In}, false)
		if err == nil && !e.Moved {
			if err = p.did(quiet); err == nil {
				e, err = p.ready(ask{Do: "scroll", Selector: a.In}, false)
			}
		}
		if err != nil || !e.Moved {
			return err
		}
		if err := p.did(glimpse); err != nil {
			return err
		}
	}
	if err := p.did(quiet); err != nil {
		return err
	}
	e, err := p.ask(ask{Do: "below", Selector: a.In})
	if err == nil && e.Moved {
		p.short = append(p.short, p.doing+": the page goes on below, so it may hold more")
	}
	return err
}

// ask asks the page once, and err is why there is no page to ask any more.
func (p *page) ask(q ask) (*element, error) {
	if q.Do == "fill" || q.Do == "type" {
		q.On = p.showing().origin
		if why := p.astray(q.On); why != "" {
			return &element{Why: why}, nil // it may be on its way back
		}
	}
	text, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	e, err := evaluate[*element](p, "("+acting+")("+string(text)+")")
	switch {
	case failure.Of(err) != nil:
		return nil, err
	case p.ctx.Err() != nil:
		return nil, p.ctx.Err()
	case err != nil || e == nil:
		return &element{Why: "the page does not answer"}, nil // it is loading another one
	}
	return e, nil
}

// ready waits until an element can be used. One that may be passed over is nil when there
// is nothing to use.
func (p *page) ready(q ask, optional bool) (*element, error) {
	began := p.clock.Now()
	for last := (*element)(nil); ; {
		e, err := p.ask(q)
		if err != nil {
			return nil, err
		}
		// What is clicked has to have come to rest.
		if e.Why == "" && (q.Do != "click" || last != nil && last.Why == "" && last.X == e.X && last.Y == e.Y) {
			return e, nil
		}
		switch waited := p.clock.Now().Sub(began); {
		case optional && e.Idle && waited >= doubt:
			return nil, nil
		case waited >= patience:
			why := e.Why
			if why == "" {
				why = "the element does not stand still"
			}
			return nil, failure.New(failure.Action, "%s: %s", p.doing, failure.Said(why))
		}
		if last = e; e.Why != "" && !e.Idle {
			if err := p.clear(p.named(), false); err != nil {
				return nil, err
			}
		}
		if err := p.clock.Sleep(p.ctx, poll); err != nil {
			return nil, err
		}
	}
}
