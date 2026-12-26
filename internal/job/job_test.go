package job

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func (g *gate) Read(ctx context.Context, u *url.URL, o scrape.Options) (*scrape.Page, error) {
	select {
	case <-g.open:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if u.Path == "/panic" {
		panic("a page nobody thought of")
	}
	page, err := g.Reader.Read(ctx, u, o)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		g.read[u.Path]++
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

func fields(t *testing.T, format string, args ...any) scrape.Fields {
	t.Helper()
	f, err := scrape.ParseFields(fmt.Appendf(nil, format, args...))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// until waits for a job to be as asked.
func until(t *testing.T, s *store.Store, kind store.Kind, id string, ok func(*store.Job) bool) *store.Job {
	t.Helper()
	var j *store.Job
	for range 1000 {
		var err error
		if j, err = s.Job(t.Context(), kind, id); err != nil {
			t.Fatal(err)
		}
		if ok(j) {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the job stays %+v", j)
	return nil
}

func ended(j *store.Job) bool { return j.State != store.Scraping }

func TestACrawlGoesOnAfterARestart(t *testing.T) {
	const pages = 40
	at, s := newSite(t, pages), newStore(t)
	r, g := newRunner(t, s)
	j, err := r.Crawl(t.Context(), fields(t, `{"url":%q,"scrapeOptions":{"headers":{"X-Key":"k"}},"origin":"sdk"}`, at))
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		g.open <- struct{}{}
	}
	until(t, s, store.Crawl, j.ID, func(j *store.Job) bool { return j.Pages >= 5 })
	r.Close()
	if j, _ := s.Job(t.Context(), store.Crawl, j.ID); j.State != store.Scraping || j.Pages > 10 {
		t.Fatalf("after the server stopped: %+v", j)
	}

	_, again := newRunner(t, s)
	close(again.open)
	j = until(t, s, store.Crawl, j.ID, ended)
	if j.State != store.Completed || j.Pages != pages+1 || j.Failed != 0 || j.Total() != pages+1 {
		t.Errorf("%+v", j)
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
	documents, _, err := s.Documents(t.Context(), j.ID, 0, 1<<30)
	if err != nil || len(documents) != pages+1 {
		t.Errorf("%d documents, %v", len(documents), err)
	}
}

func TestABatch(t *testing.T) {
	at, s := newSite(t, 0), newStore(t)
	r, g := newRunner(t, s)
	close(g.open)
	j, invalid, err := r.Batch(t.Context(), fields(t, `{"urls":["%[1]s/a","%[1]s/missing","%[1]s/a","ftp://x"],"ignoreInvalidURLs":true,"formats":["html"]}`, at))
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) != 1 || invalid[0] != "ftp://x" {
		t.Errorf("invalid: %v", invalid)
	}
	j = until(t, s, store.Batch, j.ID, ended)
	if j.State != store.Completed || j.Pages != 1 || j.Failed != 1 {
		t.Errorf("%+v", j)
	}
	for request, code := range map[string]failure.Code{
		`{"urls":["ftp://x"]}`:                             failure.InvalidRequest,
		`{"urls":["ftp://x"],"ignoreInvalidURLs":true}`:    failure.InvalidRequest,
		`{"urls":[]}`:                                      failure.InvalidRequest,
		`{"urls":"https://example.com"}`:                   failure.InvalidRequest,
		`{"urls":["https://example.com"],"webhook":"x"}`:   failure.InvalidRequest,
		`{"urls":["http://169.254.169.254/latest"]}`:       failure.AddressNotAllowed,
		`{"urls":["https://example.com"],"formats":["x"]}`: failure.InvalidRequest,
	} {
		if _, _, err := r.Batch(t.Context(), fields(t, "%s", request)); !failure.Is(err, code) {
			t.Errorf("%s: %v", request, err)
		}
	}
}

func TestAJobIsCancelled(t *testing.T) {
	at, s := newSite(t, 3), newStore(t)
	r, g := newRunner(t, s)
	var ids []string
	for range maxRunning + 1 {
		j, err := r.Crawl(t.Context(), fields(t, `{"url":%q}`, at))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, j.ID)
	}
	r.mu.Lock()
	if len(r.running) != maxRunning || r.running[ids[maxRunning]] != nil {
		t.Errorf("%d jobs run", len(r.running))
	}
	r.mu.Unlock()
	if err := r.Cancel(t.Context(), store.Crawl, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := r.Cancel(t.Context(), store.Crawl, ids[0]); !errors.Is(err, ErrEnded) {
		t.Errorf("cancelled again: %v", err)
	}
	if err := r.Cancel(t.Context(), store.Batch, ids[1]); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a crawl cancelled as a batch: %v", err)
	}
	close(g.open)
	// Its place goes to the one that waited.
	if j := until(t, s, store.Crawl, ids[maxRunning], ended); j.State != store.Completed || j.Pages != 4 {
		t.Errorf("the job that waited: %+v", j)
	}
	if j := until(t, s, store.Crawl, ids[0], ended); j.State != store.Cancelled || j.Pages != 0 {
		t.Errorf("the job that was cancelled: %+v", j)
	}
}

func TestAFailedJobSaysWhy(t *testing.T) {
	at, s := newSite(t, 0), newStore(t)
	r, g := newRunner(t, s)
	close(g.open)
	for path, code := range map[string]failure.Code{"/missing": failure.NotFound, "/panic": failure.Internal} {
		j, err := r.Crawl(t.Context(), fields(t, `{"url":%q}`, at+path))
		if err != nil {
			t.Fatal(err)
		}
		if j = until(t, s, store.Crawl, j.ID, ended); j.State != store.Failed || j.Failure.Code != code {
			t.Errorf("%s: %+v, %+v", path, j, j.Failure)
		}
	}
	for _, request := range []string{`{}`, `{"url":"https://example.com","limt":1}`, `{"url":"https://example.com","scrapeOptions":{"actions":[]}}`, `{"url":"https://example.com","limit":0}`} {
		_, err := r.Crawl(t.Context(), fields(t, "%s", request))
		if !failure.Is(err, failure.InvalidRequest) || strings.Contains(err.Error(), "internal") {
			t.Errorf("%s: %v", request, err)
		}
	}
}
