package scrape

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// Ways are the names of the proxies that a page is read through, the next where the one before
// is refused (docs/design/refusals.md, Several ways out). In JSON a single one is a text.
type Ways []string

var errWays = errors.New("neither of the forms it has")

// UnmarshalJSONFrom reads them in either form.
func (w *Ways) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	switch d.PeekKind() {
	case '"':
		var name string
		if err := json.UnmarshalDecode(d, &name); err != nil {
			return err
		}
		if *w = nil; name != "" {
			*w = Ways{name}
		}
		return nil
	case '[':
		return json.UnmarshalDecode(d, (*[]string)(w))
	}
	return errWays
}

// MarshalJSONTo writes them in the shorter form that says the same.
func (w Ways) MarshalJSONTo(e *jsontext.Encoder) error {
	if len(w) == 1 {
		return e.WriteToken(jsontext.String(w[0]))
	}
	return json.MarshalEncode(e, []string(w))
}

// Takes says in which forms they are written.
func (Ways) Takes() string { return "the name of a proxy or a list of them" }

// maxWays is how many ways out a page is asked for by.
const maxWays = 10

func (w Ways) check() error {
	for i, name := range w {
		if !fetch.IsProxyName(name) {
			return failure.New(failure.InvalidRequest, "proxy: this takes the name of one, in small letters, digits and _, or a list of names, and no address")
		}
		if slices.Contains(w[:i], name) {
			return failure.New(failure.InvalidRequest, "proxy: %s is in the list twice, and each is tried once", name)
		}
	}
	if len(w) > maxWays || w != nil && len(w) == 0 {
		return failure.New(failure.InvalidRequest, "proxy: a list has 1 to %d names", maxWays)
	}
	return nil
}

// errSilent ends a try whose share of the page's time is over before anything answered.
var errSilent = errors.New("nothing answered")

// A try is a page asked for by one of several ways out. While nothing has answered it, it has
// its share of the page's time, so that something is left for the others. nil is a page with
// one way, which has all of it.
type try struct {
	clock clock.Clock
	end   context.CancelCauseFunc

	mu     sync.Mutex
	share  time.Duration // that is left
	since  time.Time     // when the time began that counts, zero while it does not
	stop   func()
	queued time.Duration // that it waited for a place in Chromium
}

func (t *try) begin() {
	if t.since, t.stop = t.clock.Now(), func() {}; t.share > 0 {
		t.stop = t.clock.Later(t.share, func() { t.end(errSilent) })
	}
}

// waits is called when the page waits for its place in Chromium, which is webb's own doing and
// not the site's. The function that it returns ends that.
func (t *try) waits() func() {
	if t == nil {
		return func() {}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stop()
	now := t.clock.Now()
	if t.share > 0 {
		t.share = max(t.share-now.Sub(t.since), time.Millisecond)
	}
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.queued += t.clock.Now().Sub(now)
		t.begin()
	}
}

// answers is called when the site begins to answer. The page has all the time then.
func (t *try) answers() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stop()
	t.share = 0
}

// waited is how long the page was in line for Chromium.
func (t *try) waited() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.queued
}

// byWays reads a page by its ways out.
func (r *Reader) byWays(ctx context.Context, u *url.URL, o Options) (page *Page, err error) {
	left := o.Timeout
	tried, err := r.client.Through(ctx, u.Hostname(), o.Proxy, func(name string, others int) (err error) {
		if o.way = name; len(o.Proxy) < 2 && o.Identity != AsEither {
			page, err = r.named(ctx, u, o)
			return err
		}
		if o.Timeout = left; left < minTimeout {
			return fetch.ErrNoTime
		}
		by, end := context.WithCancelCause(ctx)
		defer end(nil)
		o.try = &try{clock: r.client.Clock(), end: end}
		if others > 0 {
			o.try.share = left / time.Duration(others+1)
		}
		o.try.begin()
		defer o.try.answers()
		began, turns := o.try.since, o.hosts.Turns()
		page, err = r.named(by, u, o)
		left -= r.client.Clock().Now().Sub(began) - o.try.waited()
		switch silent := err != nil && errors.Is(context.Cause(by), errSilent); {
		case silent && o.hosts.Turns() == turns: // by another way it may come sooner
			return failure.New(failure.Timeout, "it was not the turn to ask %s in this way's share of the time", u.Hostname())
		case silent:
			return failure.New(failure.Timeout, "%s began no answer in its share of the time", u.Hostname())
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	page.Ways = tried
	return page, nil
}

// named reads a page by one way out, under the name that its options say or, for either, under
// the next when a site refuses the first.
func (r *Reader) named(ctx context.Context, u *url.URL, o Options) (page *Page, err error) {
	names := []string{string(o.Identity)}
	if o.Identity == AsEither {
		if names = []string{string(AsWebb), string(AsBrowser)}; r.browser == nil {
			names = names[:1]
		}
	}
	now, of := r.client.Clock().Now, u.Hostname()+" "+o.way
	order, left, began := r.names.First(of, names, now()), o.Timeout, now()
	for i, name := range order {
		if i > 0 {
			if o.Timeout = left - (now().Sub(began) - o.try.waited()); o.Timeout < minTimeout {
				failure.Of(err).Add("; no time was left to ask under the name of %s", name)
				break
			}
		}
		before := failure.Of(err)
		o.own = Identity(name) == AsBrowser
		page, err = r.read(ctx, u, o)
		refused := failure.Is(err, failure.Refused, failure.Challenge)
		r.names.Let(of, name, len(names) > 1 && !refused && ctx.Err() == nil, now())
		if f := failure.Of(err); f != nil && before != nil {
			f.Add("; that was under the name of %s, after %s under the other", name, before.Code)
		}
		if !refused {
			break
		}
	}
	if err == nil && o.own {
		page.Identity = AsBrowser
	}
	return page, err
}
