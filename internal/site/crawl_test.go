package site

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/wire"
)

// A fake is a site whose pages the test writes: a path's page, a status when it begins
// with a number, or a redirect when it begins with ">". @ stands for the site's address.
type fake struct {
	*httptest.Server
	pages map[string]string
	mu    sync.Mutex
	asked []string
	heads map[string]http.Header
}

func newFake(t *testing.T, pages map[string]string) *fake {
	f := &fake{pages: pages, heads: map[string]http.Header{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked = append(f.asked, r.URL.RequestURI())
		f.heads[r.URL.Path] = r.Header
		f.mu.Unlock()
		page, ok := f.pages[r.URL.RequestURI()]
		var status int
		switch {
		case !ok:
			http.NotFound(w, r)
		case strings.HasPrefix(page, ">"):
			http.Redirect(w, r, f.fill(page[1:]), http.StatusFound)
		default:
			if _, err := fmt.Sscanf(page, "%d", &status); err == nil {
				w.WriteHeader(status)
				return
			}
			if strings.HasSuffix(r.URL.Path, ".txt") {
				w.Header().Set("Content-Type", "text/plain")
			} else {
				w.Header().Set("Content-Type", "text/html")
			}
			fmt.Fprint(w, f.fill(page))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fake) fill(text string) string { return strings.ReplaceAll(text, "@", f.URL) }

func links(to ...string) string {
	page := "<p>Text</p>"
	for _, u := range to {
		page += fmt.Sprintf(`<nav><a href="%s">to %s</a></nav>`, u, u)
	}
	return page
}

// A crawl whose pages are read through a proxy asks for all else of the site by it, too.
func TestACrawlThroughAProxy(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "User-agent: *\nDisallow: /b\n")
		case "/sitemap.xml":
			http.NotFound(w, r)
		default:
			fmt.Fprint(w, links("/a", "/b"))
		}
	}))
	defer proxy.Close()
	by, _ := url.Parse(proxy.URL)
	nobody := func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	c := fetch.New(fetch.Options{Guard: &address.Guard{Lookup: nobody}, Spacing: time.Nanosecond, Proxies: fetch.Proxies{"berlin": by}})
	defer c.Close()
	reader := scrape.NewReader(c, nil)
	defer reader.Close()
	start, _ := url.Parse("http://site.example/")
	o := Defaults()
	o.Page.Proxy = scrape.Ways{"berlin"}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	var m memory
	if err := (Crawler{Client: c, Reader: reader}).Crawl(t.Context(), start, o, nil, &m); err != nil {
		t.Fatal(err)
	}
	slices.Sort(asked)
	if want := []string{"/", "/a", "/robots.txt", "/sitemap.xml"}; !slices.Equal(slices.Compact(asked), want) {
		t.Errorf("the proxy was asked for %v, want %v", asked, want)
	}
	o.Page.Proxy = scrape.Ways{"paris"}
	if err := (Crawler{Client: c, Reader: reader}).Crawl(t.Context(), start, o, nil, &m); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("a proxy that is not there: %v", err)
	}
}

// A crawl goes by the next of several ways for all that it asks a site for.
func TestACrawlByTheNextWay(t *testing.T) {
	served := map[string]string{"/robots.txt": "User-agent: *\nDisallow: /b\n", "/sitemap.xml": "<urlset><url><loc>http://site.example/c</loc></url></urlset>", "/": links("/a", "/b"), "/a": "<p>A", "/c": "<p>C"}
	by := func(open bool) *url.URL {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			page, ok := served[r.URL.Path]
			switch {
			case !open:
				w.WriteHeader(http.StatusForbidden)
			case !ok:
				http.NotFound(w, r)
			default:
				w.Header().Set("Content-Type", map[bool]string{true: "text/plain", false: "text/html"}[r.URL.Path == "/robots.txt"])
				fmt.Fprint(w, page)
			}
		}))
		t.Cleanup(s.Close)
		u, _ := url.Parse(s.URL)
		return u
	}
	nobody := func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	c := fetch.New(fetch.Options{Guard: &address.Guard{Lookup: nobody}, Spacing: time.Nanosecond, Proxies: fetch.Proxies{"shut": by(false), "open": by(true)}})
	defer c.Close()
	reader := scrape.NewReader(c, nil)
	defer reader.Close()
	start, _ := url.Parse("http://site.example/")
	o := Defaults()
	o.Page.Proxy = scrape.Ways{"shut", "open"}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	var m memory
	if err := (Crawler{Client: c, Reader: reader}).Crawl(t.Context(), start, o, nil, &m); err != nil {
		t.Fatal(err)
	}
	var read []string
	for _, r := range m.results {
		read = append(read, r.URL+" "+r.Way())
	}
	slices.Sort(read)
	if want := []string{"http://site.example/ open", "http://site.example/a open", "http://site.example/b ", "http://site.example/c open"}; !slices.Equal(read, want) {
		t.Errorf("read %q, want %q", read, want)
	}
}

// A memory is a log kept in memory.
type memory struct {
	found   []Target
	results []Result
	stop    func(Result) error
}

func (m *memory) Found(t []Target) error { m.found = append(m.found, t...); return nil }
func (m *memory) Read(r Result) error {
	m.found = append(m.found, r.Found...)
	m.results = append(m.results, r)
	if m.stop != nil {
		return m.stop(r)
	}
	return nil
}

