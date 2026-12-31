// Package compare decides whether a page a monitor watches has changed, and what the
// difference is (docs/design/monitoring.md, What is compared; docs/adr/0008).
//
// A monitor holds what a page said when it last told of it. A new reading that says the
// same settles the check. One that differs asks for a second, and what both say is the
// change. The package knows only what it is given: it makes no requests, reads no clock
// and stores nothing.
package compare

import (
	"bytes"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"time"
)

// MaxMarkdown is how much Markdown may be compared, in bytes. In lines of a character it
// takes 80 times as much while it is.
const MaxMarkdown = 10 << 20

// Content is what a page said, in the forms it is compared in: its Markdown, its fields,
// its entries and its looks, each where it is asked for. Fields and entries for which there are
// rules are not nil, even when they are empty.
type Content struct {
	At       time.Time `json:"read_at"`
	Markdown string    `json:"markdown,omitzero"`
	Fields   Values    `json:"fields,omitzero"`
	Entries  []Entry   `json:"entries,omitzero"`
	// Screenshot is what it looked like.
	Screenshot *Screenshot `json:"screenshot,omitzero"`
	// Proxy is the one of several that it was read through.
	Proxy string `json:"proxy,omitzero"`
	// Bare is whether this is a reading of what the server sent, of a page of which Chromium
	// showed much less. What the page's scripts add may be missing in it.
	Bare bool `json:"-"`
}

// Values are values by name, each as JSON.
type Values = map[string]jsontext.Value

// Held is what a monitor holds of a page: what the page said when it was last told of,
// which is what a reader is shown, and what comparing has learned about the page.
type Held struct {
	Content
	Memory Memory `json:"memory,omitzero"`
	// Source is what the last reading said when the page was last told of, where that is not
	// what is held: of two that differ, what is held is what they say together. The response
	// that a monitor keeps is that reading's.
	Source *Content `json:"source,omitzero"`
	// Served is whether a bare reading had all that is held, so that what the next one lacks
	// is gone.
	Served  bool    `json:"served,omitzero"`
	Awaited Awaited `json:"-"` // to be said before each comparison
}

// Awaited is what somebody said to wait for. When it comes and goes, that is no noise, and
// it is told each time.
type Awaited struct {
	Page    bool // the Markdown
	Fields  []string
	Entries Watcher // nil when all that is told of a list is its new entries
}

// Hold is what a monitor holds after its first reading of a page, or the first one with
// other options.
func Hold(c Content) Held {
	h := Held{Content: c, Served: c.Bare}
	h.Memory.list(c.Entries, c.At)
	return h
}

// By takes note of the proxy, of several, that the last reading came through, and has the
// difference say so when what it is compared with came through another.
func (r *Result) By(proxy, before string) {
	r.Held.Proxy = proxy
	if r.Difference != nil && proxy != before && proxy != "" && before != "" {
		r.Difference.Proxy = &Proxies{before, proxy}
	}
}

// A Verdict is what a reading, or two, say about a page.
type Verdict string

const (
	Same    Verdict = "same"
	Unsure  Verdict = "unsure" // it is to be read once more
	Changed Verdict = "changed"
)

// A Result is what comparing a page came to.
type Result struct {
	Verdict Verdict
	// Held is what to hold from now on. It is to be stored after every check, also of a
	// page that is the same: what goes back and forth is known by it.
	Held Held
	// Difference is what changed, nil unless the verdict is Changed.
	Difference *Difference
	// Entries are those of which something is told, all of them and whole: the new ones,
	// those that changed and those that are gone.
	Entries []Entry
	// Edits are the lines of the Markdown that the difference tells of, all of them and
	// whole.
	Edits []Edit
	// Aside is what differs and is not told, with the reason, for whoever asks.
	Aside []Aside
}

// Want puts the entries that somebody waits for, by their places in Entries, first in the
// difference, and marks the others.
func (r *Result) Want(wanted []bool) {
	if r.Difference == nil {
		return
	}
	var first, others []Entry
	for i, e := range r.Entries {
		if wanted[i] {
			first = append(first, e)
			continue
		}
		e.HeldBack = true
		others = append(others, e)
	}
	r.Difference.list(append(first, others...))
}

