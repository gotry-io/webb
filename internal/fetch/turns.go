package fetch

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

// turns space the requests to each host by one way out.
type turns struct {
	clock   clock.Clock
	spacing time.Duration

	mu    sync.Mutex
	hosts map[string]*turn
}

func newTurns(c clock.Clock, spacing time.Duration) *turns {
	return &turns{clock: c, spacing: spacing, hosts: map[string]*turn{}}
}

// A turn is a host's: when it may be asked next, until when it asked to be left alone, and
// who waits for it.
type turn struct {
	next, held time.Time
	line       []chan struct{} // each is told when it is the first, and when the host is held
}

// free is when the first in line may ask the host.
func (h *turn) free() time.Time {
	if h.held.After(h.next) {
		return h.held
	}
	return h.next
}

// tell has one in line look again, now or once it gets to it.
func tell(waits chan struct{}) {
	select {
	case waits <- struct{}{}:
	default:
	}
}

// maxHold is the longest a host is left alone for asking so.
const maxHold = 7 * 24 * time.Hour

// maxHosts is how many hosts are remembered before those whose turn has passed are not.
const maxHosts = 10_000

func (t *turns) of(host string) *turn {
	h := t.hosts[host]
	if h == nil {
		if len(t.hosts) >= maxHosts {
			now := t.clock.Now()
			for name, other := range t.hosts {
				if len(other.line) == 0 && !other.free().After(now) {
					delete(t.hosts, name)
				}
			}
		}
		h = &turn{}
		t.hosts[host] = h
	}
	return h
}

// wait waits in line for the host's turn and takes it. A wait that would outlast the request
// ends it at once. One that ends before its turn has none: the others move up. Whoever asked
// nobody by then found webb busy, and a page that did took longer than allowed.
func (t *turns) wait(ctx context.Context, host string) error {
	me := make(chan struct{}, 1)
	t.mu.Lock()
	h, now := t.of(host), t.clock.Now()
	until := max(h.free().Sub(now), 0) + time.Duration(len(h.line))*t.spacing
	if held := h.held; held.Sub(now) >= left(ctx) {
		t.mu.Unlock()
		return heldUntil(host, held)
	}
	// The turn after the last request is no crowd: whose time ends before it is told so then.
	if until > max(left(ctx), t.spacing) {
		t.mu.Unlock()
		return failure.New(failure.Busy, "%s is asked by too many requests at once", host)
	}
	h.line = append(h.line, me)
	t.mu.Unlock()
	defer t.leave(h, me)
	waited := waitedIn(ctx)
	defer waited.Stands()()

	for {
		t.mu.Lock()
		now, first, free, held := t.clock.Now(), h.line[0] == me, h.free(), h.held
		if first && !free.After(now) && ctx.Err() == nil {
			h.next = now.Add(t.spacing)
			t.mu.Unlock()
			waited.took()
			return nil
		}
		t.mu.Unlock()
		if held.Sub(now) >= left(ctx) {
			return heldUntil(host, held)
		}
		var err error
		if first {
			err = t.clock.Sleep(ctx, free.Sub(now))
		} else {
			select {
			case <-me:
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
		switch {
		case err == nil:
		case !errors.Is(ctx.Err(), context.DeadlineExceeded):
			return err
		case waited.Turns() > 0:
			return failure.New(failure.Timeout, tooLate, host)
		default:
			return failure.New(failure.Busy, tooLate, host)
		}
	}
}

const tooLate = "the time was over before it was the turn to ask %s"

// left is how much time a request has, by the clock that contexts go by.
func left(ctx context.Context) time.Duration {
	if deadline, ends := ctx.Deadline(); ends {
		return deadline.Sub(clock.System{}.Now())
	}
	return maxHold + time.Hour
}

// leave takes one out of the line, and tells the first of those that are left in it.
func (t *turns) leave(h *turn, me chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	at := slices.Index(h.line, me)
	h.line = slices.Delete(h.line, at, at+1)
	if at == 0 && len(h.line) > 0 {
		tell(h.line[0])
	}
}

// hold leaves a host alone that answered 429, or 503 with a time to come back, until
// then, and is that failure. It is nil for any other answer.
func (t *turns) hold(host string, r *Response) error {
	text := strings.TrimSpace(r.Header.Get("Retry-After"))
	if r.Status != http.StatusTooManyRequests && (r.Status != http.StatusServiceUnavailable || text == "") {
		return nil
	}
	now := t.clock.Now()
	until := now
	if seconds, err := strconv.Atoi(text); err == nil && seconds > 0 {
		until = now.Add(min(time.Duration(min(seconds, 1<<30))*time.Second, maxHold))
	} else if at, err := http.ParseTime(text); err == nil && at.After(now) {
		until = now.Add(min(at.Sub(now), maxHold))
	}
	if !until.After(now) {
		return failure.New(failure.RateLimited, "%s is asked too often: status %d", host, r.Status).WithStatus(r.Status)
	}
	t.mu.Lock()
	if h := t.of(host); until.After(h.held) {
		h.held = until
		for _, waits := range h.line {
			tell(waits)
		}
	}
	t.mu.Unlock()
	f := heldUntil(host, until)
	f.Status = r.Status
	return f
}

func heldUntil(host string, until time.Time) *failure.Error {
	f := failure.New(failure.RateLimited, "%s asks to be left alone until %s", host, until.UTC().Format(time.RFC3339))
	f.RetryAt = until
	return f
}
