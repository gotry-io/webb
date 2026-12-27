package crawls

import (
	"context"
	"encoding/json/v2"
	"errors"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/store"
)

const (
	maxTelling = 10
	// atMost is how long it is until somebody looks again who is to be told.
	atMost = time.Hour
	// aPause is before what could not be stored is tried again.
	aPause = time.Minute
)

// A Sender sends messages, as a notify.Sender does.
type Sender interface {
	Allowed(to notify.Destination) error
	Send(ctx context.Context, to notify.Destination, m notify.Message) error
}

// A Standing is where a crawl stands, as the API says it.
type Standing struct {
	ID          string               `json:"id"`
	URL         string               `json:"url,omitempty"`
	State       store.State          `json:"state"`
	Read        int                  `json:"read"`
	Failed      int                  `json:"failed"`
	Disallowed  int                  `json:"disallowed"`
	Left        int                  `json:"left"`
	CreatedAt   time.Time            `json:"created_at"`
	EndedAt     time.Time            `json:"ended_at,omitzero"`
	ExpiresAt   time.Time            `json:"expires_at,omitzero"`
	Error       *failure.Error       `json:"error,omitempty"`
	Undelivered []notify.Undelivered `json:"undelivered,omitempty"`
}

func standing(c *store.Crawl) *Standing {
	out := &Standing{ID: c.ID, URL: c.URL, State: c.State, Read: c.Read, Failed: c.Failed, Disallowed: c.Disallowed, Left: c.Left, CreatedAt: c.Created, Error: c.Failure}
	if !c.Ended.IsZero() {
		out.EndedAt, out.ExpiresAt = c.Ended, c.Ended.Add(Kept)
	}
	return out
}

// Standing is where a crawl stands, and who could not be told of its end.
func (r *Runner) Standing(ctx context.Context, c *store.Crawl) (*Standing, error) {
	out := standing(c)
	listeners, err := r.store.Listeners(ctx, c.ID)
	for _, l := range listeners {
		if l.Error != "" {
			out.Undelivered = append(out.Undelivered, notify.Untold(r.named.Shown(l.To), l.Error, l.Due))
		}
	}
	return out, err
}

// listeners are the destinations a request names, once each could be sent something.
func (r *Runner) listeners(list []string) ([]*store.Listener, error) {
	to, err := r.named.Read(list)
	if err != nil {
		return nil, err
	}
	var out []*store.Listener
	for i, d := range to {
		if err := r.sender.Allowed(d); err != nil {
			return nil, err
		}
		out = append(out, &store.Listener{ID: d.ID(), To: list[i]})
	}
	return out, nil
}

// tell tells who asked for it that a crawl has ended, until the server stops.
func (r *Runner) tell() {
	for r.ctx.Err() == nil {
		news := r.over.Next()
		wait, err := r.tellNow()
		if err != nil && r.ctx.Err() == nil {
			r.log.Error("telling that crawls have ended failed", "error", err)
			wait = aPause
		}
		clock.Await(r.ctx, r.clock, news, wait)
	}
}

// tellNow makes the attempts that are due, and returns how long until there are others.
func (r *Runner) tellNow() (time.Duration, error) {
	waiting, err := r.store.Waiting(r.ctx, maxTelling)
	if err != nil {
		return 0, err
	}
	now := r.clock.Now()
	failed := make(chan error, maxTelling)
	var all sync.WaitGroup
	for i, l := range waiting {
		if l.Due.After(now) {
			if i == 0 {
				return min(l.Due.Sub(now), atMost), nil
			}
			break
		}
		all.Go(func() { failed <- r.attempt(r.ctx, l) })
	}
	all.Wait()
	close(failed)
	var errs []error
	for err := range failed {
		errs = append(errs, err)
	}
	if len(waiting) == 0 {
		return atMost, nil
	}
	return 0, errors.Join(errs...)
}

// attempt sends a listener the message that its crawl has ended, and keeps how it went.
func (r *Runner) attempt(ctx context.Context, l *store.Listener) error {
	c, err := r.store.Crawl(ctx, l.Crawl)
	if errors.Is(err, store.ErrNotFound) {
		return nil // it was deleted just now
	}
	if err != nil {
		return err
	}
	of := standing(c)
	m := notify.Crawl{ID: c.ID, URL: c.URL, State: string(c.State), Read: c.Read, Failed: c.Failed, Disallowed: c.Disallowed, Left: c.Left, Ended: of.EndedAt, Expires: of.ExpiresAt, Failure: c.Failure}
	if m.Standing, err = json.Marshal(of); err != nil {
		return err
	}
	to, err := r.find(l.To)
	if err == nil {
		err = r.sender.Send(ctx, to, notify.Message{Crawl: &m})
	}
	if err == nil {
		// A server that stops just now has sent it all the same.
		return r.store.Heard(context.WithoutCancel(ctx), l)
	}
	if ctx.Err() != nil {
		return nil
	}
	log := r.log.With("crawl", c.ID)
	why, known := errors.AsType[*notify.Error](err)
	if !known {
		log.Error("telling that the crawl has ended failed", "error", err)
		why = &notify.Error{Reason: "webb failed; its log says why"}
	}
	l.Attempts++
	var more bool
	l.Due, more = why.Again(l.Attempts, r.clock.Now())
	if !more || !l.Due.Before(of.ExpiresAt) {
		l.Due, l.GivenUp = time.Time{}, true // there is no crawl to tell of after that
	}
	l.Error = why.Reason
	log.Warn("a destination could not be told that the crawl has ended", "attempts", l.Attempts, "given up", l.GivenUp, "reason", why.Reason)
	return r.store.Missed(ctx, l)
}

// find is the destination that was named when the crawl was started.
func (r *Runner) find(text string) (notify.Destination, error) {
	if len(r.named.Missing([]string{text})) > 0 {
		return notify.Destination{}, &notify.Error{Reason: "the server's environment holds no " + notify.Variable(text)}
	}
	to, err := r.named.Read([]string{text})
	if err != nil {
		return notify.Destination{}, &notify.Error{Reason: failure.Of(err).Message}
	}
	return to[0], nil
}
