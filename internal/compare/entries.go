package compare

import (
	"bytes"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"time"
)

// An Entry is one of a list, told from the others by its key.
type Entry struct {
	Key    string `json:"key"`
	Fields Values `json:"fields"`

	// What a difference says of it: whether it came, is another one or is gone, and of one
	// that is another the values waited for that are others now, as they were.
	Op     Fate   `json:"op,omitzero"`
	Before Values `json:"before,omitzero"`
	// HeldBack is set for an entry that nobody waits for.
	HeldBack bool `json:"held_back,omitzero"`
}

// A Fate says what became of an entry.
type Fate string

const (
	Came   Fate = "added"
	Turned Fate = "changed"
	Gone   Fate = "removed"
)

// ID tells the entry from the others of its list, and is short.
func (e Entry) ID() uint64 { return digest(0, e.Key) }

// A Watcher is somebody who waits for more of a list than its new entries
// (docs/design/monitoring.md, Entries of a list).
type Watcher interface {
	// Look says what became of an entry until a time, beside what was known of it. held is
	// the entry as it was held at a time, nil when it was not.
	Look(held *Entry, since time.Time, now Entry, at time.Time) Look
	// Misses reports whether an entry that was held and is not listed any more is to be told.
	Misses(held Entry, since time.Time) bool
}

// A Look is what became of an entry for who watches.
type Look struct {
	Known  bool   // it is known what it said before
	Turned string // what turned, "" for nothing; two readings that show the same turn alike
	Was    Values // the values waited for that are others now, as they were
}

// byKey are entries by their keys, the first of those that share one.
func byKey(entries []Entry) map[string]*Entry {
	out := make(map[string]*Entry, len(entries))
	for i := range entries {
		if out[entries[i].Key] == nil {
			out[entries[i].Key] = &entries[i]
		}
	}
	return out
}

// SameEntries reports whether two lists say the same of each entry that is in both.
func SameEntries(a, b []Entry) bool {
	others := byKey(b)
	for key, e := range byKey(a) {
		other := others[key]
		if other != nil && !maps.EqualFunc(e.Fields, other.Fields, func(v, w jsontext.Value) bool { return bytes.Equal(v, w) }) {
			return false
		}
	}
	return true
}

// listed finds the entries whose keys were never listed, and what somebody waits for of
// the others. What only one reading shows is left for the next check.
func (c *comparison) listed() {
	watcher, since := c.held.Awaited.Entries, c.held.At
	var held, again map[string]*Entry
	if watcher != nil {
		held = byKey(c.held.Entries)
	}
	if c.second != nil {
		again = byKey(c.second.Entries)
	}
	var came, turned, gone []Entry
	told := func(to *[]Entry, e Entry, op Fate) {
		e.Op = op
		*to = append(*to, e)
		c.changed = true
	}
	c.listing = make([]Entry, 0, len(c.first.Entries))
	seen := make(map[string]bool, len(c.first.Entries)) // and whether it is one to hold
	for _, e := range c.first.Entries {
		if holds, again := seen[e.Key]; again {
			if holds {
				c.listing = append(c.listing, e)
			}
			continue
		}
		_, old := c.Keys[e.ID()]
		var now, then Look
		if old && watcher != nil {
			now = watcher.Look(held[e.Key], since, e, c.first.At)
			old = now.Known
		}
		second := again[e.Key]
		if old && watcher != nil && second != nil {
			then = watcher.Look(held[e.Key], since, *second, c.second.At)
		}
		switch {
		case !old && c.second != nil && second == nil:
			c.setAside(Unstable, Line{Op: Removed, Text: e.name()})
			seen[e.Key] = false
			continue
		case !old:
			told(&came, e, Came)
		case c.second != nil && now.Turned != then.Turned:
			c.setAside(Unstable, Line{Op: Removed, Text: e.brief(now, then)})
			if second != nil {
				c.setAside(Unstable, Line{Op: Added, Text: second.brief(now, then)})
			}
			if known := held[e.Key]; known != nil {
				e = *known
			}
		case now.Turned != "":
			changed := e
			changed.Before = now.Was
			told(&turned, changed, Turned)
		}
		seen[e.Key] = true
		c.listing = append(c.listing, e)
	}
	if c.second != nil {
		for _, e := range c.second.Entries {
			_, old := c.Keys[e.ID()]
			if _, both := seen[e.Key]; !old && !both {
				c.setAside(Unstable, Line{Op: Added, Text: e.name()})
			}
		}
	}
	if watcher != nil {
		for i, e := range c.held.Entries {
			_, there := seen[e.Key]
			switch {
			case there || held[e.Key] != &c.held.Entries[i] || !watcher.Misses(e, since):
			case again[e.Key] != nil:
				c.setAside(Unstable, Line{Op: Added, Text: e.name()})
				c.listing = append(c.listing, e)
			case c.bare && !c.stood(c.since(digest(e.ID(), "gone"))):
				id := digest(e.ID(), "gone")
				c.Waiting[id], c.lacks = c.since(id), true
				c.setAside(Waiting, Line{Op: Removed, Text: e.name()}).since(c.Waiting[id])
				c.listing = append(c.listing, e)
			default:
				told(&gone, e, Gone)
			}
		}
	}
	c.entries = slices.Concat(came, turned, gone)
	c.list(c.listing, c.first.At)
	c.forget(gone)
}

// brief is an entry on a line with the values that two looks at it saw change.
func (e Entry) brief(looks ...Look) string {
	names := map[string]bool{}
	for _, l := range looks {
		for name := range l.Was {
			names[name] = true
		}
	}
	var said []string
	for _, name := range slices.Sorted(maps.Keys(names)) {
		said = append(said, name+" "+ValueText(e.Fields[name]))
	}
	return strings.TrimSuffix(e.name()+": "+strings.Join(said, ", "), ": ")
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
		keys[e.ID()] = now
	}
	newest(keys, len(entries)+maxKeys)
	m.Keys = keys
}

// forget has entries be new when they come back.
func (m *Memory) forget(entries []Entry) {
	if len(entries) == 0 {
		return
	}
	m.Keys = maps.Clone(m.Keys)
	for _, e := range entries {
		delete(m.Keys, e.ID())
	}
}