// read are the paths of the pages among the results, in order, and failed the failures.
func (m *memory) read(f *fake) (read []string, failed map[string]failure.Code) {
	failed = map[string]failure.Code{}
	for _, r := range m.results {
		path := strings.TrimPrefix(r.URL, f.URL)
		switch {
		case r.Err != nil:
			failed[path] = failure.Of(r.Err).Code
		case !r.Silent:
			read = append(read, path)
		}
	}
	return read, failed
}

func crawler() (Crawler, *clock.Fake) {
	now := clock.NewFake(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Clock: now})
	return Crawler{Client: c, Reader: scrape.NewReader(c, nil)}, now
}

func parse(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := address.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func run(t *testing.T, f *fake, path string, set func(*Options)) ([]string, map[string]failure.Code, error) {
	t.Helper()
	read, failed, _, err := timed(t, f, path, set)
	return read, failed, err
}

// timed runs a crawl, and also says how long it took.
func timed(t *testing.T, f *fake, path string, set func(*Options)) ([]string, map[string]failure.Code, time.Duration, error) {
	t.Helper()
	o := Defaults()
	o.Concurrency = 1 // in a known order
	if set != nil {
		set(&o)
	}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, now := crawler()
	before, m := now.Now(), &memory{}
	err := c.Crawl(t.Context(), parse(t, f.URL+path), o, nil, m)
	read, failed := m.read(f)
	return read, failed, now.Now().Sub(before), err
}

func same(t *testing.T, what string, got []string, want string) {
	t.Helper()
	if strings.Join(got, " ") != want {
		t.Errorf("%s:\n%s, want\n%s", what, strings.Join(got, " "), want)
	}
}

func TestCrawlFollowsSitemapsAndLinks(t *testing.T) {
	f := newFake(t, map[string]string{
		"/robots.txt":        "User-agent: *\nDisallow: /secret\nSitemap: @/map.xml\n",
		"/map.xml":           `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><sitemap><loc>@/pages.xml</loc></sitemap></sitemapindex>`,
		"/pages.xml":         `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>@/listed</loc></url><url><loc>@/a/?utm_source=map</loc></url></urlset>`,
		"/":                  links("/a", "/b#part", "/a/index.html", "/logo.png", "/secret/x", "https://other.example/", "mailto:a@example.com", "/old", "/missing"),
		"/a/?utm_source=map": links("/", "/deep"),
		"/b":                 links("/deep?b=2&a=1", "/deep?a=1&b=2"),
		"/listed":            links(),
		"/old":               ">/b",
		"/deep":              links(),
		"/deep?b=2&a=1":      links(),
	})
	read, failed, err := run(t, f, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the pages read", read, "/ /listed /a/?utm_source=map /b /deep /deep?b=2&a=1")
	if len(failed) != 2 || failed["/secret/x"] != failure.Robots || failed["/missing"] != failure.NotFound {
		t.Errorf("failures: %v", failed)
	}
	for _, path := range f.asked {
		if strings.HasPrefix(path, "/secret") {
			t.Error("a page robots.txt closes was asked for")
		}
	}
}

func TestCrawlStaysWhereItIsAsked(t *testing.T) {
	other := newFake(t, map[string]string{"/robots.txt": "404", "/away": links("/further"), "/further": links()})
	pages := map[string]string{
		"/robots.txt": "404",
		"/docs":       links("/docs/a", "/pricing", "/docsy", other.URL+"/away"),
		"/docs/a":     links("/docs/b"), "/docs/b": links("/docs/c"), "/docs/c": links(),
		"/pricing": links(), "/docsy": links(),
	}
	secret := func(o *Options) { o.Page.Headers = map[string]string{"Authorization": "mine"} }
	for name, test := range map[string]struct {
		set  func(*Options)
		want string
	}{
		"below the start":         {nil, "/docs /docs/a /docs/b /docs/c"},
		"the whole host":          {func(o *Options) { o.Scope = ScopeHost }, "/docs /docs/a /pricing /docsy /docs/b /docs/c"},
		"up to a limit":           {func(o *Options) { o.Limit = 2 }, "/docs /docs/a"},
		"up to a depth":           {func(o *Options) { o.MaxDepth = 1 }, "/docs /docs/a"},
		"paths taken":             {func(o *Options) { o.IncludePaths = []string{"/[ab]$"} }, "/docs/a /docs/b"},
		"addresses taken":         {func(o *Options) { o.IncludePaths, o.MatchFullURL = []string{"^http://[^/]+/docs/a$"}, true }, "/docs/a"},
		"paths left out":          {func(o *Options) { o.ExcludePaths = []string{"b"} }, "/docs /docs/a"},
		"other sites, one step":   {func(o *Options) { o.ExternalLinks = true; secret(o) }, "/docs /docs/a " + other.URL + "/away /docs/b /docs/c"},
		"only what a sitemap has": {func(o *Options) { o.Sitemap = Only }, "/docs"},
	} {
		f := newFake(t, pages)
		read, failed, err := run(t, f, "/docs", test.set)
		if err != nil || len(failed) > 0 {
			t.Errorf("%s: %v, %v", name, failed, err)
		}
		same(t, name, read, test.want)
		if name == "other sites, one step" && (f.heads["/docs/a"].Get("Authorization") != "mine" || other.heads["/away"].Get("Authorization") != "") {
			t.Error("the user's header did not go to the site they named and only there")
		}
	}
}

func TestTheDirectoryOfAStart(t *testing.T) {
	f := newFake(t, map[string]string{
		"/robots.txt": "404", "/docs/index.html": links("/docs/a", "/other"), "/my-index.html": links("/my-a", "/my-index.html/b", "/"),
		"/docs/a": links(), "/other": links(), "/my-a": links(), "/my-index.html/b": links(), "/": links(),
	})
	for start, want := range map[string]string{"/docs/index.html": "/docs/index.html /docs/a", "/my-index.html": "/my-index.html /my-index.html/b"} {
		read, failed, err := run(t, f, start, nil)
		if err != nil || len(failed) > 0 {
			t.Errorf("%s: %v, %v", start, failed, err)
		}
		same(t, start, read, want)
	}
}

// A noted reader gives a page with the same links for every address, and takes note of
// the headers it is asked for with.
type noted struct {
	Reader
	links []string
	heads map[string]map[string]string
	alone int // pages that are read as if somebody waited for each
}

func (n *noted) Browses() bool { return false }

func (n *noted) Read(_ context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	n.heads[at] = o.Headers
	if !o.Batch {
		n.alone++
	}
	page := &scrape.Page{Document: scrape.Document{URL: at, FinalURL: at}}
	for _, to := range n.links {
		page.Anchors = append(page.Anchors, content.Link{URL: to})
	}
	return page, nil
}

func TestNobodyWaitsForOnePageOfMany(t *testing.T) {
	c, _ := crawler()
	reader := &noted{links: []string{"https://example.com/a"}, heads: map[string]map[string]string{}}
	c.Reader = reader
	o := Defaults()
	o.Concurrency, o.IgnoreRobots, o.Sitemap = 1, true, Skip
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Crawl(t.Context(), parse(t, "https://example.com/"), o, nil, &memory{}); err != nil {
		t.Fatal(err)
	}
	if err := c.List(t.Context(), []Target{{URL: "https://example.com/b"}}, o.Reading, &comparing{}); err != nil {
		t.Fatal(err)
	}
	if len(reader.heads) != 3 || reader.alone != 0 {
		t.Errorf("%d pages were read, %d of them alone", len(reader.heads), reader.alone)
	}
}

func TestHeadersStayWithTheSiteTheUserNamed(t *testing.T) {
	c, _ := crawler()
	reader := &noted{links: []string{"https://example.com/a", "https://www.example.com/b", "http://example.com/c", "https://example.com:8443/d"}, heads: map[string]map[string]string{}}
	c.Reader = reader
	o := Defaults()
	o.Concurrency, o.IgnoreRobots, o.Sitemap, o.ExternalLinks, o.Page.Headers = 1, true, Skip, true, map[string]string{"Authorization": "mine"}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Crawl(t.Context(), parse(t, "https://example.com/"), o, nil, &memory{}); err != nil {
		t.Fatal(err)
	}
	for at, sent := range map[string]bool{"https://example.com/": true, "https://example.com/a": true, "https://www.example.com/b": true, "http://example.com/c": false, "https://example.com:8443/d": false} {
		headers, read := reader.heads[at]
		if !read || (headers["Authorization"] != "") != sent {
			t.Errorf("%s: read %t, with %v; want the user's headers sent: %t", at, read, headers, sent)
		}
	}
}

// A looking log reads each page once more, for something else.
type looking struct {
	memory
	within time.Duration
	errs   []error
}

func (l *looking) Read(r Result) error {
	o := scrape.Defaults()
	o.Headers = map[string]string{"Authorization": "mine", "Once": "more"}
	if r.Err == nil {
		_, err := r.Reread(context.Background(), o, l.within)
		l.errs = append(l.errs, err)
	}
	return l.memory.Read(r)
}

// What a log wants to read of a page keeps the crawl's delay and its headers, or is not read
// when that takes too long.
func TestAPageThatIsReadOnceMore(t *testing.T) {
	c, now := crawler()
	reader := &noted{links: []string{"https://example.com/a", "http://example.com/c"}, heads: map[string]map[string]string{}}
	c.Reader = reader
	o := Defaults()
	o.Concurrency, o.IgnoreRobots, o.Sitemap, o.ExternalLinks, o.Delay = 1, true, Skip, true, 10*time.Second
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	before := now.Now()
	log := &looking{within: time.Minute}
	if err := c.Crawl(t.Context(), parse(t, "https://example.com/"), o, nil, log); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(log.errs...); err != nil || len(log.errs) != 3 {
		t.Errorf("%d pages were read once more: %v", len(log.errs), err)
	}
	// Three pages of one host, twice each.
	if took := now.Now().Sub(before); took < 50*time.Second || took > 55*time.Second {
		t.Errorf("it took %v", took)
	}
	if reader.heads["https://example.com/a"]["Once"] != "more" || reader.heads["http://example.com/c"] != nil {
		t.Errorf("read with the headers %v", reader.heads)
	}
	before, log = now.Now(), &looking{within: 9 * time.Second}
	if err := c.Crawl(t.Context(), parse(t, "https://example.com/"), o, nil, log); err != nil {
		t.Fatal(err)
	}
	for _, err := range log.errs {
		if !failure.Is(err, failure.Timeout) {
			t.Errorf("a page that is to wait too long: %v", err)
		}
	}
	if took := now.Now().Sub(before); took > 25*time.Second {
		t.Errorf("without them it took %v", took)
	}
}

func TestACrawlWithASession(t *testing.T) {
	f := newFake(t, map[string]string{
		"/robots.txt": "404",
		"/":           links("/reports", "/logout", "/account/sign-out", "/users?do=signout", "/blog/logging-out-safely"),
		"/reports":    links("/reports/1"), "/reports/1": links(),
		"/logout": links(), "/account/sign-out": links(), "/users?do=signout": links(), "/blog/logging-out-safely": links(),
	})
	c, _ := crawler()
	reader := &finder{Reader: c.Reader, found: map[string]bool{}}
	c.Reader = reader
	o := Defaults()
	o.Page.Session = "work"
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	m := &memory{}
	if err := c.Crawl(t.Context(), parse(t, f.URL+"/"), o, nil, m); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"/": false, "/reports": true, "/reports/1": true, "/blog/logging-out-safely": true}
	if !maps.Equal(reader.found, want) {
		t.Errorf("read %v, want %v, each with whether the crawl found it", reader.found, want)
	}
	reader.found = map[string]bool{}
	if err := c.List(t.Context(), []Target{{URL: f.URL + "/logout"}, {URL: f.URL + "/reports"}}, o.Reading, m); err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"/logout": false, "/reports": false}; !maps.Equal(reader.found, want) {
		t.Errorf("of a list, read %v, want %v", reader.found, want)
	}
}

