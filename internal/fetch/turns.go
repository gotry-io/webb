package fetch

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

// turns space the requests to each host.
type turns struct {
	clock   clock.Clock
	spacing time.Duration

	mu    sync.Mutex
	hosts map[string]*turn
}

// A turn is a host's: when it may be asked next, and until when it asked to be left alone.
type turn struct {
	next    time.Time
	held    time.Time
	spacing time.Duration // the host's own, 0 for the client's
}

// maxHosts is how many hosts are remembered before those whose turn has passed are not.
const maxHosts = 10_000

func (t *turns) of(host string) *turn {
	h := t.hosts[host]
	if h == nil {
		if len(t.hosts) >= maxHosts {
			now := t.clock.Now()
			for name, other := range t.hosts {
				if other.spacing == 0 && !other.next.After(now) && !other.held.After(now) {
					delete(t.hosts, name)
				}
			}
		}
		h = &turn{}
		t.hosts[host] = h
	}
	return h
}

// wait takes the host's next turn and waits for it. A wait that would outlast the
// request ends it at once.
func (t *turns) wait(ctx context.Context, host string) error {
	t.mu.Lock()
	h, now := t.of(host), t.clock.Now()
	if h.held.After(now) {
		if deadline, ok := ctx.Deadline(); ok && h.held.After(deadline) {
			held := h.held
			t.mu.Unlock()
			return heldUntil(host, held)
		}
	}
	at := now
	for _, other := range []time.Time{h.next, h.held} {
		if other.After(at) {
			at = other
		}
	}
	if deadline, ok := ctx.Deadline(); ok && at.After(deadline) {
		t.mu.Unlock()
		return failure.New(failure.Timeout, "%s is asked by too many requests at once", host)
	}
	spacing := max(t.spacing, h.spacing)
	h.next = at.Add(spacing)
	t.mu.Unlock()
	if err := t.clock.Sleep(ctx, at.Sub(now)); err != nil {
		if ended := ended(ctx, host); ended != nil {
			return ended
		}
		return err
	}
	return nil
}

func (t *turns) space(host string, d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.of(host).spacing = d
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
		until = now.Add(time.Duration(min(seconds, 7*24*3600)) * time.Second)
	} else if at, err := http.ParseTime(text); err == nil && at.After(now) {
		until = at.UTC()
	}
	if !until.After(now) {
		return failure.New(failure.RateLimited, "%s is asked too often: status %d", host, r.Status).WithStatus(r.Status)
	}
	t.mu.Lock()
	if h := t.of(host); until.After(h.held) {
		h.held = until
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
