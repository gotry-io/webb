package scrape

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/fetch"
)

// Chromium asks for a page at its first script, and not after its last byte.
func TestChromiumAsksWhileThePageArrives(t *testing.T) {
	asked := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>Prices</title><script src="/app.js"></script>`)
		w.(http.Flusher).Flush()
		select {
		case <-asked:
			fmt.Fprint(w, "<p>Pro costs $20.</p>")
		case <-r.Context().Done():
		}
	}))
	defer s.Close()
	b := &shower{show: func(v View) (*Rendering, error) {
		if err := v.Wait(t.Context()); err != nil {
			return nil, err
		}
		close(asked)
		return &Rendering{Response: fetch.Response{URL: s.URL, Status: 200, Type: "text/html", Body: []byte("<p>Pro costs $20 a month.</p>")}}, nil
	}}
	page, err := read(t, b, s.URL, func(o *Options) { o.Timeout = 10 * time.Second })
	if err != nil || page.Text() != "Pro costs $20 a month." || page.Title != "" {
		t.Errorf("%+v, %v", page, err)
	}
}

// A tab is open before a page is asked for, unless the page will hardly need one.
func TestWhenATabIsOpenedAhead(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".json"):
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"what": "<script src=/app.js></script>"}`)
		case r.URL.Path == "/plain":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<p>Pro costs $20.</p>")
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, part)
		}
	}))
	defer s.Close()
	for name, c := range map[string]struct {
		before, at   string
		set          func(*Options)
		ahead, shown bool
	}{
		"a page":                                {"", "/page", nil, true, true},
		"a page without scripts":                {"", "/plain", nil, true, false},
		"a file, by its address":                {"", "/prices.json", nil, false, false},
		"a file that is a page":                 {"", "/prices.pdf", nil, false, true},
		"a page, by its address":                {"", "/prices.html", nil, true, true},
		"after a page that needed no Chromium":  {"/plain", "/page", nil, false, true},
		"after a file":                          {"/prices.json", "/page", nil, true, true},
		"after a page that needed it":           {"/page", "/page", nil, true, true},
		"one of many pages":                     {"", "/page", func(o *Options) { o.Batch = true }, false, true},
		"after two, of which the last needs it": {"/plain /page", "/page", nil, true, true},
	} {
		b := &stub{page: part}
		r := reader(b)
		for at := range strings.FieldsSeq(c.before) {
			if _, err := readWith(t, r, s.URL+at, c.set); err != nil {
				t.Fatal(err)
			}
			r.showings.Wait()
		}
		b.turns, b.shown = 0, 0
		if _, err := readWith(t, r, s.URL+c.at, c.set); err != nil {
			t.Fatal(err)
		}
		r.Close()
		if shown := b.shown == 1; shown != c.shown || b.turns > 1 || (b.turns == 1 && b.ahead) != c.ahead {
			t.Errorf("%s: a tab was opened %d times, ahead: %v; the page was shown %d times", name, b.turns, b.ahead, b.shown)
		}
	}
	b := &stub{page: part, busy: time.Millisecond}
	if _, err := read(t, b, s.URL+"/page", nil); err != nil || b.ahead || b.shown != 1 {
		t.Errorf("without a free place: %v; a tab was opened ahead: %v; the page was shown %d times", err, b.ahead, b.shown)
	}
}

// A tab that waits for its page gives its place to another, and its page has one later.
func TestATabThatWaitsGivesItsPlaceBack(t *testing.T) {
	b := &stub{page: "<p>Text</p>", asks: make(chan struct{})}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		b.asks <- struct{}{}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, shell)
	}))
	defer s.Close()
	page, err := read(t, b, s.URL, nil)
	if err != nil || page.Text() != "Text" || b.turns != 2 || b.shown != 1 || b.ahead || b.open != 0 {
		t.Errorf("%+v, %v; a tab was opened %d times and showed %d pages, %d are open", page, err, b.turns, b.shown, b.open)
	}
}

// A page that the server sent whole does not wait for Chromium as long as one that needs it.
func TestChromiumHasLessTimeForAPageThatIsThere(t *testing.T) {
	now := clock.NewFake(time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC))
	b := &stub{slow: time.Hour}
	r := NewReader(fetch.New(fetch.Options{Guard: &address.Guard{Private: true}, Clock: now}), b)
	defer r.Close()
	read, stop := make(chan struct{}), sync.WaitGroup{}
	stop.Go(func() {
		for {
			select {
			case <-read:
				return
			case <-time.After(50 * time.Millisecond):
				now.Advance(patience)
			}
		}
	})
	page, err := readWith(t, r, served(t, "text/html", part), nil)
	close(read)
	stop.Wait()
	if err != nil || !strings.HasPrefix(page.Text(), "# Prices") || len(page.Warnings) != 1 || !strings.Contains(page.Warnings[0].Message, "took longer than allowed in the browser") {
		t.Errorf("%+v, %v", page, err)
	}
}
