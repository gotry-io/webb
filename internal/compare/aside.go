package compare

import "time"

// A Reason is why something that differs is not told.
type Reason string

const (
	Clock    Reason = "clock"    // it changes by itself as time goes by
	Order    Reason = "order"    // it stands elsewhere and says the same there
	Unstable Reason = "unstable" // the two readings disagree
	Waiting  Reason = "waiting"  // the page goes back and forth; it is told once it stayed so for a day
	Counter  Reason = "counter"  // only whole numbers grew, again; it is told once a day
	Address  Reason = "address"  // only where links and pictures lead is another place, again; it is told once a day
)

// An Aside is what was not told for one reason.
type Aside struct {
	Reason   Reason    `json:"reason"`
	Since    time.Time `json:"since,omitzero"` // for what waits: since when the first of it does
	Lines    []Line    `json:"lines,omitzero"`
	Areas    []Place   `json:"areas,omitzero"`     // of the picture that is held
	CutCount int       `json:"cut_count,omitzero"` // lines and areas left out here
}

const (
	asideLines = 20  // for each reason
	asideText  = 300 // bytes of each line
)

func (c *comparison) setAside(why Reason, lines ...Line) *Aside {
	a := c.aside[why]
	if a == nil {
		a = &Aside{Reason: why}
		c.aside[why] = a
	}
	for _, l := range lines {
		if len(a.Lines) == asideLines {
			a.CutCount++
			continue
		}
		l.Text, l.Cut = head(l.Text, asideText)
		a.Lines = append(a.Lines, l)
	}
	return a
}

func (c *comparison) setAsideLines(why Reason, gone, came []line) {
	for _, l := range gone {
		c.setAside(why, Line{Op: Removed, Text: l.text})
	}
	for _, l := range came {
		c.setAside(why, Line{Op: Added, Text: l.text})
	}
}

func (a *Aside) since(at int64) {
	if t := time.Unix(at, 0).UTC(); a.Since.IsZero() || t.Before(a.Since) {
		a.Since = t
	}
}

func (c *comparison) asides() []Aside {
	var out []Aside
	for _, why := range []Reason{Waiting, Counter, Address, Unstable, Order, Clock} {
		if a := c.aside[why]; a != nil {
			out = append(out, *a)
		}
	}
	return out
}
