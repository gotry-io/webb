package browser

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/gotry-io/webb/internal/failure"
)

// places are those for the pages that are open at a time. Two lines wait for one: the pages
// that somebody waits for, and those of crawls and monitors, of which there can be hundreds.
// While both wait, each gets every other place, so that neither waits for the whole of the
// other.
type places struct {
	asks chan struct{} // by a page that waits, to one that has a place to spare

	mu    sync.Mutex
	free  int // none while anyone waits
	lines [2][]chan struct{}
	last  int // the line that got a place last
}

// The lines.
const (
	awaited = iota
	others
)

func newPlaces(n int) *places { return &places{asks: make(chan struct{}), free: n, last: others} }

// take waits in a line for a place.
func (p *places) take(ctx context.Context, line int) error {
	if p.spare() {
		return nil
	}
	mine := make(chan struct{})
	p.mu.Lock()
	p.lines[line] = append(p.lines[line], mine)
	p.hand()
	p.mu.Unlock()
	for {
		select {
		case <-mine:
			return nil
		case p.asks <- struct{}{}: // it gives its place back
		case <-ctx.Done():
			p.mu.Lock()
			defer p.mu.Unlock()
			if at := slices.Index(p.lines[line], mine); at >= 0 {
				p.lines[line] = slices.Delete(p.lines[line], at, at+1)
			} else { // it got one just now
				p.free++
				p.hand()
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return failure.New(failure.Timeout, "the browser is busy with other pages")
			}
			return ctx.Err()
		}
	}
}

// spare takes a place when one is free.
func (p *places) spare() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.free == 0 {
		return false
	}
	p.free--
	return true
}

func (p *places) leave() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.free++
	p.hand()
}

// hand gives what is free to those that wait. p.mu is held.
func (p *places) hand() {
	for p.free > 0 && len(p.lines[awaited])+len(p.lines[others]) > 0 {
		line := 1 - p.last
		if len(p.lines[line]) == 0 {
			line = p.last
		}
		close(p.lines[line][0])
		p.lines[line] = p.lines[line][1:]
		p.last = line
		p.free--
	}
}
