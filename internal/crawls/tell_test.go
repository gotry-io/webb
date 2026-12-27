package crawls

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

const (
	hook = "https://hook.example/in#whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	chat = "ntfy://chat.example/hush-topic"
)

// ears are what a test hears of crawls, as in "ntfy completed".
type ears struct {
	mu    sync.Mutex
	heard []string
	last  *notify.Crawl
	down  error  // why nothing can be heard
	then  func() // is done once something was heard
}

func (e *ears) Allowed(to notify.Destination) error {
	if strings.Contains(to.String(), "private") {
		return failure.New(failure.AddressNotAllowed, "it is private")
	}
	return nil
}

func (e *ears) Send(_ context.Context, to notify.Destination, m notify.Message) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down != nil {
		return e.down
	}
	e.heard, e.last = append(e.heard, to.Kind()+" "+m.Crawl.State), m.Crawl
	if e.then != nil {
		e.then()
	}
	return nil
}

func (e *ears) take() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	slices.Sort(e.heard)
	out := strings.Join(e.heard, ", ")
	e.heard = nil
	return out
}

// newTeller is a runner by a clock of the test's, which does nothing by itself.
func newTeller(t *testing.T, s *store.Store, now clock.Clock, e *ears, environ ...string) *Runner {
	t.Helper()
	named, err := notify.FromEnvironment(environ)
	if err != nil {
		t.Fatal(err)
	}
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Clock: now})
	r := newRunner(s, site.Crawler{Client: c, Reader: scrape.NewReader(c, nil)}, named, e, slog.New(slog.DiscardHandler))
	t.Cleanup(r.Close)
	return r
}