// A finder takes note of which pages it is told were found, and reads them without the
// session.
type finder struct {
	Reader
	mu    sync.Mutex
	found map[string]bool
}

func (f *finder) Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	u, err := url.Parse(at)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.found[u.RequestURI()] = o.Found
	f.mu.Unlock()
	o.Session = ""
	return f.Reader.Read(ctx, at, o)
}

func TestCrawlFailures(t *testing.T) {
	for name, test := range map[string]struct {
		pages map[string]string
		want  failure.Code
	}{
		"the start page is missing":  {map[string]string{"/robots.txt": "404"}, failure.NotFound},
		"robots.txt closes the site": {map[string]string{"/robots.txt": "User-agent: *\nDisallow: /", "/": links()}, failure.Robots},
		"robots.txt does not answer": {map[string]string{"/robots.txt": "500", "/": links()}, failure.Robots},
	} {
		if read, _, err := run(t, newFake(t, test.pages), "/", nil); !failure.Is(err, test.want) || len(read) > 0 {
			t.Errorf("%s: %v, %v; want %s", name, read, err, test.want)
		}
	}
	closed := newFake(t, map[string]string{"/robots.txt": "User-agent: *\nDisallow: /", "/": links()})
	if read, _, err := run(t, closed, "/", func(o *Options) { o.IgnoreRobots = true }); err != nil || len(read) != 1 {
		t.Errorf("a site whose user is responsible for it: %v, %v", read, err)
	}
}

