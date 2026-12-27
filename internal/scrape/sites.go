package scrape

import (
	"slices"
	"sync"
)

const (
	proven = 5  // pages that are the same both ways show that others like them need no Chromium
	spot   = 10 // of these, one in this many is still read both ways
	near   = 50 // pages are the same when their text differs by less than one part in this many

	mostTraits   = 100_000 // remembered in one crawl, about 10 MB; a page with others is read both ways
	longestTrait = 200
)

// Sites is what a crawl learns while it runs: which pages of a site are whole without their
// scripts (docs/adr/0009-read-both-ways.md). A nil one learns nothing.
//
// A site has several kinds of page, and what holds for its articles does not for the reference
// that a script writes. So a page is taken for one of those known only when it is built of
// nothing that none of them had.
type Sites struct {
	mu    sync.Mutex
	hosts map[string]*habit
	held  int // traits of all hosts
}

type habit struct {
	same    int             // pages, since the last that differed for no reason to be seen
	skipped int             // pages read plainly since the last comparison
	traits  map[string]bool // of the pages that were the same
}

// NewSites returns a Sites that knows none.
func NewSites() *Sites { return &Sites{hosts: map[string]*habit{}} }

// proven reports whether pages of a host have been whole without their scripts, so that its
// next one may be read plainly.
func (s *Sites) proven(host string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.hosts[host]
	return h != nil && h.same >= proven
}

// whole reports whether a page of a host that is built of these traits needs no Chromium.
func (s *Sites) whole(host string, traits []string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.hosts[host]
	if h == nil || h.same < proven || !h.knows(traits) {
		return false
	}
	if h.skipped == spot-1 {
		h.skipped = 0
		return false
	}
	h.skipped++
	return true
}

func (h *habit) knows(traits []string) bool {
	return !slices.ContainsFunc(traits, func(t string) bool { return !h.traits[t] })
}

// alike reports whether two readings hold about as many letters.
func alike(plain, shown int) bool {
	return max(plain, shown)-min(plain, shown) < max(plain, shown)/near+1
}

// compared takes whether a page read both ways was the same.
func (s *Sites) compared(host string, traits []string, same bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.hosts[host]
	switch {
	case same:
		if h == nil {
			h = &habit{traits: map[string]bool{}}
			s.hosts[host] = h
		}
		h.same++
		for _, t := range traits {
			if s.held < mostTraits && len(t) <= longestTrait && !h.traits[t] {
				h.traits[t] = true
				s.held++
			}
		}
	case h != nil && h.knows(traits):
		// Nothing told it from those that were whole.
		s.held -= len(h.traits)
		delete(s.hosts, host)
	}
}
