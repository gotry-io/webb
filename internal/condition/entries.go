package condition

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/compare"
)

// Of the entries that left a list, what the last ones said is known, so that one which
// comes and goes is not told of each time.
const (
	maxGone     = 10_000
	maxGoneText = 1 << 20 // bytes of names and values
)

// A known is what conditions know of an entry: what it said when one of them turned last,
// or when it was first held. An entry of which that is what is held needs none.
type known struct {
	At     time.Time      `json:"at"`
	Fields compare.Values `json:"fields"` // those that conditions are about
	// Marks are for each condition those of a state, where they are not among Fields.
	Marks map[string][]jsontext.Value `json:"marks,omitzero"`
	Left  int64                       `json:"left,omitzero"` // since when it is not listed, 0 while it is
}

// A list looks at the entries of a page for the conditions that are about entries.
type list struct {
	ctx   context.Context
	all   Conditions // the others have no place here
	texts []string   // of them
	about []string   // the fields they are about
	every bool       // they are about all
	known map[uint64]known
}

// list is nil when no condition is about entries. Conditions that others were asked before
// begin with what is held.
func (c Conditions) list(ctx context.Context, m Memory) *list {
	l := &list{ctx: ctx}
	for _, one := range c {
		if !one.ofEntries {
			continue
		}
		l.all, l.texts = append(l.all, one), append(l.texts, one.text)
		for _, s := range one.all {
			if l.every = l.every || s.entry && s.verb == changes; !s.entry {
				l.about = append(l.about, s.name)
			}
		}
	}
	if l.all == nil {
		return nil
	}
	if slices.Equal(l.texts, m.Asked) {
		l.known = m.Entries
	}
	return l
}

// of are the values of an entry that the conditions are about.
func (l *list) of(e *compare.Entry) compare.Values {
	if l.every {
		return e.Fields
	}
	out := make(compare.Values, len(l.about))
	for _, name := range l.about {
		if v, ok := e.Fields[name]; ok {
			out[name] = v
		}
	}
	return out
}

// before is what is known of an entry, which is held as it was at a time, or nil.
func (l *list) before(id uint64, held *compare.Entry, since time.Time) (known, bool) {
	k, ok := l.known[id]
	if !ok && held != nil {
		k = known{At: since, Fields: l.of(held)}
	}
	return k, ok || held != nil
}

// was are the values that are others now.
func (l *list) was(k known, e *compare.Entry, at time.Time) compare.Values {
	out, now := compare.Values{}, l.of(e)
	for name := range eithers(now, k.Fields) {
		if was := k.Fields[name]; !compare.SameValue(was, now[name], at.Sub(k.At)) {
			if out[name] = was; len(was) == 0 {
				out[name] = jsontext.Value("null")
			}
		}
	}
	return out
}

// eithers are the names of the values that one or the other holds.
func eithers(a, b compare.Values) iter.Seq[string] {
	return func(yield func(string) bool) {
		for name := range a {
			if !yield(name) {
				return
			}
		}
		for name := range b {
			if _, both := a[name]; !both && !yield(name) {
				return
			}
		}
	}
}

// Look says what became of an entry (compare.Watcher). What turns is what a condition says
// of it, or the number that one counts from.
func (l *list) Look(held *compare.Entry, since time.Time, now compare.Entry, at time.Time) compare.Look {
	k, ok := l.before(now.ID(), held, since)
	out := compare.Look{Known: ok}
	if !ok {
		return out
	}
	if out.Was = l.was(k, &now, at); len(out.Was) == 0 {
		return out
	}
	now.Op = compare.Turned
	if stands := l.stands(k, &now, at); stands != l.stands(k, k.entry(now.Key), k.At) {
		out.Turned = "now " + stands
	}
	return out
}

// Misses reports whether a condition asks for an entry that is gone (compare.Watcher).
func (l *list) Misses(held compare.Entry, since time.Time) bool {
	k, _ := l.before(held.ID(), &held, since)
	held.Op = compare.Gone
	return l.stands(k, &held, since) != ""
}

// entry is one as it was known.
func (k known) entry(key string) *compare.Entry {
	return &compare.Entry{Key: key, Fields: k.Fields, Op: compare.Turned}
}

// stands says in a text what the conditions say of an entry, "" when none is so. Two
// entries that say the same of it stand alike.
func (l *list) stands(k known, e *compare.Entry, at time.Time) string {
	var b strings.Builder
	add := func(parts ...string) {
		for _, p := range parts {
			b.WriteString(strconv.Quote(p))
		}
	}
	for i, c := range l.all {
		place := strconv.Itoa(i)
		is, _ := c.ofEntry(l.ctx, k, e, at)
		if is != no {
			add(place, is.String())
		}
		for j := range c.all {
			s := &c.all[j]
			switch {
			case s.moves():
				// The number to count from moves, whatever the other statements say.
				if n, mark := s.numberOf(value(e.Fields, s.name)), s.numberOf(k.mark(c, j)); n != nil && (mark == nil || s.beyond(n, mark)) {
					add(place, "from", n.RatString())
				}
			case s.verb == changes && is != no:
				for _, name := range slices.Sorted(maps.Keys(e.Fields)) {
					if s.entry || s.name == name {
						add(name, string(e.Fields[name]))
					}
				}
			}
		}
	}
	if l.ctx.Err() != nil {
		// Whoever judges it next finds that there is too much of it.
		for _, name := range slices.Sorted(maps.Keys(e.Fields)) {
			add(name, string(e.Fields[name]))
		}
	}
	return b.String()
}