func TestCrawlKeepsTheDelay(t *testing.T) {
	pages := func(robots string) map[string]string {
		return map[string]string{"/robots.txt": robots, "/": links("/a", "/b"), "/a": links(), "/b": links(), "/sitemap.xml": `<urlset><url><loc>@/a</loc></url></urlset>`}
	}
	for _, c := range []struct {
		what, robots string
		set          func(*Options)
		from, to     time.Duration
	}{
		{"nobody asks for one", "404", nil, 0, 5 * time.Second},
		{"the site's, before its sitemap and between pages", "User-agent: webb\nCrawl-delay: 7", nil, 28 * time.Second, 33 * time.Second},
		{"the user's", "404", func(o *Options) { o.Delay = 10 * time.Second }, 20 * time.Second, 25 * time.Second},
		{"longer than a page may take", "404", func(o *Options) { o.Delay = 5 * time.Minute }, 10 * time.Minute, 11 * time.Minute},
	} {
		read, failed, took, err := timed(t, newFake(t, pages(c.robots)), "/", c.set)
		if err != nil || len(read) != 3 || len(failed) != 0 {
			t.Errorf("%s: read %v, failed %v, %v", c.what, read, failed, err)
		}
		if took < c.from || took > c.to {
			t.Errorf("%s: 3 pages took %v", c.what, took)
		}
	}
}

func TestCrawlGoesOnWhereItStopped(t *testing.T) {
	pages := map[string]string{"/robots.txt": "404"}
	var all []string
	for i := range 20 {
		all = append(all, fmt.Sprintf("/%d", i))
		pages[all[i]] = links("/", "/20")
	}
	pages["/"], pages["/20"] = links(all...), links()
	f := newFake(t, pages)
	o := Defaults()
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, _ := crawler()
	stopped := errors.New("stopped")
	first := &memory{}
	first.stop = func(Result) error {
		if len(first.results) == 8 {
			return stopped
		}
		return nil
	}
	if err := c.Crawl(t.Context(), parse(t, f.URL), o, nil, first); !errors.Is(err, stopped) {
		t.Fatalf("%v, want the log's error", err)
	}
	p := &Progress{Pages: len(first.results)}
	for _, r := range first.results {
		p.Read = append(p.Read, r.URL)
	}
	for _, t := range first.found {
		if !slices.Contains(p.Read, t.URL) {
			p.Waiting = append(p.Waiting, t)
		}
	}
	second := &memory{}
	c, _ = crawler()
	if err := c.Crawl(t.Context(), parse(t, f.URL), o, p, second); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, r := range append(first.results, second.results...) {
		seen[r.URL]++
		if seen[r.URL] > 1 {
			t.Errorf("%s was read twice", r.URL)
		}
	}
	if len(seen) != 22 {
		t.Errorf("%d pages were read, want 22", len(seen))
	}
}

