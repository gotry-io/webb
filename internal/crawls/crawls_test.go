package crawls

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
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

func newRunner(t *testing.T, s *store.Store) (*Runner, *gate) {
	t.Helper()
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Spacing: time.Microsecond})
	g := &gate{Reader: scrape.NewReader(c, nil), open: make(chan struct{}), read: map[string]int{}}
	r := Start(s, site.Crawler{Client: c, Reader: g}, slog.New(slog.DiscardHandler))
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

// crawl adds a crawl of a site with the default options.
func crawl(t *testing.T, r *Runner, at string, set func(*site.Options)) *store.Crawl {
	t.Helper()
	o := site.Defaults()
	if set != nil {
		set(&o)
	}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	u, err := address.Parse(at)
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.Site(t.Context(), u, o)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// until waits for a crawl to be as asked.
func until(t *testing.T, s *store.Store, id string, ok func(*store.Crawl) bool) *store.Crawl {
	t.Helper()
	var c *store.Crawl
	for range 1000 {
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

func TestACrawlGoesOnAfterARestart(t *testing.T) {
	const pages = 40
	at, s := newSite(t, pages), newStore(t)
	r, g := newRunner(t, s)
	c := crawl(t, r, at, func(o *site.Options) { o.Page.Headers = map[string]string{"X-Key": "k"} })
	for range 10 {
		g.open <- struct{}{}
	}
	until(t, s, c.ID, func(c *store.Crawl) bool { return c.Read >= 5 })
	r.Close()
	if c, _ := s.Crawl(t.Context(), c.ID); c.State != store.Running || c.Read > 10 {
		t.Fatalf("after the server stopped: %+v", c)
	}

	_, again := newRunner(t, s)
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

func TestAListOfPages(t *testing.T) {
	at, s := newSite(t, 0), newStore(t)
	r, g := newRunner(t, s)
	close(g.open)
	o := site.ListDefaults()
	o.Concurrency = 1
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, err := r.List(t.Context(), []string{at + "/a", at + "/missing", " " + at + "/a", "ftp://x", "http://169.254.169.254/latest"}, o)
	if err != nil {
		t.Fatal(err)
	}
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
	if _, err := r.List(t.Context(), nil, o); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("a list of nothing: %v", err)
	}
}

func TestACrawlIsCancelled(t *testing.T) {
	at, s := newSite(t, 3), newStore(t)
	r, g := newRunner(t, s)
	var ids []string
	for range maxRunning + 1 {
		ids = append(ids, crawl(t, r, at, nil).ID)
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
	r, g := newRunner(t, s)
	close(g.open)
	for path, code := range map[string]failure.Code{"/missing": failure.NotFound, "/panic": failure.Internal} {
		if c := until(t, s, crawl(t, r, at+path, nil).ID, ended); c.State != store.Failed || c.Failure.Code != code {
			t.Errorf("%s: %+v, %+v", path, c, c.Failure)
		}
	}
}

func TestACrawlSaysWhatItsLimitLeftOut(t *testing.T) {
	at, s := newSite(t, 20), newStore(t)
	r, g := newRunner(t, s)
	close(g.open)
	if c := until(t, s, crawl(t, r, at, func(o *site.Options) { o.Limit = 5 }).ID, ended); c.State != store.Completed || c.Read != 5 || c.Left != 16 {
		t.Errorf("%+v, want 5 pages read and 16 left", c)
	}
}
