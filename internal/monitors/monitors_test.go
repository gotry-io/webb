package monitors

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

var start = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// A bench is a site whose pages the test writes, and a server that watches it. A page is
// its HTML, a status when it begins with a number, or a redirect when it begins with ">".
// One of several texts divided by "|" shows each in turn.
type bench struct {
	t *testing.T
	*Runner
	site   string
	server *httptest.Server
	now    *clock.Fake
	seen   int64 // the last change looked at

	mu    sync.Mutex
	pages map[string]string
	asked []string
	sent  []string // messages, as in "example.com: changed /a, new /b"
	last  notify.Message
	down  error  // why none can be sent
	then  func() // is done once a message was sent
}

// Allowed lets every destination be.
func (b *bench) Allowed(notify.Destination) error { return nil }

// Send keeps a message.
func (b *bench) Send(_ context.Context, to notify.Destination, m notify.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.down != nil {
		return b.down
	}
	var what []string
	for _, c := range m.Changes {
		what = append(what, c.Kind+" "+strings.TrimPrefix(c.URL, b.site))
	}
	slices.Sort(what)
	b.last = m
	b.sent = append(b.sent, fmt.Sprintf("%s: %s", strings.Split(to.String(), "/")[2], strings.Join(what, ", ")))
	if b.then != nil {
		b.then()
	}
	return nil
}

func newBench(t *testing.T, pages map[string]string) *bench {
	b := &bench{t: t, pages: pages, now: clock.NewFake(start)}
	s := httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(s.Close)
	b.site, b.server = s.URL, s
	held, err := store.Open(t.TempDir(), b.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Close() })
	b.Runner = newRunner(held, b.fresh(), nil, b, slog.New(slog.DiscardHandler))
	t.Cleanup(b.Close)
	return b
}

// fresh is what reads the site, by a client that asked for nothing yet.
func (b *bench) fresh() site.Crawler {
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Hosts: []string{"127.0.0.1"}}, Clock: b.now})
	return site.Crawler{Client: c, Reader: scrape.NewReader(c, nil)}
}

// files are the types of what is served as it is, by the ends of the paths.
var files = map[string]string{".json": "application/json", ".zip": "application/zip", ".pdf": "application/pdf"}