func TestCrawlGoesOnFromItsStart(t *testing.T) {
	f := newFake(t, map[string]string{"/robots.txt": "404", "/": links(), "/sitemap.xml": `<urlset><url><loc>@/listed</loc></url></urlset>`, "/listed": links()})
	o := Defaults()
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, _ := crawler()
	m := &memory{}
	// It was interrupted before the sitemap was read.
	if err := c.Crawl(t.Context(), parse(t, f.URL+"/"), o, &Progress{Waiting: []Target{{URL: f.URL + "/"}}}, m); err != nil {
		t.Fatal(err)
	}
	read, _ := m.read(f)
	same(t, "the pages", read, "/ /listed")
}

// busy answers 429 as often as it is told to, and then its page.
func busy(t *testing.T, times int, after string) (*httptest.Server, *int) {
	asked := 0
	var mu sync.Mutex
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/robots.txt", "/sitemap.xml":
			http.NotFound(w, r)
			return
		case "/":
		default:
			if asked++; asked <= times {
				w.Header().Set("Retry-After", after)
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, links("/a", "/b"))
	}))
	t.Cleanup(s.Close)
	return s, &asked
}

func TestCrawlWaitsForASiteThatIsAskedTooOften(t *testing.T) {
	for name, test := range map[string]struct {
		times       int
		after       string
		read, asked int
		wait        time.Duration
	}{
		"until it says":              {2, "50", 3, 4, 100 * time.Second},
		"when it does not say":       {1, "", 3, 3, 30 * time.Second},
		"not for hours":              {1, "7200", 1, 1, 0},
		"not when it goes on saying": {100, "50", 1, maxPauses + 2, (maxPauses + 1) * 50 * time.Second},
	} {
		s, asked := busy(t, test.times, test.after)
		o := Defaults()
		o.Concurrency = 1
		if err := o.Compile(); err != nil {
			t.Fatal(err)
		}
		c, now := crawler()
		before := now.Now()
		m := &memory{}
		if err := c.Crawl(t.Context(), parse(t, s.URL), o, nil, m); err != nil {
			t.Fatal(err)
		}
		read, failed := 0, 0
		for _, r := range m.results {
			if r.Err != nil {
				failed++
			} else {
				read++
			}
		}
		took := now.Now().Sub(before)
		if read != test.read || read+failed != 3 || *asked != test.asked || took < test.wait || took > test.wait+10*time.Second {
			t.Errorf("%s: %d pages read, %d not, %d requests, %v", name, read, failed, *asked, took)
		}
	}
}

// A comparing log is a monitor's.
type comparing struct{ memory }

func (*comparing) Again(int) ([]Target, error) { return nil, nil }

func (*comparing) Sent(Target) (string, error) { return "", nil }

// What a check found is told when it has ended, so one page does not hold up a list.
func TestHowLongAListWaitsForOneOfItsSites(t *testing.T) {
	for name, test := range map[string]struct {
		log  Log
		wait time.Duration
	}{
		"a crawl's": {&memory{}, 10 * time.Minute},
		"a check's": {&comparing{}, 0},
	} {
		s, _ := busy(t, 1, "600")
		o := Defaults().Reading
		if err := o.Compile(); err != nil {
			t.Fatal(err)
		}
		c, now := crawler()
		before := now.Now()
		if err := c.List(t.Context(), []Target{{URL: s.URL + "/a"}}, o, test.log); err != nil {
			t.Fatal(err)
		}
		if took := now.Now().Sub(before); took < test.wait || took > test.wait+10*time.Second {
			t.Errorf("%s took %v, want %v", name, took, test.wait)
		}
		if m, ok := test.log.(*comparing); ok && (len(m.results) != 1 || !failure.Is(m.results[0].Err, failure.RateLimited) || failure.Of(m.results[0].Err).RetryAt.IsZero()) {
			t.Errorf("%s: %+v; want the page to have failed until the site may be asked", name, m.results)
		}
	}
}