// adds adds a crawl that tells of its end, and does not run.
func adds(t *testing.T, r *Runner, tell ...string) string {
	t.Helper()
	to, err := r.listeners(tell)
	if err != nil {
		t.Fatal(err)
	}
	c := &store.Crawl{ID: "c" + strings.Join(tell, ""), URL: "https://example.com/", Options: []byte(`{}`)}
	if err := r.store.AddCrawl(t.Context(), c, nil, to...); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func ends(t *testing.T, r *Runner, id string, state store.State, why error) {
	t.Helper()
	if done, err := r.store.Finish(t.Context(), id, state, why); err != nil || !done {
		t.Fatal(done, err)
	}
}

func TestTheEndOfACrawlIsTold(t *testing.T) {
	now := clock.NewFake(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	s, err := store.Open(t.TempDir(), now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	e := &ears{}
	r := newTeller(t, s, now, e, "WEBB_NOTIFY_TEAM="+chat)
	tells := func(want string) time.Duration {
		t.Helper()
		var wait time.Duration
		for range 10 {
			var err error
			if wait, err = r.tellNow(); err != nil {
				t.Fatal(err)
			}
			if wait > 0 {
				break
			}
		}
		if got := e.take(); got != want {
			t.Errorf("%q was told, want %q", got, want)
		}
		return wait
	}
	undelivered := func(id string) []notify.Undelivered {
		t.Helper()
		c, err := s.Crawl(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		of, err := r.Standing(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		return of.Undelivered
	}

	id := adds(t, r, "team", hook)
	if wait := tells(""); wait != atMost {
		t.Errorf("while it runs, somebody looks in %v", wait)
	}
	ends(t, r, id, store.Failed, failure.New(failure.Refused, "no"))
	tells("ntfy failed, webhook failed")
	tells("")
	var data map[string]any
	if err := json.Unmarshal(e.last.Standing, &data); err != nil || data["state"] != "failed" || data["ended_at"] != "2026-12-01T09:00:00Z" || data["expires_at"] != "2026-12-02T09:00:00Z" || data["error"].(map[string]any)["code"] != "refused" {
		t.Errorf("a program is sent %s", e.last.Standing)
	}

	// One that is down is tried again with pauses, for as long as there is the crawl.
	id = adds(t, r, chat)
	ends(t, r, id, store.Cancelled, nil)
	e.down = &notify.Error{Reason: "it is down"}
	if wait := tells(""); wait != 5*time.Second {
		t.Errorf("it is tried again in %v", wait)
	}
	if all := undelivered(id); len(all) != 1 || all[0].To != "ntfy://chat.example/…" || all[0].Error.Code != "undelivered" || all[0].Error.Message != "it is down" || !all[0].NextTryAt.Equal(now.Now().Add(5*time.Second)) {
		t.Errorf("%+v", all)
	}
	now.Advance(5 * time.Second)
	e.down = errors.New("something else")
	tells("")
	if all := undelivered(id); len(all) != 1 || strings.Contains(all[0].Error.Message, "something else") {
		t.Errorf("a mistake of webb's: %+v", all)
	}
	attempts := 2
	for {
		wait := tells("")
		if wait == atMost && undelivered(id)[0].NextTryAt.IsZero() {
			break
		}
		if attempts++; attempts > 200 {
			t.Fatal("it is never given up")
		}
		now.Advance(wait)
	}
	e.down = nil
	now.Advance(time.Hour)
	tells("")
	if waiting, err := s.Listeners(t.Context(), id); err != nil || len(waiting) != 1 || waiting[0].Attempts != 7 {
		t.Errorf("when it was given up: %+v, %v", waiting[0], err)
	}

	// Another server, whose environment does not hold the name, says so.
	id = adds(t, r, "team")
	ends(t, r, id, store.Completed, nil)
	r = newTeller(t, s, now, e)
	tells("")
	if all := undelivered(id); len(all) != 1 || all[0].To != "team" || all[0].Error.Message != "the server's environment holds no WEBB_NOTIFY_TEAM" {
		t.Errorf("%+v", all)
	}
	now.Advance(5 * time.Second)
	r = newTeller(t, s, now, e, "WEBB_NOTIFY_TEAM="+chat)
	tells("ntfy completed")
	if all := undelivered(id); all != nil {
		t.Errorf("after it was told: %+v", all)
	}
}

// The server may stop in the moment after a message was sent.
func TestWhatWasSentIsNotSentAgain(t *testing.T) {
	now, s, e := clock.NewFake(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)), newStore(t), &ears{}
	r := newTeller(t, s, now, e)
	ends(t, r, adds(t, r, chat), store.Completed, nil)
	e.then = r.stop
	if _, err := r.tellNow(); err != nil {
		t.Fatal(err)
	}
	if r.ctx.Err() == nil {
		t.Fatal("nothing was sent")
	}
	if _, err := newTeller(t, s, now, e).tellNow(); err != nil {
		t.Fatal(err)
	}
	if got := e.take(); got != "ntfy completed" {
		t.Errorf("by two servers %q was told", got)
	}
}

func TestACrawlThatRunsTellsOfItsEnd(t *testing.T) {
	at, s, e := newSite(t, 3), newStore(t), &ears{}
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Spacing: time.Microsecond})
	start := func() *Runner {
		r := Start(s, site.Crawler{Client: c, Reader: scrape.NewReader(c, nil)}, nil, e, slog.New(slog.DiscardHandler))
		t.Cleanup(r.Close)
		return r
	}
	add := func(r *Runner, tell ...string) (*store.Crawl, error) {
		q := site.NewRequest()
		q.URL = at
		if err := q.Compile(); err != nil {
			t.Fatal(err)
		}
		return r.Add(t.Context(), &q, tell)
	}
	hears := func(want string) {
		t.Helper()
		for range 12000 { // a minute, for a machine that is busy
			if got := e.take(); got == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("%q is never told", want)
	}
	r := start()
	if _, err := add(r, chat); err != nil {
		t.Fatal(err)
	}
	hears("ntfy completed")
	if e.last.Read != 4 || e.last.URL != at+"/" && e.last.URL != at {
		t.Errorf("%+v", e.last)
	}
	for _, list := range [][]string{{"none"}, {"https://hook.example/in"}, {chat, chat}, {"ntfy://private.example/a"}, make([]string, notify.MaxDestinations+1)} {
		if _, err := add(r, list...); failure.Of(err) == nil || strings.Contains(err.Error(), "hush") {
			t.Errorf("%q: %v", list, err)
		}
	}
	if n, err := s.CountRunning(t.Context()); err != nil || n != 0 {
		t.Errorf("%d crawls were started all the same, %v", n, err)
	}

	// What was not told when the server stopped is told by the next one.
	r.Close()
	id := adds(t, r, chat)
	ends(t, r, id, store.Completed, nil)
	start()
	hears("ntfy completed")
}