// Check compares a reading with what is held. The verdict is Same, or Unsure where the
// page is to be read again for Confirm.
func Check(held Held, first Content) Result {
	c := newComparison(held, first, nil)
	if c.changed {
		return Result{Verdict: Unsure, Held: held, Aside: c.asides()}
	}
	return c.result()
}

// Confirm compares two readings with what is held. The verdict is Changed for what both
// say, or Same where they agree on nothing new.
func Confirm(held Held, first, second Content) Result {
	return newComparison(held, first, &second).result()
}

// A comparison is one of what is held with one reading or two.
type comparison struct {
	*mind
	held       Held // becomes what to hold
	first      Content
	second     *Content
	changed    bool
	bare       bool     // what a reading lacks may be there all the same
	lacks      bool     // something waits for that reason
	markdown   string   // to hold if the page changed
	clocks     []string // the fields in which only a clock differs
	difference Difference
	listing    []Entry // to hold if the page changed
	entries    []Entry // of which something is told
	edits      []Edit
	aside      map[Reason]*Aside
}

func newComparison(held Held, first Content, second *Content) *comparison {
	now := first.At
	if second != nil {
		now = second.At
	}
	c := &comparison{mind: held.Memory.at(now), held: held, first: first, second: second, markdown: first.Markdown, aside: map[Reason]*Aside{}}
	c.bare = !held.Served && (first.Bare || second != nil && second.Bare)
	c.lines()
	if first.Fields != nil {
		c.fields()
	}
	if first.Entries != nil {
		c.listed()
	}
	if first.Screenshot != nil {
		c.pictures()
	}
	c.difference.list(c.entries)
	return c
}

func (c *comparison) result() Result {
	r := Result{Verdict: Same, Held: c.held, Aside: c.asides()}
	r.Held.Memory = c.mind.result()
	if c.changed {
		r.Verdict, r.Difference, r.Entries, r.Edits = Changed, &c.difference, c.entries, c.edits
		// The time and what was read then go together: "3 hours ago" says something only
		// with both.
		r.Held.At, r.Held.Markdown, r.Held.Entries = c.first.At, c.markdown, c.listing
		for _, name := range c.clocks {
			r.Held.Fields[name] = c.first.Fields[name]
		}
		r.Held.Source = nil
		if c.second != nil {
			r.Held.from(*c.second)
		}
		r.Held.Served = false
	}
	if c.first.Bare && (c.second == nil || c.second.Bare) && !c.lacks {
		r.Held.Served = true
	}
	return r
}

// lines compares the Markdown.
func (c *comparison) lines() {
	if c.second == nil && c.first.Markdown == c.held.Markdown {
		return
	}
	names := table{}
	held, now := names.lines(c.held.Markdown), names.lines(c.first.Markdown)
	var said agreement
	var first, second []line
	if c.second != nil {
		second = names.lines(c.second.Markdown)
	}
	ownStamps(names, held, now, second)
	if c.bare {
		now, second = c.filled(held, now, second)
	}
	if c.second != nil {
		if !slices.Equal(keys(now), keys(second)) {
			first, said = now, agree(held, now, second)
			now = said.lines
		}
	}
	passed := c.first.At.Sub(c.held.At)
	hunks, clocks := differences(held, now, passed)
	hunks, aged := ages(held, now, hunks, passed)
	for _, at := range append(clocks, aged...) {
		c.setAside(Clock, Line{Op: Kept, Text: now[at[1]].text})
	}
	if len(hunks) == 0 && first == nil {
		return
	}
	j := &judge{c.mind, held, now, places(held), places(now), marks(held), marks(now), passed, c.held.Awaited.Page}
	if first != nil {
		j.remember(first, second, said)
		rest, _ := differences(now, second, 0)
		for _, h := range rest {
			c.setAsideLines(Unstable, now[h.a0:h.a1], second[h.b0:h.b1])
		}
	}
	changes := j.changes(hunks)
	for i := range changes {
		c.leftOut(j, &changes[i])
	}
	c.markdown = join(apply(held, now, changes))
	if slices.ContainsFunc(changes, func(ch change) bool { return ch.fate == told }) {
		c.changed = true
		c.edits = c.difference.show(held, now, changes)
	}
}