// shy is a site that answers one of its addresses with 429 as often as it is told to.
func shy(t *testing.T, path string, times int, after string) *httptest.Server {
	asked := 0
	var mu sync.Mutex
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == path {
			if asked++; asked <= times {
				w.Header().Set("Retry-After", after)
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
		}
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nDisallow: /secret")
		case "/sitemap.xml":
			fmt.Fprintf(w, "<urlset><url><loc>http://%s/listed</loc></url></urlset>", r.Host)
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, links("/a", "/secret"))
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, links())
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// What a crawl asks for itself is asked for again as its pages are.
func TestCrawlWaitsForWhatItNeedsItself(t *testing.T) {
	for _, path := range []string{"/robots.txt", "/sitemap.xml", "/"} {
		for _, test := range []struct {
			after string
			times int
			wait  time.Duration
			ends  bool // before it began
		}{{"50", 2, 100 * time.Second, false}, {"1800", 1, 30 * time.Minute, false}, {"604800", 1, 0, true}, {"50", 100, maxPauses * 50 * time.Second, true}} {
			if path == "/sitemap.xml" && test.times == 100 {
				continue // it is passed over, and the links lead on
			}
			s := shy(t, path, test.times, test.after)
			o := Defaults()
			o.Concurrency = 1
			if path == "/" {
				o.Sitemap = Skip
			}
			if err := o.Compile(); err != nil {
				t.Fatal(err)
			}
			c, now := crawler()
			before, m := now.Now(), &memory{}
			err := c.Crawl(t.Context(), parse(t, s.URL), o, nil, m)
			took := now.Now().Sub(before)
			what := fmt.Sprintf("%s, %d times, for %s s", path, test.times, test.after)
			if took < test.wait || took > test.wait+10*time.Second {
				t.Errorf("%s: it took %v, want %v", what, took, test.wait)
			}
			read, failed := m.read(&fake{Server: s})
			switch f := failure.Of(err); {
			case test.ends && (f == nil || f.Code != failure.RateLimited || !f.RetryAt.After(before) || len(read) > 0):
				t.Errorf("%s: read %v, %v; want rate_limited, and until when", what, read, err)
			case !test.ends && (err != nil || !slices.Contains(read, "/a") || slices.Contains(read, "/secret") || slices.Contains(read, "/listed") != (path != "/")):
				t.Errorf("%s: read %v, not %v, %v", what, read, failed, err)
			}
		}
	}
}

func TestCrawlDoesNotWaitForAnotherSite(t *testing.T) {
	other := shy(t, "/robots.txt", 100, "604800")
	other.URL = strings.Replace(other.URL, "127.0.0.1", "localhost", 1) // a host is left alone, with all its ports
	f := newFake(t, map[string]string{"/robots.txt": "404", "/": links(other.URL+"/a", "/b"), "/b": links(other.URL + "/c")})
	read, failed, took, err := timed(t, f, "/", func(o *Options) { o.ExternalLinks = true })
	if err != nil || took > 10*time.Second {
		t.Errorf("%v after %v", err, took)
	}
	same(t, "the pages of the site", read, "/ /b")
	if len(failed) != 2 || failed[other.URL+"/a"] != failure.Robots {
		t.Errorf("the other's pages: %v, want robots", failed)
	}
	o := Defaults()
	o.ExternalLinks = true
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, now := crawler()
	m := &memory{}
	if err := c.Crawl(t.Context(), parse(t, f.URL), o, nil, m); err != nil {
		t.Fatal(err)
	}
	for _, r := range m.results {
		if r.Err != nil && (!strings.Contains(r.Err.Error(), "could not be read") || !failure.Of(r.Err).RetryAt.After(now.Now())) {
			t.Errorf("%s: %v; want why its rules are not known, and until when", r.URL, r.Err)
		}
	}
}

func TestList(t *testing.T) {
	f := newFake(t, map[string]string{"/robots.txt": "User-agent: *\nDisallow: /", "/a": links("/c"), "/b": ">@/a"})
	o := Defaults().Reading
	o.Delay = 7 * time.Second
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, now := crawler()
	before, m := now.Now(), &memory{}
	if err := c.List(t.Context(), []Target{{URL: f.URL + "/a"}, {URL: f.URL + "/missing"}, {URL: "ftp://a.example"}, {URL: f.URL + "/b"}}, o, m); err != nil {
		t.Fatal(err)
	}
	read, failed := m.read(f)
	same(t, "the pages", read, "/a /b")
	if len(failed) != 2 || failed["/missing"] != failure.NotFound || failed["ftp://a.example"] != failure.InvalidRequest || len(m.found) != 0 {
		t.Errorf("failed %v, found %v", failed, m.found)
	}
	if took := now.Now().Sub(before); took < 14*time.Second {
		t.Errorf("3 pages 7 seconds apart took %v", took)
	}
}

func TestCrawlEndsWhenItIsCancelled(t *testing.T) {
	f := newFake(t, map[string]string{"/robots.txt": "404", "/": links("/a", "/b"), "/a": links(), "/b": links()})
	o := Defaults()
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, _ := crawler()
	ctx, cancel := context.WithCancel(t.Context())
	m := &memory{stop: func(Result) error { cancel(); return nil }}
	if err := c.Crawl(ctx, parse(t, f.URL), o, nil, m); !errors.Is(err, context.Canceled) {
		t.Errorf("%v, want canceled", err)
	}
}

