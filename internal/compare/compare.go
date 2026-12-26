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
	At       time.Time `json:"at"` // when it was read
	Markdown string    `json:"markdown,omitzero"`
	Fields   Values    `json:"fields,omitzero"`
	Entries  []Entry   `json:"entries,omitzero"`
	// Screenshot is what it looked like.
	Screenshot *Screenshot `json:"screenshot,omitzero"`
}

// Values are values by name, each as JSON.
type Values = map[string]jsontext.Value

// An Entry is one of a list, told from the others by its key.
type Entry struct {
	Key    string `json:"key"`
	Fields Values `json:"fields"`
	// HeldBack is set in a difference, for an entry that nobody waits for.
	HeldBack bool `json:"held_back,omitzero"`
}

// Held is what a monitor holds of a page: what the page said when it was last told of,
// which is what a reader is shown, and what comparing has learned about the page.
type Held struct {
	Content
	Memory  Memory  `json:"memory,omitzero"`
	Awaited Awaited `json:"-"` // to be said before each comparison
}

// Awaited is what somebody said to wait for. When it comes and goes, that is no noise, and
// it is told each time.
type Awaited struct {
	Page   bool // the Markdown
	Fields []string
}

// Hold is what a monitor holds after its first reading of a page, or the first one with
// other options.
func Hold(c Content) Held {
	h := Held{Content: c}
	h.Memory.list(c.Entries, c.At)
	return h
}

// Remade is what is held when something else is made of the response it came from. What was
// learned about the page stays, and so does what it looked like, which no response shows.
func (h Held) Remade(c Content) Held {
	c.Screenshot = h.Screenshot
	h.Content = c
	h.Memory.list(c.Entries, c.At)
	return h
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
	// New are the new entries, all of them and whole.
	New []Entry
	// Aside is what differs and is not told, with the reason, for whoever asks.
	Aside []Aside
}

// Want puts the new entries that somebody waits for, by their places in New, first in the
// difference, and marks the others.
func (r *Result) Want(wanted []bool) {
	if r.Difference == nil {
		return
	}
	var first, others []Entry
	for i, e := range r.New {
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
	markdown   string   // to hold if the page changed
	clocks     []string // the fields in which only a clock differs
	difference Difference
	news       []Entry
	aside      map[Reason]*Aside
}

func newComparison(held Held, first Content, second *Content) *comparison {
	now := first.At
	if second != nil {
		now = second.At
	}
	c := &comparison{mind: held.Memory.at(now), held: held, first: first, second: second, markdown: first.Markdown, aside: map[Reason]*Aside{}}
	c.lines()
	if first.Fields != nil {
		c.fields()
	}
	if first.Entries != nil {
		c.entries()
	}
	if first.Screenshot != nil {
		c.pictures()
	}
	c.difference.list(c.news)
	return c
}

func (c *comparison) result() Result {
	r := Result{Verdict: Same, Held: c.held, Aside: c.asides()}
	r.Held.Memory = c.mind.result()
	if c.changed {
		r.Verdict, r.Difference, r.New = Changed, &c.difference, c.news
		// The time and what was read then go together: "3 hours ago" says something only
		// with both.
		r.Held.At, r.Held.Markdown = c.first.At, c.markdown
		for _, name := range c.clocks {
			r.Held.Fields[name] = c.first.Fields[name]
		}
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
		if !slices.Equal(keys(now), keys(second)) {
			first, said = now, agree(held, now, second)
			now = said.lines
		}
	}
	passed := c.first.At.Sub(c.held.At)
	hunks, clocks := differences(held, now, passed)
	for _, at := range clocks {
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
		c.difference.show(held, now, changes)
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
		if c.knows(idOf(old)) && c.knows(idOf(now)) {
			id := digest(idOf(now), "came")
			since := c.since(id)
			if !c.stood(since) && !slices.Contains(c.held.Awaited.Fields, name) {
				c.Waiting[id] = since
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

// entries finds the entries whose keys were never listed. One that only one reading has
// is left for the next check.
func (c *comparison) entries() {
	isOld := func(key string) bool { _, old := c.Keys[digest(0, key)]; return old }
	confirmed := map[string]bool{}
	if c.second != nil {
		for _, e := range c.second.Entries {
			confirmed[e.Key] = true
		}
	}
	var listed []Entry
	fresh := map[string]bool{}
	for _, e := range c.first.Entries {
		if isOld(e.Key) || fresh[e.Key] {
			listed = append(listed, e)
			continue
		}
		if c.second != nil && !confirmed[e.Key] {
			c.setAside(Unstable, Line{Op: Removed, Text: e.name()})
			continue
		}
		fresh[e.Key] = true
		listed = append(listed, e)
		c.changed = true
		c.news = append(c.news, e)
	}
	if c.second != nil {
		for _, e := range c.second.Entries {
			if !isOld(e.Key) && !fresh[e.Key] {
				c.setAside(Unstable, Line{Op: Added, Text: e.name()})
			}
		}
		if len(fresh) > 0 {
			c.held.Entries = listed
		}
	}
	c.list(listed, c.first.At)
}

// list notes when the keys of entries were last listed.
func (m *Memory) list(entries []Entry, at time.Time) {
	if len(entries) == 0 {
		return
	}
	keys := maps.Clone(m.Keys)
	if keys == nil {
		keys = make(map[uint64]int64, len(entries))
	}
	now := at.Unix()
	for _, e := range entries {
		keys[digest(0, e.Key)] = now
	}
	newest(keys, len(entries)+maxKeys)
	m.Keys = keys
}
