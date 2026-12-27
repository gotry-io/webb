package crawls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

// A gate is a reader that reads no page before it is told to.
type gate struct {
	site.Reader
	open chan struct{}

	mu   sync.Mutex
	read map[string]int
}

func (g *gate) Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	select {
	case <-g.open:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	path := ""
	if u, err := address.Parse(at); err == nil {
		path = u.Path
	}
	if path == "/panic" {
		panic("a page nobody thought of")
	}
	page, err := g.Reader.Read(ctx, at, o)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		g.read[path]++
	}
	return page, err
}

// newSite is a site of a start page and so many others.
func newSite(t *testing.T, pages int) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch {
		case r.URL.Path == "/":
			fmt.Fprint(w, "<h1>Start</h1>")
			for i := range pages {
				fmt.Fprintf(w, `<a href="/%d">%d</a>`, i, i)
			}
		case r.URL.Path == "/robots.txt" || r.URL.Path == "/sitemap.xml" || r.URL.Path == "/missing":
			http.NotFound(w, r)
		default:
			fmt.Fprintf(w, "<h1>%s</h1>", r.URL.Path)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func gated(t *testing.T, s *store.Store) (*Runner, *gate) {
	t.Helper()
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Spacing: time.Microsecond})
	g := &gate{Reader: scrape.NewReader(c, nil), open: make(chan struct{}), read: map[string]int{}}
	r := Start(s, site.Crawler{Client: c, Reader: g}, nil, &ears{}, slog.New(slog.DiscardHandler))
	t.Cleanup(r.Close)
	return r, g
}

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.TempDir(), clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// crawl adds a crawl.
func crawl(t *testing.T, r *Runner, set func(*site.Request)) *store.Crawl {
	t.Helper()
	q := site.NewRequest()
	set(&q)
	if err := q.Compile(); err != nil {
		t.Fatal(err)
	}
	c, err := r.Add(t.Context(), &q, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// of asks for a site.
func of(at string) func(*site.Request) { return func(q *site.Request) { q.URL = at } }

// until waits for a crawl to be as asked.
func until(t *testing.T, s *store.Store, id string, ok func(*store.Crawl) bool) *store.Crawl {
	t.Helper()
	var c *store.Crawl
	for range 12000 { // a minute, for a machine that is busy
		var err error
		if c, err = s.Crawl(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if ok(c) {
			return c
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the crawl stays %+v", c)
	return nil
}

func ended(c *store.Crawl) bool { return c.State != store.Running }

func TestAPageThatEndsTheServerIsLeftOut(t *testing.T) {
	at, dir := newSite(t, 3), t.TempDir()
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Spacing: time.Microsecond})
	server := func() (*store.Store, *Runner) {
		s, err := store.Open(dir, clock.System{})
		if err != nil {
			t.Fatal(err)
		}
		return s, Start(s, site.Crawler{Client: c, Reader: site.Wary(scrape.NewReader(c, nil), s)}, nil, &ears{}, slog.New(slog.DiscardHandler))
	}
	// What a server leaves that was killed while it read a page.
	killed := func(times int) {
		for range times {
			s, r := server()
			r.Close()
			if _, err := s.Begin(at + "/1"); err != nil {
				t.Fatal(err)
			}
			s.Close()
		}
	}
	for _, test := range []struct{ killed, read, failed int }{{1, 4, 0}, {2, 3, 1}, {0, 4, 0}} {
		killed(test.killed)
		s, r := server()
		id := crawl(t, r, of(at)).ID
		if got := until(t, s, id, ended); got.State != store.Completed || got.Read != test.read || got.Failed != test.failed {
			t.Errorf("killed %d times: %+v, want %d pages read and %d failed", test.killed, got, test.read, test.failed)
		}
		if pages, _, _, err := s.Pages(t.Context(), id, 0, 1<<20); test.failed > 0 {
			i := slices.IndexFunc(pages, func(p store.Page) bool { return p.Failure != nil })
			if err != nil || i < 0 || pages[i].URL != at+"/1" || pages[i].Failure.Code != failure.Internal {
				t.Errorf("%+v, %v; want /1 to have failed", pages, err)
			}
		}
		r.Close()
		s.Close()
	}
}

func TestACrawlGoesOnAfterARestart(t *testing.T) {
	const pages = 40
	at, s := newSite(t, pages), newStore(t)
	r, g := gated(t, s)
	c := crawl(t, r, func(q *site.Request) { q.URL, q.Page.Headers = at, map[string]string{"X-Key": "k"} })
	for range 10 {
		g.open <- struct{}{}
	}
	until(t, s, c.ID, func(c *store.Crawl) bool { return c.Read >= 5 })
	r.Close()
	if c, _ := s.Crawl(t.Context(), c.ID); c.State != store.Running || c.Read > 10 {
		t.Fatalf("after the server stopped: %+v", c)
	}

	_, again := gated(t, s)
	close(again.open)
	c = until(t, s, c.ID, ended)
	if c.State != store.Completed || c.Read != pages+1 || c.Failed != 0 || c.Left != 0 {
		t.Errorf("%+v", c)
	}
	// Those under way as the server stopped are read again, and no others.
	twice := 0
	for path, n := range again.read {
		if n+g.read[path] > 1 {
			twice++
		}
	}
	if twice > 4 {
		t.Errorf("%d pages were read twice", twice)
	}
	read, _, _, err := s.Pages(t.Context(), c.ID, 0, 1<<30)
	if err != nil || len(read) != pages+1 {
		t.Errorf("%d pages, %v", len(read), err)
	}
}

// A page and what it leads to are kept together: a server that stops while it asks for the
// robots.txt of another site has not read the page that links there.
func TestACrawlThatStopsBetweenAPageAndItsLinks(t *testing.T) {
	asked, answer := make(chan struct{}, 1), make(chan struct{})
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			select {
			case asked <- struct{}{}:
			default:
			}
			select {
			case <-answer:
			case <-r.Context().Done():
			}
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>Other</h1>")
	}))
	t.Cleanup(other.Close)
	here := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<h1>Start</h1><a href="/a">A</a>`)
		case "/a":
			fmt.Fprintf(w, `<h1>A</h1><a href="/b">B</a><a href="%s/">Other</a><a href="/c">C</a>`, other.URL)
		case "/b", "/c":
			fmt.Fprint(w, "<h1>Text</h1>")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(here.Close)

	s := newStore(t)
	r, g := gated(t, s)
	close(g.open)
	c := crawl(t, r, func(q *site.Request) { q.URL, q.ExternalLinks = here.URL, true })
	<-asked
	r.Close()
	close(answer)
	_, again := gated(t, s)
	close(again.open)
	if c = until(t, s, c.ID, ended); c.State != store.Completed || c.Read != 5 || c.Left != 0 {
		t.Errorf("%+v", c)
	}
}

func TestAListOfPages(t *testing.T) {
	at, s := newSite(t, 0), newStore(t)
	r, g := gated(t, s)
	close(g.open)
	c := crawl(t, r, func(q *site.Request) {
		q.URLs = []string{at + "/a", at + "/missing", " " + at + "/a", "ftp://x", "http://169.254.169.254/latest"}
		q.Concurrency = 1
	})
	c = until(t, s, c.ID, ended)
	if c.State != store.Completed || c.Read != 1 || c.Failed != 3 || c.Left != 0 || c.URL != "" {
		t.Errorf("%+v", c)
	}
	pages, _, _, err := s.Pages(t.Context(), c.ID, 0, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range pages {
		what := "read"
		if p.Failure != nil {
			what = string(p.Failure.Code)
		}
		got = append(got, strings.TrimPrefix(p.URL, at)+" "+what)
	}
	if want := "/a read, /missing not_found, ftp://x invalid_request, http://169.254.169.254/latest address_not_allowed"; strings.Join(got, ", ") != want {
		t.Errorf("%s, want %s", strings.Join(got, ", "), want)
	}
}

// What only pages that are named can be asked for with holds until they are read.
func TestAListThatSendsSomething(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<p>Found")
	}))
	t.Cleanup(origin.Close)
	s := newStore(t)
	r, g := gated(t, s)
	close(g.open)
	c := crawl(t, r, func(q *site.Request) {
		q.URLs, q.Page.Body, q.Concurrency = []string{origin.URL + "/a", origin.URL + "/b"}, "q=lamp", 1
	})
	if c = until(t, s, c.ID, ended); c.State != store.Completed || c.Read != 2 || strings.Join(sent, ", ") != "POST /a q=lamp, POST /b q=lamp" {
		t.Errorf("%+v: %q", c, sent)
	}
	c = crawl(t, r, func(q *site.Request) {
		q.URLs, q.Page.Actions = []string{origin.URL}, []scrape.Action{{Fill: "#q", With: "lamp"}}
	})
	if c = until(t, s, c.ID, ended); c.State != store.Completed || c.Failed != 1 { // there is no browser
		t.Errorf("%+v", c)
	}
}

func TestACrawlIsCancelled(t *testing.T) {
	at, s := newSite(t, 3), newStore(t)
	r, g := gated(t, s)
	var ids []string
	for range maxRunning + 1 {
		ids = append(ids, crawl(t, r, of(at)).ID)
	}
	r.mu.Lock()
	if len(r.running) != maxRunning || r.running[ids[maxRunning]] != nil {
		t.Errorf("%d crawls run", len(r.running))
	}
	r.mu.Unlock()
	if err := r.Cancel(t.Context(), ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := r.Cancel(t.Context(), ids[0]); !errors.Is(err, ErrEnded) {
		t.Errorf("cancelled again: %v", err)
	}
	if err := r.Cancel(t.Context(), "none"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("one that is not there: %v", err)
	}
	close(g.open)
	// Its place goes to the one that waited.
	if c := until(t, s, ids[maxRunning], ended); c.State != store.Completed || c.Read != 4 {
		t.Errorf("the crawl that waited: %+v", c)
	}
	if c := until(t, s, ids[0], ended); c.State != store.Cancelled || c.Read != 0 {
		t.Errorf("the crawl that was cancelled: %+v", c)
	}
}

func TestAFailedCrawlSaysWhy(t *testing.T) {
	at, s := newSite(t, 0), newStore(t)
	r, g := gated(t, s)
	close(g.open)
	for path, code := range map[string]failure.Code{"/missing": failure.NotFound, "/panic": failure.Internal} {
		if c := until(t, s, crawl(t, r, of(at+path)).ID, ended); c.State != store.Failed || c.Failure.Code != code {
			t.Errorf("%s: %+v, %+v", path, c, c.Failure)
		}
	}
}

func TestACrawlSaysWhatItsLimitLeftOut(t *testing.T) {
	at, s := newSite(t, 20), newStore(t)
	r, g := gated(t, s)
	close(g.open)
	if c := until(t, s, crawl(t, r, func(q *site.Request) { q.URL, q.Limit = at, 5 }).ID, ended); c.State != store.Completed || c.Read != 5 || c.Left != 16 {
		t.Errorf("%+v, want 5 pages read and 16 left", c)
	}
}

func TestACrawlWithASessionIsOfItsHosts(t *testing.T) {
	s, at := newStore(t), newSite(t, 1)
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Spacing: time.Microsecond})
	reader := scrape.NewReader(c, nil)
	reader.Sessions = s
	r := Start(s, site.Crawler{Client: c, Reader: reader}, nil, &ears{}, slog.New(slog.DiscardHandler))
	t.Cleanup(r.Close)
	login, err := session.Read(fmt.Appendf(nil, `{"hosts": [%q], "cookies": [{"name": "sid", "value": "1", "domain": "127.0.0.1", "path": "/", "expires": -1}]}`, at), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutSession(t.Context(), "work", login); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		set  func(*site.Request)
		want string
	}{
		"no such session":      {func(q *site.Request) { q.URL, q.Page.Session = at, "home" }, `no session "home"`},
		"a start elsewhere":    {func(q *site.Request) { q.URL, q.Page.Session = "https://example.com", "work" }, "not for https://example.com"},
		"one of a list is not": {func(q *site.Request) { q.URLs, q.Page.Session = []string{at, "https://example.com/a"}, "work" }, "not for https://example.com"},
	} {
		q := site.NewRequest()
		test.set(&q)
		if err := q.Compile(); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Add(t.Context(), &q, nil); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want one that says %q", name, err, test.want)
		}
	}
	job := crawl(t, r, func(q *site.Request) { q.URL, q.Page.Session = at, "work" })
	until(t, s, job.ID, ended)
	pages, _, _, err := s.Pages(t.Context(), job.ID, 0, 1<<20)
	if err != nil || len(pages) != 2 {
		t.Fatalf("%d pages, %v", len(pages), err)
	}
	for _, p := range pages {
		if !strings.Contains(string(p.Document), `"session":"work"`) {
			t.Errorf("a page does not say whose it is: %s", p.Document)
		}
	}
}