func TestMap(t *testing.T) {
	f := newFake(t, map[string]string{
		"/robots.txt":  "User-agent: *\nDisallow: /b",
		"/sitemap.xml": `<urlset><url><loc>@/listed?x=1</loc></url><url><loc>@/a</loc></url></urlset>`,
		"/":            "<title>Home</title>" + links("/a", "/b", "/docs/c", "https://other.example/x"),
		"/docs":        links("/a", "/docs/c"),
	})
	c, _ := crawler()
	for name, test := range map[string]struct {
		path string
		set  func(*MapOptions)
		want string
		left int
	}{
		"a site":              {"/", nil, "/=Home /listed?x=1= /a=to /a /b=to /b /docs/c=to /docs/c", 0},
		"below an address":    {"/docs", nil, "/docs= /docs/c=to /docs/c", 0},
		"the whole host":      {"/docs", func(o *MapOptions) { o.Scope = ScopeHost }, "/docs= /listed?x=1= /a=to /a /docs/c=to /docs/c", 0},
		"without the queries": {"/", func(o *MapOptions) { o.IgnoreQuery, o.IncludePaths = true, []string{"^/l"} }, "/listed=", 0},
		"words":               {"/", func(o *MapOptions) { o.Search = "listed x" }, "/listed?x=1=", 0},
		"without a sitemap":   {"/", func(o *MapOptions) { o.Sitemap, o.Limit = Skip, 2 }, "/=Home /a=to /a", 2},
	} {
		o := MapDefaults()
		if test.set != nil {
			test.set(&o)
		}
		if err := o.Compile(); err != nil {
			t.Fatal(err)
		}
		found, err := c.Map(t.Context(), parse(t, f.URL+test.path), o)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range found.Links {
			out = append(out, strings.TrimPrefix(l.URL, f.URL)+"="+l.Text)
		}
		same(t, name, out, test.want)
		if found.Left != test.left {
			t.Errorf("%s: %d are left, want %d", name, found.Left, test.left)
		}
	}
	o := MapDefaults()
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	if found, err := c.Map(t.Context(), parse(t, f.URL+"/lost"), o); !failure.Is(err, failure.NotFound) {
		t.Errorf("a page that is not there: %+v, %v", found, err)
	}
	o.Scope = ScopeHost
	if found, err := c.Map(t.Context(), parse(t, f.URL+"/lost"), o); err != nil || len(found.Links) != 2 {
		t.Errorf("the host of a page that is not there: %+v, %v; want what the sitemap lists", found, err)
	}
}

func TestOptions(t *testing.T) {
	for text, names := range map[string]string{
		`{"scope": "site"}`:                      "scope",
		`{"sitemap": "yes"}`:                     "sitemap",
		`{"limit": 0}`:                           "limit",
		`{"max_depth": -2}`:                      "max_depth",
		`{"include_paths": ["("]}`:               "include_paths",
		`{"exclude_paths": ["("]}`:               "exclude_paths",
		`{"delay": "2h"}`:                        "delay: 2h is not between 0s and 1h",
		`{"concurrency": 51}`:                    "concurrency",
		`{"page": {"formats": ["pdf"]}}`:         "formats",
		`{"page": {"formats": ["raw"], "a": 1}}`: `"page.a"`,
		`{"page": {"actions": [{"press": "Tab"}, {"fill": "#q", "with": "a"}]}}`: "actions.1.fill",
		`{"page": {"body": "q=a"}}`:    "body: ",
		`{"page": {"method": "POST"}}`: "method: ",
		`{"include_paths": ["(` + strings.Repeat("a", 60) + `){900}"], "exclude_paths": ["(` + strings.Repeat("b", 60) + `){900}"]}`: "exclude_paths: ",
	} {
		o := Defaults()
		err := wire.Read([]byte(text), &o)
		if err == nil {
			err = o.Compile()
		}
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), names) {
			t.Errorf("%s: %v, want invalid_request that names %s", text, err, names)
		}
	}
}

func TestSitemaps(t *testing.T) {
	pages, more := parseSitemap([]byte(`<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">
		<url><loc> https://example.com/a?x=1&amp;y=2 </loc><image:image><image:loc>https://example.com/i.png</image:loc></image:image></url><url><loc>https://example.com/b</loc>`))
	if strings.Join(pages, " ") != "https://example.com/a?x=1&y=2 https://example.com/b" || len(more) != 0 {
		t.Errorf("%v, %v", pages, more)
	}
	if pages, _ := parseSitemap([]byte("https://example.com/a\nhttps://example.com/b\n")); len(pages) != 2 {
		t.Errorf("a list of addresses: %v", pages)
	}
}

// A careful log wants pages read again.
type careful struct {
	memory
	again [][]string // paths, for each time it is asked
	left  []int
	at    string
}

func (*careful) Sent(Target) (string, error) { return "", nil }

func (c *careful) Again(left int) ([]Target, error) {
	c.left = append(c.left, left)
	if len(c.left) > len(c.again) {
		return nil, nil
	}
	var out []Target
	for _, path := range c.again[len(c.left)-1] {
		out = append(out, Target{URL: c.at + path})
	}
	return out, nil
}

func TestPagesAreReadAgain(t *testing.T) {
	f := newFake(t, map[string]string{
		"/robots.txt": "User-agent: *\nDisallow: /private",
		"/":           links("/a", "/b", "/c"),
		"/a":          links("/new"), "/b": links(), "/c": links(), "/old": links("/new"), "/private": links(),
	})
	c, _ := crawler()
	log := &careful{at: f.URL, again: [][]string{{"/a", "/old", "/private"}, {"/a"}}}
	o := Defaults()
	o.Limit, o.Concurrency, o.Page.Headers = 3, 1, map[string]string{"X-Key": "k"}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Crawl(t.Context(), parse(t, f.URL+"/"), o, nil, log); err != nil {
		t.Fatal(err)
	}
	read, failed := log.read(f)
	if want := []string{"/", "/a", "/b", "/a", "/old", "/a"}; !slices.Equal(read, want) {
		t.Errorf("read %q, want %q", read, want)
	}
	if len(failed) != 1 || failed["/private"] != failure.Robots {
		t.Errorf("failed: %v", failed)
	}
	if want := []int{2, 0, 0}; !slices.Equal(log.left, want) {
		t.Errorf("%v pages were left, want %v", log.left, want)
	}
	if f.heads["/old"].Get("X-Key") != "k" {
		t.Error("a page read again is asked for without the headers")
	}

	list := &careful{at: f.URL, again: [][]string{{"/b"}}}
	if err := c.List(t.Context(), []Target{{URL: f.URL + "/a"}}, o.Reading, list); err != nil {
		t.Fatal(err)
	}
	if read, _ := list.read(f); !slices.Equal(read, []string{"/a", "/b"}) {
		t.Errorf("of a list: %q", read)
	}
}

