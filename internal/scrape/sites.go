package scrape

import "sync"

const (
	proven = 5  // pages in a row that are the same both ways show that a site needs no Chromium
	spot   = 10 // of its next ones, one in this many is still read both ways
	near   = 50 // pages are the same when their text differs by less than one part in this many
)

// Sites is what a crawl learns while it runs: which sites' pages are whole
// without their scripts (docs/adr/0009-read-both-ways.md). A nil one learns nothing.
type Sites struct {
	mu    sync.Mutex
	hosts map[string]*habit
}

type habit struct {
	same    int // pages in a row
	skipped int // pages read plainly since the last comparison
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

// whole reports whether the next page of a host may be read plainly.
func (s *Sites) whole(host string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.hosts[host]
	if h == nil || h.same < proven {
		return false
	}
	if h.skipped == spot-1 {
		h.skipped = 0
		return false
	}
	h.skipped++
	return true
}

// alike reports whether two readings hold about as many letters.
func alike(plain, shown int) bool {
	return max(plain, shown)-min(plain, shown) < max(plain, shown)/near+1
}

// compared takes whether a page read both ways was the same.
func (s *Sites) compared(host string, same bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.hosts[host]
	if h == nil {
		h = &habit{}
		s.hosts[host] = h
	}
	if same {
		h.same++
	} else {
		h.same = 0
	}
}