func (b *bench) serve(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	path := r.URL.Path
	b.asked = append(b.asked, path)
	page, ok := b.pages[path]
	if turns := strings.Split(page, "|"); len(turns) > 1 {
		page = turns[0]
		b.pages[path] = strings.Join(append(turns[1:], page), "|")
	}
	var status int
	switch {
	case !ok:
		http.NotFound(w, r)
	case strings.HasPrefix(page, ">"):
		http.Redirect(w, r, page[1:], http.StatusFound)
	default:
		if n, _ := fmt.Sscanf(page, "%d", &status); n == 1 {
			w.WriteHeader(status)
			return
		}
		if kind := files[filepath.Ext(path)]; kind != "" {
			w.Header().Set("Content-Type", kind)
			io.WriteString(w, page)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>%s</title><main>%s</main>", path, page)
	}
}

// show changes the site, a page given as "" being taken away.
func (b *bench) show(pages map[string]string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for path, page := range pages {
		if b.pages[path] = page; page == "" {
			delete(b.pages, path)
		}
	}
	b.asked = nil
}

func (b *bench) put(name, definition string) {
	b.t.Helper()
	if _, err := b.Put(b.t.Context(), name, []byte(strings.ReplaceAll(definition, "@", b.site))); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) monitor(name string) *store.Monitor {
	b.t.Helper()
	m, err := b.store.Monitor(b.t.Context(), name)
	if err != nil {
		b.t.Fatal(err)
	}
	return m
}

// comes makes the next check of a monitor at a time of its schedule, and those that come
// before it, and returns what was found.
func (b *bench) comes(name string) string {
	b.t.Helper()
	for {
		all := b.monitor(name).All.IsZero()
		b.once(name)
		if all {
			return b.found(name)
		}
	}
}

// once makes the next check of a monitor when it is due, whatever for.
func (b *bench) once(name string) {
	b.t.Helper()
	m := b.monitor(name)
	if wait := m.Due.Sub(b.now.Now()); wait > 0 {
		b.now.Advance(wait)
	}
	b.check(b.t.Context(), m)
}

// found are the changes since they were last looked at, as in "changed /a, new /b". Those
// that are held back are in brackets.
func (b *bench) found(name string) string {
	b.t.Helper()
	changes, err := b.store.Changes(b.t.Context(), name, nil, b.seen, 1<<20)
	if err != nil {
		b.t.Fatal(err)
	}
	var out []string
	for _, c := range changes {
		b.seen = c.ID
		what := string(c.Kind) + " " + strings.TrimPrefix(c.URL, b.site)
		if c.Failure != nil {
			what += " " + string(c.Failure.Code)
		}
		if c.HeldBack {
			what = "(" + what + ")"
		}
		out = append(out, what)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// stands says how the monitor's pages stand, as in "/a same, /b failed".
func (b *bench) stands(name string) string {
	b.t.Helper()
	pages, _, err := b.store.Watched(b.t.Context(), name, 0, 1000)
	if err != nil {
		b.t.Fatal(err)
	}
	var out []string
	for _, p := range pages {
		out = append(out, strings.TrimPrefix(p.URL, b.site)+" "+string(p.State))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func (b *bench) want(what, got, want string) {
	b.t.Helper()
	if got != want {
		b.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func TestAListedPage(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/b": "one"})
	b.put("m", `{"urls": ["@/a", "@/b"], "schedule": "every 30m"}`)
	b.want("the first check", b.comes("m"), "initial /a, initial /b")
	b.want("nothing happened", b.comes("m"), "")
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || !p.Changed.IsZero() || p.Read.IsZero() {
		t.Errorf("a page that never changed: %+v, %v", p, err)
	}

	b.show(map[string]string{"/a": "two"})
	b.want("a page changed", b.comes("m"), "changed /a")
	if n := strings.Count(strings.Join(b.asked, " "), "/a"); n != 2 {
		t.Errorf("a page that changed was read %d times, want 2", n)
	}
	b.want("they stand", b.stands("m"), "/a changed, /b same")
	b.want("afterwards", b.comes("m"), "")

	all, err := b.store.Changes(t.Context(), "m", nil, 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.store.Change(t.Context(), all[len(all)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(c.Before), "one") || !strings.Contains(string(c.After), "two") || !strings.Contains(string(c.Original), "<main>two") || c.Type != "text/html" || c.Title != "/a" || c.Difference == nil {
		t.Errorf("the change is kept as %s, %s, %s, %s, %q", c.Before, c.After, c.Original, c.Type, c.Title)
	}
	checks, err := b.store.Checks(t.Context(), "m")
	if err != nil || len(checks) != 4 || checks[1].Counts[store.Changed] != 1 || checks[1].Counts[store.Same] != 1 {
		t.Errorf("%+v, %v", checks, err)
	}
}

// A screen is a browser that shows what a page sent and what its scripts add.
type screen struct {
	client *fetch.Client
	mu     sync.Mutex
	adds   string
	broken bool
	less   int // how many more times it shows next to nothing of the page
	shown  int
	anew   []bool // whether each was to have all from the sites
}

func (s *screen) Turn(context.Context, bool) (func(), error) { return func() {}, nil }

func (s *screen) Spare() (func(), <-chan struct{}) { return nil, nil }

func (s *screen) Show(ctx context.Context, v scrape.View) (*scrape.Rendering, error) {
	if err := v.Wait(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.anew = append(s.anew, v.Options.Anew)
	if s.shown++; s.broken {
		return nil, failure.New(failure.Browser, "the browser did not start")
	}
	sent, err := s.client.Get(ctx, fetch.Request{URL: v.URL})
	if err != nil {
		return nil, err
	}
	if s.less > 0 {
		s.less--
		sent.Body = []byte("<main>Loading</main>")
	}
	sent.Body = bytes.ReplaceAll(sent.Body, []byte("</main>"), []byte("<p>"+s.adds+"</p></main>"))
	return &scrape.Rendering{Response: *sent}, nil
}

func TestPagesAreReadTheSameWayEachTime(t *testing.T) {
	pages, list := map[string]string{}, []string{}
	for i := range 8 {
		path := fmt.Sprintf("/%d", i)
		pages[path] = "<p>" + strings.Repeat("What a plan costs. ", 60) + "</p><script src=/s.js></script>"
		list = append(list, `"@`+path+`"`)
	}
	all := func(status string) string {
		var out []string
		for i := range 8 {
			out = append(out, fmt.Sprintf("/%d %s", i, status))
		}
		return strings.Join(out, ", ")
	}
	b := newBench(t, pages)
	s := &screen{client: b.crawler.Client, adds: "Seen"}
	b.crawler.Reader = scrape.NewReader(s.client, s)
	b.put("m", `{"urls": [`+strings.Join(list, ",")+`], "schedule": "every 1h"}`)
	b.comes("m")
	for range 2 {
		b.want("nothing happened", b.comes("m"), "")
	}
	if s.shown != 3*8 {
		t.Errorf("in three checks of 8 pages, %d were shown in the browser", s.shown)
	}
	s.broken = true
	b.want("what the scripts add did not go", b.comes("m"), "")
	b.want("they are unknown", b.stands("m"), all("failed"))
	s.broken, s.adds = false, ""
	if got := strings.Count(b.comes("m"), "changed"); got != 8 {
		t.Errorf("%d pages changed, want 8", got)
	}
	s.broken = true
	b.comes("m")
	b.want("the scripts add nothing", b.stands("m"), all("same"))
}

// A change is confirmed by what the sites send then. A script that was kept of an earlier reading
// could show the same mistake twice.
func TestTheSecondReadingHasAllAnew(t *testing.T) {
	page := "<p>" + strings.Repeat("What a plan costs. ", 60) + "</p><script src=/s.js></script>"
	b := newBench(t, map[string]string{"/a": page})
	s := &screen{client: b.crawler.Client, adds: "$20"}
	b.crawler.Reader = scrape.NewReader(s.client, s)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	b.comes("m")
	s.adds = "$25"
	b.want("the price changed", b.comes("m"), "changed /a")
	if want := []bool{false, false, true}; !slices.Equal(s.anew, want) {
		t.Errorf("the page was read anew: %v, want %v", s.anew, want)
	}
}

// What the server sent stands in for a page of which Chromium shows next to nothing. That it
// lacks what the scripts add is no news, until it has lacked it for a day.
func TestAPageOfWhichChromiumShowsLess(t *testing.T) {
	page := "<p>" + strings.Repeat("What a plan costs. ", 60) + "</p><p>$%d</p><script src=/s.js></script>"
	b := newBench(t, map[string]string{"/a": fmt.Sprintf(page, 20)})
	s := &screen{client: b.crawler.Client, adds: "Guides"}
	b.crawler.Reader = scrape.NewReader(s.client, s)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	b.comes("m")

	const always = 1000
	s.less = always
	b.want("Chromium shows less", b.comes("m"), "")
	b.want("the page can be read", b.stands("m"), "/a same")
	b.show(map[string]string{"/a": fmt.Sprintf(page, 25)})
	b.want("something else changed", b.comes("m"), "changed /a")
	c, err := b.store.Change(t.Context(), b.seen)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(c.Difference); !strings.Contains(got, `"added":1,"removed":1`) || !strings.Contains(string(c.After), "Guides") || strings.Contains(string(c.After), "bare") {
		t.Errorf("%s, and the page says %s, want the price alone", got, c.After)
	}
	s.less = 0
	b.want("Chromium shows it all again", b.comes("m"), "")

	s.less, s.adds = 1, ""
	b.show(map[string]string{"/a": fmt.Sprintf(page, 30)})
	b.want("it does so for the second read, which lacks the same", b.comes("m"), "changed /a")
	if c, err = b.store.Change(t.Context(), b.seen); err != nil || !strings.Contains(string(c.After), "Guides") {
		t.Errorf("%v, and the page says %s, want what one of the reads could not know of", err, c.After)
	}
	s.adds = "Guides"
	b.want("the scripts add it again", b.comes("m"), "")

	s.less = always
	b.want("and less", b.comes("m"), "")
	told := 0
	for ; b.comes("m") == ""; told++ {
		if told == 30 {
			t.Fatal("it is never told")
		}
	}
	if told < 21 || told > 24 {
		t.Errorf("told after %d hours, want a day", told+1)
	}
}

// The page of a site that turns Chromium away is known without it once both showed the same.
func TestWithoutTheBrowser(t *testing.T) {
	costs := func(price string) map[string]string {
		return map[string]string{"/a": "<p>" + strings.Repeat("What a plan costs. ", 60) + "</p><p>" + price + "</p><script src=/s.js></script>"}
	}
	b := newBench(t, costs("10"))
	s := &screen{client: b.crawler.Client, broken: true}
	b.crawler.Reader = scrape.NewReader(s.client, s)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	b.comes("m")
	b.want("whether the scripts add something is not known", b.stands("m"), "/a failed")
	if pages, _, err := b.store.Watched(t.Context(), "m", 0, 10); err != nil || !strings.Contains(pages[0].Failure.Message, "never") {
		t.Errorf("%+v, %v; want what helps", pages, err)
	}
	s.broken = false
	b.comes("m")
	s.broken = true
	b.show(costs("9"))
	b.want("the server sends all there is", b.comes("m"), "changed /a")
	s.broken, s.adds = false, "Or 8"
	b.want("the scripts add something now", b.comes("m"), "changed /a")
	s.broken = true
	b.show(costs("7"))
	b.want("what they add is not known", b.comes("m"), "")
	b.want("so the page is not", b.stands("m"), "/a failed")
}

// A page whose scripts added nothing is known by what the server sends, for a while.
func TestAPageThatNeedsNoBrowser(t *testing.T) {
	page := func(price, script string) map[string]string {
		return map[string]string{"/a": "<p>" + strings.Repeat("What a plan costs. ", 60) + "</p><p>" + price + "</p><script src=" + script + "></script>"}
	}
	b := newBench(t, page("10", "/s.js"))
	s := &screen{client: b.crawler.Client}
	b.crawler.Reader = scrape.NewReader(s.client, s)
	shown := func(what string, checks, want int, found string) {
		t.Helper()
		before := s.shown
		var all []string
		for range checks {
			if got := b.comes("m"); got != "" {
				all = append(all, got)
			}
		}
		b.want(what, strings.Join(all, ", "), found)
		if got := s.shown - before; got != want {
			t.Errorf("%s: shown in the browser %d times in %d checks, want %d", what, got, checks, want)
		}
	}
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	shown("the first reading", 1, 1, "initial /a")
	shown("the server sends the same", 9, 0, "")
	shown("one in ten is looked at all the same", 10, 1, "")
	b.show(page("9", "/s.js"))
	shown("it says something else", 1, 2, "changed /a")
	shown("which is known then", 9, 0, "")
	b.comes("m")
	b.show(page("9", "/other.js"))
	shown("it has another script", 1, 1, "")
	shown("which adds nothing either", 9, 0, "")
	s.adds = "Seen"
	shown("a script that begins to add something is found out", 1, 2, "changed /a")
	shown("and the page is shown each time from then on", 5, 5, "")

	b.put("daily", `{"urls": ["@/a"], "schedule": "every 24h"}`)
	s.adds = ""
	b.comes("daily")
	b.comes("daily") // which comes at a time of the schedule
	before := s.shown
	for range 4 {
		b.comes("daily")
	}
	if got := s.shown - before; got != 4 {
		t.Errorf("shown %d times in 4 checks a day apart, want 4", got)
	}
}

func TestABrowserThatIsNew(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "<p>What a plan costs</p><script src=/s.js></script>"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	b.comes("m")
	s := &screen{client: b.crawler.Client, adds: "Seen"}
	b.crawler.Reader = scrape.NewReader(s.client, s)
	b.want("the page is held anew", b.comes("m"), "initial /a")
	s.adds = "Seen by two"
	b.want("it is compared from then on", b.comes("m"), "changed /a")
}

func TestValuesAndEntries(t *testing.T) {
	page := func(price, posts string) string { return `<p class="price">` + price + `</p><p>` + posts + `</p>` }
	first := page("$20", `<a href="/1">One</a>`)
	b := newBench(t, map[string]string{"/a": first})
	b.put("price", `{"urls": ["@/a"], "schedule": "every 1h", "page": {"fields": {"price": ".price"}}}`)
	b.put("posts", `{"urls": ["@/a"], "schedule": "every 1h", "page": {"entries": {"selector": "a", "key": "url", "fields": {"url": {"attribute": "href"}, "title": {}}}}}`)
	b.comes("price")
	b.comes("posts")

	last := func(name string) string {
		t.Helper()
		all, err := b.store.Changes(t.Context(), name, nil, 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(all[len(all)-1].Difference), b.site, "")
	}
	b.show(map[string]string{"/a": page("$20", `<a href="/2">Two</a> <a href="/1">One, again</a>`)})
	b.want("the price stands", b.comes("price"), "")
	b.want("a post came", b.comes("posts"), "changed /a")
	b.want("which one", last("posts"), `{"entries":[{"key":"/2","fields":{"title":"Two","url":"/2"},"op":"added"}]}`)

	b.show(map[string]string{"/a": page("$25", `<a href="/2">Two</a>`)})
	b.want("the price changed", b.comes("price"), "changed /a")
	b.want("from what to what", last("price"), `{"fields":[{"name":"price","before":"$20","after":"$25"}]}`)
	b.want("a post that left", b.comes("posts"), "")

	b.show(map[string]string{"/a": `<p>We are moving</p>`})
	b.want("no price", b.comes("price"), "")
	b.want("is no change", b.stands("price"), "/a failed")
}

func TestWhatTwoReadsDisagreeOnIsNoChange(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/b": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 30m"}`)
	b.put("n", `{"urls": ["@/b"], "schedule": "every 30m"}`)
	b.comes("m")
	b.comes("n")
	b.show(map[string]string{"/a": "two|three"})
	b.want("two reads", b.comes("m"), "")
	p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a")
	if err != nil || p.State != store.Same || p.Aside == nil || p.Doubt != nil {
		t.Errorf("%+v, %v", p, err)
	}
	b.show(map[string]string{"/b": "two|503"})
	b.want("the second failed", b.comes("n"), "")
	b.want("it stands", b.stands("n"), "/b failed")
}

func TestAPageNearTheBoundOfItsMainContent(t *testing.T) {
	// With $20 its main holds less than a quarter of the page, and with $200 it does not.
	page := func(price string) string {
		return "It costs " + price + "</main><div>" + strings.Repeat("menu", 8) + "</div><main>"
	}
	b := newBench(t, map[string]string{"/all": page("$20"), "/main": page("$200")})
	b.put("m", `{"urls": ["@/all", "@/main"], "schedule": "every 1h"}`)
	b.comes("m")
	differs := func(path string) string {
		t.Helper()
		changes, err := b.store.Changes(t.Context(), "m", nil, 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		slices.Reverse(changes)
		i := slices.IndexFunc(changes, func(c *store.Change) bool { return c.URL == b.site+path })
		var d compare.Difference
		if err := json.Unmarshal(changes[i].Difference, &d); err != nil {
			t.Fatal(err)
		}
		return d.Text(1000)
	}

	b.show(map[string]string{"/all": page("$200"), "/main": page("$20")})
	b.want("the price changed", b.comes("m"), "changed /all, changed /main")
	if got := differs("/all"); strings.Contains(got, "- menu") || !strings.Contains(got, "+ It costs $200") {
		t.Errorf("all of a page seems to have lost its menu:\n%s", got)
	}
	if got := differs("/main"); !strings.Contains(got, "+ menu") {
		t.Errorf("what left the main content is not told:\n%s", got)
	}
	b.want("afterwards", b.comes("m"), "")
	b.show(map[string]string{"/main": page("$200")})
	b.want("the price changed again", b.comes("m"), "changed /main")
	if got := differs("/main"); strings.Contains(got, "- menu") {
		t.Errorf("a page that is watched whole seems to have lost its menu:\n%s", got)
	}

	b.put("m", `{"urls": ["@/all", "@/main"], "schedule": "every 1h", "page": {"exclude": [".ad"]}}`)
	b.want("its definition is written anew", b.comes("m"), "")
}

func TestAPageThatCannotBeRead(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a", "@/never"], "schedule": "every 30m"}`)
	b.show(map[string]string{"/never": "403"})
	b.want("the first check", b.comes("m"), "initial /a")
	b.show(map[string]string{"/a": "500"})
	b.want("once", b.comes("m"), "")
	b.want("a page that was never read, the third time", b.comes("m"), "failed /never refused")
	b.want("the third time", b.comes("m"), "failed /a http_error")
	if m := b.monitor("m"); m.Failing != 2 || m.Pages != 2 {
		t.Errorf("%+v", m)
	}
	// Both are read less and less often, up to once a day, and the monitor waits for them.
	last := b.now.Now()
	for range 12 {
		b.want("later", b.comes("m"), "")
	}
	if waited := b.now.Now().Sub(last); waited < 2*24*time.Hour || waited > 6*24*time.Hour {
		t.Errorf("pages that keep failing were read 12 times in %s", waited)
	}
	b.show(map[string]string{"/a": "two", "/never": "one"})
	b.now.Advance(24 * time.Hour)
	b.want("they can be read", b.comes("m"), "changed /a, initial /never, recovered /a, recovered /never")
	last = b.now.Now()
	b.comes("m")
	if waited := b.now.Now().Sub(last); waited > 30*time.Minute {
		t.Errorf("a page that can be read again is read after %s", waited)
	}
}

// asks makes the next check of a monitor, whatever for, and says how long after the last one
// it came, to the minute, and what was asked for.
func (b *bench) asks(name string) string {
	b.t.Helper()
	b.show(nil)
	last := b.now.Now()
	b.once(name)
	slices.Sort(b.asked)
	return fmt.Sprintf("%s %s", b.now.Now().Sub(last).Round(time.Minute), strings.Join(slices.Compact(b.asked), " "))
}

func TestAFailureThatMayPass(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/b": "one", "/c": "one"})
	b.put("m", `{"urls": ["@/a", "@/b", "@/c"], "schedule": "every 24h"}`)
	b.comes("m")
	b.show(map[string]string{"/a": "500", "/c": "403"})
	b.once("m")
	due := b.now.Now().Add(24 * time.Hour)
	b.want("they stand", b.stands("m"), "/a failed, /b same, /c failed")
	b.want("the one that may be well is read again", b.asks("m"), "5m0s /a")
	b.show(map[string]string{"/a": "two"})
	b.want("and once more", b.asks("m"), "1h0m0s /a")
	b.want("it is well", b.found("m"), "changed /a")
	if m := b.monitor("m"); m.Due.Sub(due).Abs() > time.Minute || !m.All.IsZero() {
		t.Errorf("then all are due %s, not %s", m.Due, due)
	}

	// While it lasts, it is told after three times of the schedule, and then left to it.
	b.show(map[string]string{"/a": "500"})
	for range 2 {
		b.once("m")
		b.want("again", b.asks("m"), "5m0s /a")
		b.want("again", b.asks("m"), "1h0m0s /a")
	}
	b.want("nobody is told yet", b.found("m"), "failed /c refused")
	b.once("m")
	b.want("the third day", b.found("m"), "failed /a http_error")
	if m := b.monitor("m"); !m.All.IsZero() {
		t.Errorf("a failure that was told is looked at %s, before %s", m.Due, m.All)
	}
}

func TestReadingAgainKeepsToTheSchedule(t *testing.T) {
	for schedule, want := range map[string]string{"every 30m": "5m0s", "every 5m": "", "every 1h from 8:00 to 8:04": ""} {
		b := newBench(t, map[string]string{"/a": "one", "/b": "one"})
		b.put("m", `{"urls": ["@/a", "@/b"], "schedule": "`+schedule+`"}`)
		b.comes("m")
		b.show(map[string]string{"/a": "500"})
		b.once("m")
		if want != "" {
			b.want(schedule, b.asks("m"), want+" /a")
		}
		b.want(schedule+": then all are", strings.Fields(b.asks("m"))[1], "/a")
		b.want(schedule+": with the other", b.stands("m"), "/a failed, /b same")
		if len(b.asked) < 2 || !slices.Contains(b.asked, "/b") {
			t.Errorf("%s: asked for %q", schedule, b.asked)
		}
	}
}

// Pages fail one after the other, as each takes its time. None is forgotten because another one
// is read again before it.
func TestPagesThatFailOneAfterTheOther(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/b": "one", "/c": "one"})
	b.put("m", `{"urls": ["@/a", "@/b", "@/c"], "schedule": "every 24h"}`)
	b.comes("m")
	b.show(map[string]string{"/a": "500", "/b": "500"})
	b.once("m")
	due := b.monitor("m").All
	p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/b")
	if err != nil {
		t.Fatal(err)
	}
	p.Due = p.Due.Add(3 * time.Minute)
	if err := b.store.Watch(t.Context(), "m", p); err != nil {
		t.Fatal(err)
	}
	b.show(map[string]string{"/a": "two", "/b": "two"})
	b.want("the first one", b.asks("m"), "5m0s /a")
	b.want("the second one", b.asks("m"), "3m0s /b")
	b.want("both are well", b.found("m"), "changed /a, changed /b")
	if m := b.monitor("m"); m.Due.Sub(due).Abs() > time.Minute || !m.All.IsZero() {
		t.Errorf("then all are due %s, not %s", m.Due, due)
	}
}

func TestWhenPagesAreReadAgain(t *testing.T) {
	for _, c := range []struct {
		retries []time.Duration
		at      time.Duration
	}{
		{nil, 0},
		{[]time.Duration{5 * time.Minute}, 5 * time.Minute},
		{[]time.Duration{340 * time.Second, 5 * time.Minute, 361 * time.Second}, 340 * time.Second}, // those of one minute
		{[]time.Duration{time.Hour, 5 * time.Minute}, 5 * time.Minute},
		{[]time.Duration{24 * time.Hour}, 0}, // with all
		{[]time.Duration{24*time.Hour - 30*time.Second, 24 * time.Hour}, 24*time.Hour - 30*time.Second},
	} {
		ch, want := &check{}, time.Time{}
		for _, r := range c.retries {
			ch.retries = append(ch.retries, start.Add(r))
		}
		if c.at > 0 {
			want = start.Add(c.at)
		}
		if at := ch.retry(start.Add(24 * time.Hour)); !at.Equal(want) {
			t.Errorf("%v: at %s, not %s", c.retries, at, want)
		}
	}
}

func TestWhatMayPassIsReadAgain(t *testing.T) {
	d, err := read([]byte(`{"urls": ["https://example.com/"], "schedule": "every 24h"}`))
	if err != nil {
		t.Fatal(err)
	}
	now := clock.NewFake(start)
	c := &check{Runner: &Runner{clock: now}, monitor: &store.Monitor{Name: "m"}, def: d}
	for code, passes := range map[failure.Code]bool{failure.Network: true, failure.Timeout: true, failure.Busy: true, failure.Browser: true, failure.Refused: false, failure.NotFound: false, failure.Empty: false} {
		want := time.Time{}
		if passes {
			want = now.Now().Add(pauses[0])
		}
		if got := c.sooner(0, failure.New(code, "why")); !got.Equal(want) {
			t.Errorf("%s: read again at %s, want %s", code, got, want)
		}
	}
}

func TestReadingASiteAgain(t *testing.T) {
	b := newBench(t, map[string]string{"/": `<p>Start</p><a href="/a">a</a>`, "/a": "one"})
	b.put("m", `{"site": "@/", "schedule": "every 24h"}`)
	b.comes("m")
	due := b.monitor("m").Due.Add(24 * time.Hour)
	b.show(map[string]string{"/": "500"})
	b.once("m")
	last := b.now.Now()
	b.once("m")
	if m := b.monitor("m"); b.now.Now().Sub(last).Round(time.Minute) != 5*time.Minute || m.Failures != 1 {
		t.Errorf("read again after %s, with %d failures", b.now.Now().Sub(last), m.Failures)
	}
	b.show(map[string]string{"/": `<p>Start</p><a href="/a">a</a>`, "/a": "two"})
	b.once("m")
	b.want("the site is there", b.found("m"), "changed /a")
	if m := b.monitor("m"); m.Due.Sub(due).Abs() > time.Minute || m.Failures != 0 || !m.All.IsZero() {
		t.Errorf("it is due %s, not %s, after %d failures", m.Due, due, m.Failures)
	}
}

// Reading two pages of a site takes longer than the time that is left here.
func TestATimeThatComesWhileReadingAgain(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/b": "one", "/c": "one"})
	b.put("m", `{"urls": ["@/a", "@/b", "@/c"], "schedule": "every 24h"}`)
	b.comes("m")
	b.show(map[string]string{"/a": "500", "/b": "500"})
	b.once("m")
	m := b.monitor("m")
	m.All = m.Due.Add(100 * time.Millisecond)
	if err := b.store.EndCheck(t.Context(), m, &store.Check{Started: b.now.Now(), Ended: b.now.Now()}); err != nil {
		t.Fatal(err)
	}
	b.want("those that failed", b.asks("m"), "5m0s /a /b")
	b.want("and then all, at once", b.asks("m"), "0s /a /b /c")
}

// What somebody asks for, or what comes late, is a check of all.
func TestReadingAgainGivesWay(t *testing.T) {
	for what, do := range map[string]func(b *bench){
		"by hand": func(b *bench) {
			if err := b.Check(t.Context(), "m"); err != nil {
				t.Fatal(err)
			}
		},
		"late": func(b *bench) { b.now.Advance(25 * time.Hour) },
	} {
		b := newBench(t, map[string]string{"/a": "one", "/b": "one"})
		b.put("m", `{"urls": ["@/a", "@/b"], "schedule": "every 24h"}`)
		b.comes("m")
		b.show(map[string]string{"/a": "500"})
		b.once("m")
		b.show(nil)
		do(b)
		b.once("m")
		if !slices.Contains(b.asked, "/a") || !slices.Contains(b.asked, "/b") {
			t.Errorf("%s: asked for %q", what, b.asked)
		}
	}
}

// A page of 100 KB can become Markdown of more than is compared.
func TestAPageThatIsTooLargeToCompare(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 30m"}`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.show(map[string]string{"/a": `<base href="https://example.com/` + strings.Repeat("a", 2000) + `/">` + strings.Repeat("<a href=b>c</a> ", compare.MaxMarkdown/2000)})
	b.want("once", b.comes("m"), "")
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || !strings.Contains(p.Failure.Message, "Markdown is larger than 10 MB") {
		t.Errorf("%+v, %v", p.Failure, err)
	}
}

func TestAnOutageOfItsOwn(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/": "one"})
	other := httptest.NewServer(http.HandlerFunc(b.serve))
	defer other.Close()
	b.put("a", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	b.put("s", `{"site": "@/", "schedule": "every 1h"}`)
	b.put("o", `{"urls": ["`+other.URL+`/a"], "schedule": "every 1h"}`)
	for _, name := range []string{"a", "s", "o"} {
		b.comes(name)
	}

	b.server.Close()
	b.want("one failure", b.comes("a"), "")
	b.want("two failures", b.comes("a"), "")
	b.want("a site that is down", b.comes("a"), "failed /a network")

	other.Close()
	for range 5 {
		b.want("an outage", b.comes("s"), "")
		b.want("an outage", b.comes("o"), "")
	}
	if m := b.monitor("s"); m.Failure == nil || !strings.Contains(m.Failure.Message, "offline") {
		t.Errorf("a site during an outage: %v", m.Failure)
	}
	b.want("a page during an outage", b.stands("o"), other.URL+"/a failed")
}

func TestAListedPageThatIsGone(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 30m"}`)
	b.comes("m")
	b.show(map[string]string{"/a": ""})
	b.want("once", b.comes("m"), "")
	b.want("it stands", b.stands("m"), "/a failed")
	b.want("twice", b.comes("m"), "removed /a not_found")
	for range 4 {
		b.want("it stays away", b.comes("m"), "")
	}
	b.want("it stands", b.stands("m"), "/a removed")
	b.show(map[string]string{"/a": "one"})
	b.now.Advance(24 * time.Hour)
	b.want("it is back", b.comes("m"), "recovered /a")
}

func TestAPageThatAppears(t *testing.T) {
	b := newBench(t, map[string]string{"/b": "one"})
	b.put("m", `{"urls": ["@/a", "@/b", "@/c"], "schedule": "every 30m", "notify": ["`+hook+`"]}`)
	b.show(map[string]string{"/c": "500"})
	b.want("the first check", b.comes("m"), "initial /b")
	b.want("they stand", b.stands("m"), "/a failed, /b new, /c failed")
	b.show(map[string]string{"/a": "one", "/c": "one"})
	b.want("one was not there, and of the other nobody knows", b.comes("m"), "initial /c, new /a")
	b.want("it is told", b.tells(), "hook.example: new /a")

	// It is looked for at each time of the schedule, however long that takes.
	b.put("n", `{"urls": ["@/d"], "schedule": "every 30m", "notify_when": ["page has 'open'"]}`)
	b.want("twice", b.comes("n")+b.comes("n"), "")
	b.want("the third time", b.comes("n"), "failed /d not_found")
	for range 5 {
		last := b.now.Now()
		b.want("nothing yet", b.comes("n"), "")
		if waited := b.now.Now().Sub(last); waited > 31*time.Minute {
			t.Errorf("the next check came after %s", waited)
		}
	}
	b.show(map[string]string{"/d": "We are open"})
	b.want("it is there", b.comes("n"), "new /d")

	b.put("s", `{"site": "@/site/", "schedule": "every 1h"}`)
	b.want("no site yet", b.comes("s")+b.comes("s")+b.comes("s"), "failed /site/ not_found")
	b.show(map[string]string{"/site/": `<p>Start</p><a href="/site/a">a</a> <a href="/site/b">b</a>`, "/site/a": "one"})
	b.want("a site appears", b.comes("s"), "initial /site/a, new /site/")
	b.show(map[string]string{"/site/b": "one"})
	b.want("what a link led to", b.comes("s"), "new /site/b")
}

func TestASite(t *testing.T) {
	b := newBench(t, map[string]string{
		"/":  `<p>Start</p><a href="/a">a</a> <a href="/b">b</a> <a href="/gone">gone</a>`,
		"/a": "one", "/b": "one",
	})
	b.put("m", `{"site": "@/", "schedule": "daily at 9:00"}`)
	b.want("the first check", b.comes("m"), "initial /, initial /a, initial /b")
	for range 4 {
		b.want("a broken link is not told of", b.comes("m"), "")
	}
	b.want("they stand", b.stands("m"), "/ same, /a same, /b same, /gone failed")

	b.show(map[string]string{"/": `<p>Start</p><a href="/a">a</a> <a href="/c">c</a>`, "/c": "one"})
	b.want("a new page, and one without links", b.comes("m"), "changed /, new /c")
	b.want("the page without links is watched", b.stands("m"), "/ changed, /a same, /b same, /c new")

	b.show(map[string]string{"/b": "", "/c": "two"})
	b.want("not found once", b.comes("m"), "changed /c")
	b.want("not found twice", b.comes("m"), "removed /b not_found")
	b.want("afterwards", b.comes("m"), "")
	b.want("it is forgotten", b.stands("m"), "/ same, /a same, /c same")

	b.show(map[string]string{"/a": "", "/b": "one"})
	b.comes("m")
	b.want("a page that is linked is gone", b.comes("m"), "removed /a not_found")
	b.want("afterwards", b.comes("m"), "")
	b.show(map[string]string{"/a": "one"})
	b.want("it is back", b.comes("m"), "new /a")

	b.show(map[string]string{"/c": ">/a"})
	b.comes("m")
	b.want("a page that leads to another", b.comes("m"), "removed /c not_found")
}

func TestASiteThatCannotBeRead(t *testing.T) {
	b := newBench(t, map[string]string{"/": `<p>Start</p><a href="/a">a</a>`, "/a": "one"})
	b.put("m", `{"site": "@/", "schedule": "every 1h"}`)
	b.comes("m")
	b.show(map[string]string{"/": "500"})
	b.want("once", b.comes("m")+b.comes("m"), "")
	b.want("the third time", b.comes("m"), "failed / http_error")
	b.want("its pages stand", b.stands("m"), "/ new, /a new")
	if checks, err := b.store.Checks(t.Context(), "m"); err != nil || checks[0].Failure == nil || checks[0].Failure.Code != failure.HTTPError {
		t.Errorf("%+v, %v", checks[0], err)
	}
	last := b.now.Now()
	b.want("the fourth time", b.comes("m"), "")
	if waited := b.now.Now().Sub(last); waited < 2*time.Hour-time.Minute {
		t.Errorf("the next check came after %s", waited)
	}
	b.show(map[string]string{"/": `<p>Start</p><a href="/a">a</a>`})
	b.want("it is back", b.comes("m"), "recovered /")
}

func TestASiteLargerThanItsLimit(t *testing.T) {
	b := newBench(t, map[string]string{"/": `<p>Start</p><a href="/a">a</a> <a href="/b">b</a>`, "/a": "one", "/b": "one", "/c": "one"})
	b.put("m", `{"site": "@/", "schedule": "every 1h", "limit": 2}`)
	b.want("the first check", b.comes("m"), "initial /, initial /a")
	b.show(map[string]string{"/": `<p>Start</p><a href="/c">c</a> <a href="/a">a</a>`})
	b.want("another page is among the first", b.comes("m"), "changed /, initial /c")
	if checks, err := b.store.Checks(t.Context(), "m"); err != nil || checks[0].Left != 1 {
		t.Errorf("%+v, %v", checks[0], err)
	}
}

func TestADefinitionIsWrittenAgain(t *testing.T) {
	b := newBench(t, map[string]string{"/": `<p>Start</p><a href="/a">a</a> <a href="/b">b</a>`, "/a": "<p class=x>one</p><p>two</p>", "/b": "one"})
	b.put("m", `{"site": "@/", "schedule": "every 1h"}`)
	b.comes("m")
	due := b.monitor("m").Due
	b.now.Advance(time.Minute)
	b.put("m", `{ "site": "@/",  "schedule": "every 1h" }`)
	if m := b.monitor("m"); !m.Due.Equal(due) {
		t.Errorf("written as it was, it is due %s, not %s", m.Due, due)
	}
	if outcome, err := b.Try(t.Context(), "m", []byte(`{"site": "`+b.site+`/", "schedule": "every 1h", "timezone": null}`)); err != nil || outcome != Unchanged {
		t.Errorf("with an option that is null: %s, %v", outcome, err)
	}
	b.put("m", `{"site": "@/", "schedule": "every 1h", "keep_days": 3}`)
	if m := b.monitor("m"); !m.Due.Equal(due) {
		t.Errorf("with the same pages, it is due %s, not %s", m.Due, due)
	}
	b.put("m", `{"site": "@/", "schedule": "every 1h", "exclude_paths": ["^/b"], "page": {"exclude": [".x"]}}`)
	if m := b.monitor("m"); !m.Due.Equal(b.now.Now()) {
		t.Errorf("to read something else, it is due %s", m.Due)
	}
	b.want("what is read is another", b.comes("m"), "")
	b.want("they stand", b.stands("m"), "/ same, /a same")

	b.put("l", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	b.comes("l")
	b.put("l", `{"urls": ["@/b"], "schedule": "every 1h"}`)
	b.want("another list", b.comes("l"), "initial /b")
	b.want("they stand", b.stands("l"), "/b new")
}

func TestChangesExpire(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 12h", "keep_days": 1}`)
	b.comes("m")
	b.now.Advance(25 * time.Hour)
	b.comes("m")
	left := func() string {
		b.seen = 0
		return b.found("m")
	}
	b.want("the last change of a page stays", left(), "initial /a")
	b.show(map[string]string{"/a": "two"})
	b.want("the page is still held", b.comes("m"), "changed /a")
	b.show(map[string]string{"/a": "three"})
	b.comes("m")
	b.now.Advance(25 * time.Hour)
	b.comes("m")
	b.want("those before it do not", left(), "changed /a")

	b.put("m", `{"urls": ["@/a"], "schedule": "every 12h", "keep_days": 1, "notify": ["`+chat+`"]}`)
	for _, text := range []string{"four", "five"} {
		b.show(map[string]string{"/a": text})
		b.comes("m")
	}
	b.now.Advance(5 * 24 * time.Hour)
	b.comes("m")
	b.want("nor one that is still to be told, for a week", left(), "changed /a, changed /a")
	b.now.Advance(2 * 24 * time.Hour)
	b.comes("m")
	b.want("and no longer", left(), "changed /a")
}

// A machine can start with a clock that is ahead, and set it right later.
func TestAClockThatWasAhead(t *testing.T) {
	const ahead = 20 * 24 * time.Hour
	b := newBench(t, map[string]string{"/a": "one", "/b": "500"})
	b.put("m", `{"urls": ["@/a", "@/b"], "schedule": "every 1h", "notify": ["`+chat+`"]}`)
	b.put("other", `{"urls": ["@/a"], "schedule": "every 720h"}`)
	b.comes("other")
	b.comes("m")
	b.now.Advance(ahead)
	b.show(map[string]string{"/a": "two"})
	b.down = &notify.Error{Reason: "it is down"}
	for range patience + 1 {
		b.comes("m") // after which /b waits for longer
	}
	b.tells()
	b.now.Advance(-ahead)
	b.crawler = b.fresh() // the time between two requests is not told by the clock that was set
	other := b.monitor("other").Due

	b.down = nil
	if err := b.store.Rewind(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m := b.monitor("m"); m.Due.After(b.now.Now()) {
		t.Errorf("the monitor is due %s, and it is %s", m.Due, b.now.Now())
	}
	if m := b.monitor("other"); !m.Due.Equal(other) {
		t.Errorf("one that was checked at the right time is due %s, not %s", m.Due, other)
	}
	b.want("the destination", b.tells(), "chat.example: changed /a, failed /b")
	b.show(map[string]string{"/a": "three", "/b": "one"})
	b.want("all of its pages", b.comes("m"), "changed /a, initial /b, recovered /b")
}

// What a page said is made again when webb or the options make something else of the same
// response, and is compared then.
func TestWhatIsHeldIsMadeAgain(t *testing.T) {
	const page = `<h1>Plans</h1><p class="ad">Buy %s</p><p class="price">$%d</p><ul><li>one<li>two</ul>`
	b := newBench(t, map[string]string{"/a": fmt.Sprintf(page, "now", 20)})
	text := func() string {
		c, err := b.store.Change(t.Context(), b.seen)
		if err != nil {
			t.Fatal(err)
		}
		return string(c.Difference)
	}
	put := func(options string) {
		b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {`+options+`}}`)
	}
	put("")
	b.comes("m")

	b.show(map[string]string{"/a": fmt.Sprintf(page, "later", 20)})
	put(`"exclude": [".ad"]`)
	b.want("what differs is left out now", b.comes("m"), "")

	b.show(map[string]string{"/a": fmt.Sprintf(page, "later", 25)})
	put(`"exclude": [".ad", "ul"]`)
	b.want("what changed meanwhile is told", b.comes("m"), "changed /a")
	if got := text(); !strings.Contains(got, "$20") || !strings.Contains(got, "$25") || strings.Contains(got, "two") {
		t.Errorf("%s, want the price alone", got)
	}

	b.show(map[string]string{"/a": fmt.Sprintf(page, "later", 30)})
	put(`"fields": {"price": ".price"}`)
	b.want("a value that was not asked for before", b.comes("m"), "changed /a")
	if got := text(); !strings.Contains(got, `"name":"price","before":"$25","after":"$30"`) {
		t.Errorf("%s, want the price before and now", got)
	}

	put(`"entries": {"selector": "li", "fields": {"name": {}}}`)
	b.want("entries that were there", b.comes("m"), "")
	b.show(map[string]string{"/a": fmt.Sprintf(page, "later", 30) + "<li>three"})
	b.want("a new one", b.comes("m"), "changed /a")

	put("")
	b.comes("m")
	b.seen, _ = b.store.Newest(t.Context())
	b.updated("m", func(p *store.Watched) { p.Held = bytes.ReplaceAll(p.Held, []byte("# Plans"), []byte("**Plans**")) })
	b.want("webb was updated", b.comes("m"), "")
	b.updated("m", func(p *store.Watched) { p.Known = 0 })
	b.want("the response is not there", b.comes("m"), "initial /a")
}

// updated has what is held of a monitor's one page be from a webb before this one.
func (b *bench) updated(name string, change func(*store.Watched)) {
	b.t.Helper()
	pages, _, err := b.store.Watched(b.t.Context(), name, 0, 1)
	if err != nil {
		b.t.Fatal(err)
	}
	p, err := b.store.WatchedPage(b.t.Context(), name, pages[0].Key)
	if err != nil {
		b.t.Fatal(err)
	}
	p.Made = "by a webb before this one"
	change(p)
	if err := b.store.Watch(b.t.Context(), name, p); err != nil {
		b.t.Fatal(err)
	}
}

// Of two readings that differ, what is held is what they say together, and the response that
// is kept is the second's: what webb makes otherwise of that one is all that an update changes.
func TestAnUpdateAfterReadingsThatDiffer(t *testing.T) {
	const menu, price = "<p>Guides</p><p>Prices</p><p>Help</p>", `<h1>Plans</h1><p class="price">$%d</p>`
	whole := func(dollars int) string { return menu + fmt.Sprintf(price, dollars) }
	b := newBench(t, map[string]string{"/a": whole(20)})
	put := func(options string) {
		b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {`+options+`}}`)
	}
	put("")
	b.comes("m")
	b.show(map[string]string{"/a": whole(25) + "|" + fmt.Sprintf(price, 25)})
	b.want("the price", b.comes("m"), "changed /a")

	b.show(map[string]string{"/a": whole(25)})
	b.updated("m", func(*store.Watched) {})
	b.want("webb was updated", b.comes("m"), "")
	put(`"exclude": ["h1"]`)
	b.want("other options", b.comes("m"), "")
	put("")
	b.want("and back", b.comes("m"), "")

	b.updated("m", func(*store.Watched) {})
	b.show(map[string]string{"/a": whole(30)})
	b.want("what changed meanwhile is told", b.comes("m"), "changed /a")
	c, err := b.store.Change(t.Context(), b.seen)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(c.Difference); !strings.Contains(got, "$25") || !strings.Contains(got, "$30") || !strings.Contains(got, `"added":1,"removed":1`) {
		t.Errorf("%s, want the price alone", got)
	}
}

// To another request a site may answer something else: that is no change, and it is what the
// history has of the page from then on.
func TestAskingInAnotherWay(t *testing.T) {
	const members = `"headers": {"Cookie": "a=b"}`
	b := newBench(t, map[string]string{"/a": "for all"})
	put := func(options string) {
		b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "page": {`+options+`}}`)
	}
	put("")
	b.comes("m")

	put(members)
	b.show(map[string]string{"/a": "for members<p class=ad>Buy now</p>"})
	b.want("the site was asked in another way", b.comes("m"), "initial /a")
	b.want("the page is what it was", b.stands("m"), "/a same")
	b.want("nobody is told", b.tells(), "")
	c, err := b.store.Change(t.Context(), b.seen)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(c.After), "for members") || !strings.Contains(string(c.Original), "for members") || c.Before != nil || c.Difference != nil {
		t.Errorf("the history has %s, made of %q, want what the site answers now and nothing it is compared with", c.After, c.Original)
	}
	b.want("asked the same way again", b.comes("m"), "")

	put(members + `, "exclude": [".ad"]`)
	b.want("other options make something else of the same answer", b.comes("m"), "")
	b.show(map[string]string{"/a": "for all members"})
	b.want("it is compared from then on", b.comes("m"), "changed /a")
}

func TestAPageBehindALogin(t *testing.T) {
	b := newBench(t, nil)
	members := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if held, err := r.Cookie("sid"); r.URL.Path != "/login" && (err != nil || held.Value != "in") {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		fmt.Fprintf(w, "<title>%s</title><main>What is at %[1]s</main>", r.URL.Path)
	}))
	t.Cleanup(members.Close)
	b.site = members.URL
	reader := scrape.NewReader(b.crawler.Client, nil)
	reader.Sessions = b.store
	b.crawler.Reader = reader
	login := func(sid string) {
		s, err := session.Read(fmt.Appendf(nil, `{"hosts": [%q], "cookies": [{"name": "sid", "value": %q, "domain": "127.0.0.1", "path": "/", "expires": -1}],
			"origins": [{"origin": %[1]q, "localStorage": [{"name": "a", "value": "1"}]}]}`, b.site, sid), b.now.Now())
		if err == nil {
			_, err = b.store.PutSession(t.Context(), "work", s)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	const definition = `{"urls": ["@/a"], "schedule": "every 1h", "page": {"session": "work"}}`
	_, err := b.Put(t.Context(), "m", []byte(strings.ReplaceAll(definition, "@", b.site)))
	if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), `no session "work"`) {
		t.Errorf("before there is one: %v", err)
	}
	login("in")
	_, err = b.Put(t.Context(), "m", []byte(`{"urls": ["https://example.com/a"], "schedule": "every 1h", "page": {"session": "work"}}`))
	if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "not for https://example.com") {
		t.Errorf("for another host: %v", err)
	}
	b.put("m", definition)
	b.want("the first check", b.comes("m"), "initial /a")
	if pages, _, err := b.store.Watched(t.Context(), "m", 0, 10); err != nil || len(pages) != 1 || !strings.Contains(pages[0].Warnings.String(), "local storage") {
		t.Errorf("%+v, %v; want one that says what only a browser can use", pages, err)
	}

	login("out")
	b.want("the session has run out", b.comes("m"), "")
	b.want("the page is unknown", b.stands("m"), "/a failed")
	pages, _, err := b.store.Watched(t.Context(), "m", 0, 10)
	if err != nil || len(pages) != 1 || pages[0].Failure == nil || pages[0].Failure.Code != failure.Session || pages[0].Warnings.String() != "" {
		t.Errorf("%+v, %v; want why", pages, err)
	}
	login("in")
	b.want("the same page after another login", b.comes("m"), "")
	b.want("it is known again", b.stands("m"), "/a same")

	if err := b.store.DeleteSession(t.Context(), "work"); err != nil {
		t.Fatal(err)
	}
	b.comes("m")
	b.want("there is no session", b.stands("m"), "/a failed")
}

func TestWhatIsNoDefinition(t *testing.T) {
	b := newBench(t, nil)
	for definition, want := range map[string]string{
		`{"urls": ["@/a"]}`: "schedule",
		`{"urls": ["@/a"], "schedule": "every 1h", "keep_days": 0}`:                    "keep_days",
		`{"urls": ["@/a"], "schedule": "every 1h", "timezone": "Mars"}`:                "time zone",
		`{"schedule": "every 1h"}`:                                                     "site: this names a site, and urls name pages",
		`{"url": "@/a", "schedule": "every 1h"}`:                                       "url: a monitor names its pages in urls, or in site",
		`{"site": "@/a", "urls": ["@/a"], "schedule": "every 1h"}`:                     "site: ",
		`{"urls": ["ftp://x"], "schedule": "every 1h"}`:                                "ftp",
		`{"urls": ["http://169.254.169.254/latest"], "schedule": "every 1h"}`:          "169.254.169.254",
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"timeout": "9h"}}`:         "timeout",
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"formats": ["links"]}}`:    "links",
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"ask": "The price"}}`:      "take values with fields",
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"summary": true}}`:         "take values with fields",
		`{"urls": ["@/a"], "schedule": "every 1h", "colour": 1}`:                       "colour",
		`{"urls": ["@/a"], "schedule": "every 1h", "notify_when": ["price falls"]}`:    "price",
		`{"urls": ["@/a"], "schedule": "every 1h", "notify_when": "page has 'a'"}`:     "notify_when",
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"headers": {"a b": "x"}}}`: "a b",
	} {
		_, err := b.Put(t.Context(), "m", []byte(strings.ReplaceAll(definition, "@", b.site)))
		if !failure.Is(err, failure.InvalidRequest, failure.AddressNotAllowed) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want one about %s", definition, err, want)
		}
	}
	for _, name := range []string{"", ".", "a/b", "ä", strings.Repeat("a", 101)} {
		if _, err := b.Put(t.Context(), name, []byte(`{"urls": ["https://example.com/"], "schedule": "every 1h"}`)); !failure.Is(err, failure.InvalidRequest) {
			t.Errorf("a monitor is called %q: %v", name, err)
		}
	}
}

func TestWhatMayBeSecretIsNotShown(t *testing.T) {
	b := newBench(t, nil)
	got, err := b.Show([]byte(`{"page":{"headers":{"X-Key":"hush"},"body":"hush","actions":[{"fill":"#with","with":"hush"},{"press":"Enter"}]},"notify":["https://example.com/hush"]}`))
	if want := `{"page":{"headers":{"X-Key":"…"},"body":"…","actions":[{"fill":"#with","with":"…"},{"press":"Enter"}]},"notify":["…"]}`; err != nil || string(got) != want {
		t.Errorf("%s, %v; want %s", got, err, want)
	}
}

func TestADefinitionAsItWasShownIsRefused(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	for definition, want := range map[string]string{
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"headers": {"Cookie": "…"}}}`:               "page.headers.Cookie: ",
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"actions": [{"fill": "#q", "with": "…"}]}}`: "page.actions.0.with: ",
		`{"urls": ["@/a"], "schedule": "every 1h", "page": {"body": "…"}}`:                              "page.body: ",
		`{"urls": ["@/a", "@/a?key=…"], "schedule": "every 1h"}`:                                        "urls.1: ",
		`{"site": "@/a?key=…", "schedule": "every 1h"}`:                                                 "site: ",
	} {
		_, err := b.Put(t.Context(), "m", []byte(strings.ReplaceAll(definition, "@", b.site)))
		if !failure.Is(err, failure.InvalidRequest) || !strings.HasPrefix(failure.Of(err).Message, want) {
			t.Errorf("%s: %v", definition, err)
		}
	}
}

func TestPausing(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h"}`)
	b.comes("m")
	if err := b.Pause(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
	if err := b.Check(t.Context(), "m"); !errors.Is(err, ErrPaused) {
		t.Errorf("a paused monitor is checked: %v", err)
	}
	b.now.Advance(2 * time.Hour)
	if due, err := b.due(t.Context(), 10); err != nil || len(due) != 0 {
		t.Errorf("a paused monitor is due: %+v, %v", due, err)
	}
	if err := b.Resume(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
	if m := b.monitor("m"); m.Paused || m.Due.After(b.now.Now()) {
		t.Errorf("resumed: %+v", m)
	}
	for _, do := range []func() error{
		func() error { return b.Pause(t.Context(), "none") },
		func() error { return b.Resume(t.Context(), "none") },
		func() error { return b.Check(t.Context(), "none") },
		func() error { return b.Delete(t.Context(), "none") },
	} {
		if err := do(); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("of a monitor that is not there: %v", err)
		}
	}
}

// tells makes the attempts that are due, and returns what was sent.
func (b *bench) tells() string {
	b.t.Helper()
	for range 100 {
		jobs, err := b.untold(b.t.Context(), 1)
		if err != nil {
			b.t.Fatal(err)
		}
		if len(jobs) == 0 || jobs[0].due.After(b.now.Now()) {
			break
		}
		jobs[0].run(b.t.Context())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	sent := strings.Join(b.sent, "; ")
	b.sent = nil
	return sent
}

const (
	hook = "https://hook.example/in#whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	chat = "ntfy://chat.example/topic"
)

func TestTelling(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one", "/b": "one"})
	b.put("m", `{"urls": ["@/a", "@/b"], "schedule": "every 6h", "notify": ["`+hook+`", "`+chat+`"]}`)
	b.comes("m")
	b.want("the first pages", b.tells(), "")
	b.show(map[string]string{"/a": "two", "/b": "two"})
	b.comes("m")
	got := strings.Split(b.tells(), "; ")
	slices.Sort(got)
	b.want("two changes", strings.Join(got, "; "), "chat.example: changed /a, changed /b; hook.example: changed /a; hook.example: changed /b")
	b.want("afterwards", b.tells(), "")

	b.down = &notify.Error{Reason: "it is down"}
	b.show(map[string]string{"/a": "three"})
	b.comes("m")
	b.want("one that is down", b.tells(), "")
	to, err := b.store.Destinations(t.Context(), "m")
	if err != nil || len(to) != 2 || to[0].Attempts != 1 || to[0].Error != "it is down" || !to[0].Due.After(b.now.Now()) {
		t.Errorf("%+v, %v", to[0], err)
	}
	b.down = nil
	b.want("before it is due again", b.tells(), "")
	b.show(map[string]string{"/b": "three"})
	b.comes("m")
	got = strings.Split(b.tells(), "; ")
	slices.Sort(got)
	b.want("it is up again", strings.Join(got, "; "), "chat.example: changed /a, changed /b; hook.example: changed /a; hook.example: changed /b")

	b.down = &notify.Error{Reason: "it is no more", Final: true}
	b.show(map[string]string{"/a": "four"})
	b.comes("m")
	b.tells()
	b.down = nil
	b.show(map[string]string{"/b": "four"})
	b.comes("m")
	b.now.Advance(time.Hour)
	got = strings.Split(b.tells(), "; ")
	slices.Sort(got)
	b.want("after a change was given up", strings.Join(got, "; "), "chat.example: changed /b; hook.example: changed /b")
}

// The server may stop, or the monitor change, in the moment after a message was sent.
func TestWhatWasSentIsNotSentAgain(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 6h", "notify": ["`+chat+`"]}`)
	b.comes("m")
	b.show(map[string]string{"/a": "two"})
	b.comes("m")
	ctx, stop := context.WithCancel(t.Context())
	b.then = stop
	jobs, err := b.untold(ctx, 1)
	if err != nil || len(jobs) != 1 {
		t.Fatal(jobs, err)
	}
	jobs[0].run(ctx)
	if ctx.Err() == nil {
		t.Fatal("nothing was sent")
	}
	b.want("by the next server too", b.tells(), "chat.example: changed /a")
}

// A change that waits for its destination is told when what it held is gone.
func TestTellingOfWhatIsGone(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 6h", "notify": ["`+chat+`"]}`)
	b.comes("m")
	for _, text := range []string{"two", "three"} {
		b.show(map[string]string{"/a": text})
		b.comes("m")
	}
	if err := b.store.ExpireChanges(t.Context(), "m", time.Time{}, time.Time{}, 0); err != nil {
		t.Fatal(err)
	}
	b.want("both", b.tells(), "chat.example: changed /a, changed /a")
	first, last := b.last.Changes[0], b.last.Changes[1]
	if !first.Expired || first.Text != "webb holds too much that is newer to say what changed." || last.Expired || last.Text != "- two\n+ three" {
		t.Errorf("told %+v and %+v", first, last)
	}
}

func TestADestinationThatStaysDown(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 720h", "notify": ["`+chat+`"]}`)
	b.comes("m")
	b.show(map[string]string{"/a": "two"})
	b.comes("m")
	b.down = errors.New("the network")
	attempts := 0
	for jobs, _ := b.untold(t.Context(), 1); len(jobs) > 0; jobs, _ = b.untold(t.Context(), 1) {
		if attempts++; attempts > 100 {
			t.Fatal("it is never given up")
		}
		b.now.Advance(max(jobs[0].due.Sub(b.now.Now()), 0))
		jobs[0].run(t.Context())
	}
	if to, err := b.store.Destinations(t.Context(), "m"); err != nil || attempts < 3 || to[0].Error == "" || strings.Contains(to[0].Error, "network") {
		t.Errorf("after %d attempts: %+v, %v", attempts, to[0], err)
	}
}

// One that the server's environment holds no more is tried as often as any other, and
// given up.
func TestADestinationThatIsNoMore(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	var err error
	if b.named, err = notify.FromEnvironment([]string{"WEBB_NOTIFY_TEAM=" + chat}); err != nil {
		t.Fatal(err)
	}
	b.put("m", `{"urls": ["@/a"], "schedule": "every 720h", "notify": ["team"]}`)
	b.comes("m")
	b.show(map[string]string{"/a": "two"})
	b.comes("m")
	b.named = nil
	attempts := 0
	for jobs, _ := b.untold(t.Context(), 1); len(jobs) > 0; jobs, _ = b.untold(t.Context(), 1) {
		if attempts++; attempts > 100 {
			t.Fatal("it is never given up")
		}
		b.now.Advance(max(jobs[0].due.Sub(b.now.Now()), 0))
		jobs[0].run(t.Context())
	}
	to, err := b.Untold(t.Context(), b.monitor("m"))
	if err != nil || attempts != 10 || to["team"] == nil || to["team"].Error != "the server's environment holds no WEBB_NOTIFY_TEAM" {
		t.Errorf("after %d attempts: %+v, %v", attempts, to, err)
	}

	// The log says so before anything is to be told.
	b.put("n", `{"urls": ["@/a"], "schedule": "every 720h", "notify": ["`+chat+`"]}`)
	var log strings.Builder
	b.log = slog.New(slog.NewTextHandler(&log, nil))
	b.missing(t.Context())
	if said := log.String(); strings.Count(said, "\n") != 1 || !strings.Contains(said, "level=WARN") || !strings.Contains(said, "missing=WEBB_NOTIFY_TEAM monitors=m\n") {
		t.Errorf("the log says %q", said)
	}
}

// start runs the whole on the real clock.
func (b *bench) start(log slog.Handler) {
	b.t.Helper()
	b.now = nil
	c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Hosts: []string{"127.0.0.1"}}, Spacing: time.Microsecond})
	held, err := store.Open(b.t.TempDir(), clock.System{})
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { held.Close() })
	b.Runner = Start(held, site.Crawler{Client: c, Reader: scrape.NewReader(c, nil)}, nil, b, slog.New(log))
	b.t.Cleanup(b.Runner.Close)
}