// mark is the value that a statement's number moves from: the highest of the entry since
// its condition was met, or the lowest.
func (k known) mark(c *condition, statement int) jsontext.Value {
	if marks := k.Marks[c.text]; statement < len(marks) {
		if v := given(marks[statement]); v != nil {
			return v
		}
	}
	return value(k.Fields, c.all[statement].name)
}

// ofEntry says whether the condition is so of an entry, of which it is known what it said.
func (c *condition) ofEntry(ctx context.Context, k known, e *compare.Entry, at time.Time) (is answer, why string) {
	if e.Op == compare.Gone && !slices.ContainsFunc(c.all, func(s statement) bool { return s.verb == leaves }) {
		return no, ""
	}
	return c.ask(func(i int, s *statement) (answer, string) {
		v := value(e.Fields, s.name)
		switch {
		case s.verb == appears:
			return whether(e.Op == compare.Came)
		case s.verb == leaves:
			return whether(e.Op == compare.Gone)
		case e.Op != compare.Turned && (s.verb == changes || s.moves()):
			return no, ""
		case s.verb == changes:
			for name := range eithers(e.Fields, k.Fields) {
				if (s.entry || s.name == name) && !compare.SameValue(k.Fields[name], e.Fields[name], at.Sub(k.At)) {
					return yes, ""
				}
			}
			return no, ""
		case s.numeric() && v == nil && e.Op == compare.Turned && value(k.Fields, s.name) != nil:
			return unclear, nothingThere(s.name)
		}
		return s.of(ctx, v, nil, k.mark(c, i))
	})
}

// judge says which of a page's entries meet each condition about entries, those of which
// something is told, and what is to be known of them next time.
func (l *list) judge(r Reading) (findings map[*condition]Finding, wanted []bool, next map[uint64]known) {
	findings, wanted, next = map[*condition]Finding{}, make([]bool, len(r.Entries)), map[uint64]known{}
	var before compare.Content
	if r.Before != nil {
		before = *r.Before
	}
	held, listed := byID(before.Entries), byID(r.Now.Entries)
	was := make([]known, len(r.Entries))
	marks := make([]map[string][]jsontext.Value, len(r.Entries))
	for i := range r.Entries {
		if e := &r.Entries[i]; e.Op == compare.Turned || e.Op == compare.Gone {
			was[i], _ = l.before(e.ID(), held[e.ID()], before.At)
		}
	}
	for _, c := range l.all {
		f := Finding{Condition: c.text}
		for i := range r.Entries {
			e := &r.Entries[i]
			is, why := c.ofEntry(l.ctx, was[i], e, r.Now.At)
			if e.Op == compare.Turned {
				if then, _ := c.ofEntry(l.ctx, was[i], was[i].entry(e.Key), was[i].At); then == is && l.ctx.Err() == nil {
					is = no // it was so already, which was told
				}
				if from := c.from(was[i], e, is == yes); from != nil {
					if marks[i] == nil {
						marks[i] = map[string][]jsontext.Value{}
					}
					marks[i][c.text] = from
				}
			}
			switch is {
			case yes:
				f.Met = true
				f.EntryCount++
			case unclear:
				f.Unclear = cmp.Or(f.Unclear, why)
			}
			wanted[i] = wanted[i] || is != no
		}
		findings[c] = f
	}

	done := map[uint64]bool{}
	for i := range r.Entries {
		e := &r.Entries[i]
		done[e.ID()] = true
		if marks[i] != nil {
			next[e.ID()] = known{At: r.Now.At, Fields: l.of(e), Marks: marks[i]}
		}
	}
	keep := func(id uint64, held *compare.Entry) {
		if done[id] {
			return
		}
		done[id] = true
		k, _ := l.before(id, held, before.At)
		now := listed[id]
		switch {
		case now == nil && k.Left == 0:
			k.Left = r.Now.At.Unix()
		case now != nil:
			k.Left = 0
			if k.Marks == nil && len(l.was(k, now, r.Now.At)) == 0 {
				return // what is held says it
			}
		}
		next[id] = k
	}
	for id, e := range held {
		keep(id, e)
	}
	for id := range l.known {
		keep(id, nil)
	}
	return findings, wanted, forget(next)
}

// from are the values that the condition's numbers move from after an entry turned, nil
// when these are what the entry says now.
func (c *condition) from(k known, e *compare.Entry, met bool) []jsontext.Value {
	marks, others := make([]jsontext.Value, len(c.all)), false
	for i := range c.all {
		s := &c.all[i]
		if !s.moves() {
			continue
		}
		now, mark := value(e.Fields, s.name), k.mark(c, i)
		if n, from := s.numberOf(now), s.numberOf(mark); from == nil || n != nil && (met || s.beyond(n, from)) {
			mark = now
		}
		marks[i] = mark
		others = others || string(mark) != string(now)
	}
	if !others {
		return nil
	}
	return marks
}

// forget leaves out the entries that left first, where there are too many.
func forget(of map[uint64]known) map[uint64]known {
	var gone []uint64
	for id, k := range of {
		if k.Left != 0 {
			gone = append(gone, id)
		}
	}
	slices.SortFunc(gone, func(a, b uint64) int { return cmp.Or(cmp.Compare(of[b].Left, of[a].Left), cmp.Compare(a, b)) })
	size := 0
	for i, id := range gone {
		for name, v := range of[id].Fields {
			size += len(name) + len(v)
		}
		if i >= maxGone || size > maxGoneText {
			delete(of, id)
		}
	}
	if len(of) == 0 {
		return nil
	}
	return of
}

// byID are entries by what tells them apart, the first of those that share a key.
func byID(entries []compare.Entry) map[uint64]*compare.Entry {
	out := make(map[uint64]*compare.Entry, len(entries))
	for i := range entries {
		if id := entries[i].ID(); out[id] == nil {
			out[id] = &entries[i]
		}
	}
	return out
}