// asked is a crawler with a model, and a question about each page.
func asked(m Model, text string) (Crawler, *model.Ask) {
	c, _ := crawler()
	c.Model = m
	q := &model.Ask{Prompt: text}
	if err := q.Compile(); err != nil {
		panic(err)
	}
	return c, q
}

func TestAPageAndAModel(t *testing.T) {
	f := newFake(t, map[string]string{"/": "<title>Plans</title><h1>Plans</h1><p>$20 a month</p>", "/missing": "404"})
	of := func(formats ...string) scrape.Options {
		o := scrape.Defaults()
		o.Formats, o.Summary = formats, true
		if err := o.Compile(); err != nil {
			t.Fatal(err)
		}
		return o
	}
	fake := &model.Fake{}
	c, q := asked(fake, "The price")
	o := of()
	o.Ask = q
	page, err := c.Read(t.Context(), f.URL, o)
	if err != nil {
		t.Fatal(err)
	}
	if said := page.Model; said == nil || said.Name != model.FakeName || string(said.Answer) != `{"asked":"The price"}` || said.Summary != "About Plans" || said.Tokens() != 107 || page.Text() != "" || page.Title != "Plans" {
		t.Errorf("%+v, %+v", page.Document, said)
	}
	if told := fake.Told(); len(told) != 1 || told[0] != "# Plans\n\n$20 a month" {
		t.Errorf("the model was told %q", told)
	}
	if page, err := c.Read(t.Context(), f.URL, of(scrape.Markdown)); err != nil || page.Text() == "" || page.Model.Answer != nil {
		t.Errorf("with the page's Markdown: %+v, %v", page, err)
	}

	before := len(f.asked)
	c.Model = nil
	if _, err := c.Read(t.Context(), f.URL, o); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "WEBB_MODEL_URL") {
		t.Errorf("without a model: %v", err)
	}
	c.Model = &model.Fake{Busy: failure.New(failure.Model, "used up")}
	if _, err := c.Read(t.Context(), f.URL, o); !failure.Is(err, failure.Model) {
		t.Errorf("with a model that is not to be asked: %v", err)
	}
	if len(f.asked) != before {
		t.Error("a page was read that no model could be asked about")
	}
	o.Ask, o.Summary, o.Formats = nil, false, []string{scrape.Markdown}
	if page, err := c.Read(t.Context(), f.URL, o); err != nil || page.Model != nil {
		t.Errorf("a page that no model is asked about: %+v, %v", page, err)
	}
	fake = &model.Fake{}
	c.Model = fake
	if _, err := c.Read(t.Context(), f.URL+"/missing", of()); !failure.Is(err, failure.NotFound) || len(fake.Told()) != 0 {
		t.Errorf("a page that is not there: %v, and the model was told %q", err, fake.Told())
	}
}

func TestACrawlAndAModel(t *testing.T) {
	f := newFake(t, map[string]string{"/robots.txt": "404", "/": links("/docs/a"), "/docs/a": links("/docs/b"), "/docs/b": links()})
	crawl := func(m *model.Fake, set func(*Options)) *memory {
		t.Helper()
		c, q := asked(m, "What is it?")
		o := Defaults()
		o.Concurrency, o.Page.Ask, o.Page.Formats = 1, q, nil
		if set != nil {
			set(&o)
		}
		if err := o.Compile(); err != nil {
			t.Fatal(err)
		}
		log := &memory{}
		if err := c.Crawl(t.Context(), parse(t, f.URL), o, nil, log); err != nil {
			t.Fatal(err)
		}
		return log
	}
	m := &model.Fake{}
	log := crawl(m, nil)
	read, failed := log.read(f)
	if same(t, "the pages read", read, " /docs/a /docs/b"); len(failed) != 0 || len(m.Told()) != 3 {
		t.Errorf("failures: %v, and the model was told %q", failed, m.Told())
	}
	for _, r := range log.results {
		if r.Page.Model == nil || r.Page.Text() != "" {
			t.Errorf("%+v", r.Page.Document)
		}
	}

	// A model that fails does not hide the site from the crawl.
	read, failed = crawl(&model.Fake{Fails: failure.New(failure.Model, "it is out of reach")}, nil).read(f)
	if len(read) != 0 || len(failed) != 3 || failed["/docs/b"] != failure.Model {
		t.Errorf("without answers: %v read, failures %v", read, failed)
	}

	// The start page is read for its links here, and is not a result.
	m = &model.Fake{}
	read, _ = crawl(m, func(o *Options) { o.IncludePaths = []string{"^/docs/"} }).read(f)
	if same(t, "the pages below /docs", read, "/docs/a /docs/b"); len(m.Told()) != 2 {
		t.Errorf("the model was told %q", m.Told())
	}
}
