package compare

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

const (
	// A page that says again what it said before is told so once it has stayed so for a
	// day: 24 hours, less what two daily checks may lie closer together.
	stands = 23 * time.Hour
	// What came and went is forgotten when it did not for so long. A page that is read once
	// a week tells each change at once.
	remembered = 7 * day

	maxSeen    = 10_000  // lines and values
	maxKeys    = 100_000 // of entries that are not listed any more
	maxTracked = 64      // lines of a stretch that waits
)

// Memory is what comparing has learned about a page. It holds digests, which are of use to
// this package only, with times in seconds.
type Memory struct {
	// Seen are the lines and values that went once, those that come and go, and the words
	// that never stay, each with the time it last did.
	Seen map[uint64]int64 `json:"seen,omitzero"`
	// Waiting are those that the page shows and that are not told yet, since when it does.
	Waiting map[uint64]int64 `json:"waiting,omitzero"`
	// Keys are those of all entries there were, with the time each was last listed.
	Keys map[uint64]int64 `json:"keys,omitzero"`
	// Places are those of the picture whose looks come and go.
	Places []Unsettled `json:"places,omitzero"`
}

// A mind is a memory in use at one time.
type mind struct {
	Memory
	now     int64
	waiting map[uint64]int64 // as it was
}

func (m Memory) at(now time.Time) *mind {
	seen := maps.Clone(m.Seen)
	if seen == nil {
		seen = map[uint64]int64{}
	}
	return &mind{Memory{Seen: seen, Waiting: map[uint64]int64{}, Keys: m.Keys, Places: slices.Clone(m.Places)}, now.Unix(), m.Waiting}
}

// fresh says whether a time is one to remember. One to come was taken from a clock that
// was ahead.
func (m *mind) fresh(at int64) bool {
	return at <= m.now && m.now-at < int64(remembered/time.Second)
}

// knows says whether something comes and goes, as it does again now.
func (m *mind) knows(id uint64) bool {
	at, ok := m.Seen[id]
	if !ok || !m.fresh(at) {
		return false
	}
	m.Seen[id] = m.now
	return true
}

func (m *mind) mark(ids ...uint64) {
	for _, id := range ids {
		m.Seen[id] = m.now
	}
}

// went notes that something was there and then not, in one check and the next or in two
// readings of one. Once is what every change looks like, also one that a site's servers
// take over one by one. What goes in a second check comes and goes.
func (m *mind) went(ids ...uint64) {
	for _, id := range ids {
		once := digest(id, "went")
		if at, ok := m.Seen[once]; ok && m.fresh(at) && at != m.now {
			m.mark(id)
		}
		m.mark(once)
	}
}

// since is when something that is not told was first there, without a check since that
// did not find it.
func (m *mind) since(id uint64) int64 {
	if at, ok := m.waiting[id]; ok {
		return min(at, m.now)
	}
	return m.now
}

func (m *mind) stood(since int64) bool { return m.now-since >= int64(stands/time.Second) }

// result is the memory to keep.
func (m *mind) result() Memory {
	maps.DeleteFunc(m.Seen, func(_ uint64, at int64) bool { return !m.fresh(at) })
	newest(m.Seen, maxSeen)
	m.settle()
	out := m.Memory
	if len(out.Seen) == 0 {
		out.Seen = nil
	}
	if len(out.Waiting) == 0 {
		out.Waiting = nil
	}
	return out
}

// newest leaves at most so many in a map from things to when they last were.
func newest(of map[uint64]int64, most int) {
	if len(of) <= most {
		return
	}
	ids := slices.SortedFunc(maps.Keys(of), func(a, b uint64) int {
		return cmp.Or(cmp.Compare(of[b], of[a]), cmp.Compare(a, b))
	})
	for _, id := range ids[most:] {
		delete(of, id)
	}
}