// apply is the text to hold: what the page says now, but for the stretches that wait,
// which are as they were held.
func apply(held, now []line, changes []change) []line {
	out := make([]line, 0, len(now))
	j := 0
	for _, c := range changes {
		out = append(out, now[j:c.b0]...)
		if c.fate == waits {
			out = append(out, held[c.a0:c.a1]...)
		} else {
			out = append(out, now[c.b0:c.b1]...)
		}
		j = c.b1
	}
	return append(out, now[j:]...)
}

// leftOut sets aside the lines of a change that are not told.
func (c *comparison) leftOut(j *judge, ch *change) {
	for i, m := range ch.came {
		if m == moved {
			c.setAside(Order, Line{Op: Moved, Text: j.now[ch.b0+i].text})
		}
	}
	if ch.fate != waits {
		return
	}
	for _, id := range j.tracked(ch) {
		c.setAside(Waiting).since(j.Waiting[id])
	}
	pick := func(of []line, states []state, which state) (out []line) {
		for i, m := range states {
			if m == which {
				out = append(out, of[i])
			}
		}
		return out
	}
	gone, came := j.held[ch.a0:ch.a1], j.now[ch.b0:ch.b1]
	c.setAsideLines(Waiting, pick(gone, ch.gone, known), pick(came, ch.came, known))
	c.setAsideLines(Counter, pick(gone, ch.gone, counts), pick(came, ch.came, counts))
	c.setAsideLines(Address, pick(gone, ch.gone, leads), pick(came, ch.came, leads))
}

func (c *comparison) fields() {
	fields := maps.Clone(c.held.Fields)
	for _, name := range slices.Sorted(maps.Keys(c.first.Fields)) {
		was, isHeld := c.held.Fields[name]
		is := c.first.Fields[name]
		if !isHeld {
			if fields == nil {
				fields = Values{}
			}
			fields[name] = is // it was not asked for before
			continue
		}
		old, now := canonical(was), canonical(is)
		if sameTime(was, is, c.first.At.Sub(c.held.At)) {
			c.setAside(Clock, fieldLine(Kept, name, now))
			c.clocks = append(c.clocks, name)
			continue
		}
		idOf := func(value string) uint64 { return digest(digest(0, "field "+name), value) }
		if c.second != nil {
			again := c.second.Fields[name]
			if other := canonical(again); other != now && !sameTime(is, again, c.second.At.Sub(c.first.At)) {
				if old == now || old == other {
					c.went(idOf(now), idOf(other))
				} else {
					c.mark(idOf(now), idOf(other)) // it is another one each time
				}
				c.setAside(Unstable, fieldLine(Removed, name, now), fieldLine(Added, name, other))
				continue
			}
		}
		if old == now {
			continue
		}
		lacks := c.bare && now == "null"
		if lacks || c.knows(idOf(old)) && c.knows(idOf(now)) {
			id := digest(idOf(now), "came")
			since := c.since(id)
			if !c.stood(since) && (lacks || !slices.Contains(c.held.Awaited.Fields, name)) {
				c.Waiting[id], c.lacks = since, c.lacks || lacks
				c.setAside(Waiting, fieldLine(Removed, name, old), fieldLine(Added, name, now)).since(since)
				continue
			}
		}
		c.changed = true
		c.went(idOf(old))
		fields[name] = is
		c.difference.field(name, was, is)
	}
	maps.DeleteFunc(fields, func(name string, _ jsontext.Value) bool {
		_, asked := c.first.Fields[name]
		return !asked
	})
	c.held.Fields = fields
}

// SameValue reports whether a value says what another one said so long before: it is the
// same, or it names the same moment in other words.
func SameValue(was, is jsontext.Value, passed time.Duration) bool {
	return bytes.Equal(was, is) || canonical(was) == canonical(is) || sameTime(was, is, passed)
}

// canonical is a value in the one form it is compared in. What was not there is null.
func canonical(v jsontext.Value) string {
	if len(v) == 0 {
		return "null"
	}
	v = bytes.Clone(v)
	if err := v.Canonicalize(); err != nil {
		return string(v) // no JSON is the same as itself only
	}
	return string(v)
}