// until waits for what comes on the real clock.
func (b *bench) until(what string, ok func() bool) {
	b.t.Helper()
	for range 12000 { // a minute, for a machine that is busy
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	b.t.Fatalf("%s: it never comes", what)
}

func TestTheRunner(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	b.start(slog.DiscardHandler)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 720h", "notify": ["`+chat+`"]}`)
	b.until("the first check", func() bool { return !b.monitor("m").Checked.IsZero() })
	b.show(map[string]string{"/a": "two"})
	if err := b.Check(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
	b.until("the message", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(b.sent) == 1 })
	b.want("it says", b.sent[0], "chat.example: changed /a")
	if err := b.Delete(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
}

// atTheEnd is a log that does something once a check is stored, and before it is done with.
type atTheEnd struct {
	slog.Handler
	do func()
}

func (h atTheEnd) Enabled(context.Context, slog.Level) bool      { return true }
func (h atTheEnd) WithAttrs([]slog.Attr) slog.Handler            { return h }
func (h atTheEnd) Handle(_ context.Context, _ slog.Record) error { h.do(); return nil }

// Whoever has seen what a check came to and asks for another waits for one that is made.
func TestACheckAskedForAsOneEnds(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	var once sync.Once
	b.start(atTheEnd{slog.DiscardHandler, func() {
		once.Do(func() {
			if err := b.Check(t.Context(), "m"); err != nil {
				t.Error(err)
			}
		})
	}})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 720h"}`)
	b.until("the second check", func() bool {
		checks, err := b.store.Checks(t.Context(), "m")
		return err == nil && len(checks) == 2
	})
}
