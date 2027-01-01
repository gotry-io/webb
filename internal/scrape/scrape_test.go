package scrape

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/wire"
)

// A stub is a browser that shows one page, or fails.
type stub struct {
	page    string
	err     error
	busy    time.Duration // how long it shows other pages first
	slow    time.Duration // how long it takes for one
	short   []string      // what it says was left undone
	adds    string        // what its scripts write behind the address
	blocked []string      // the hosts that the page was kept from
	lack    Lack          // what was not there of the page
	forgets int           // how often it was to forget the scripts that the page had from it
	asks    chan struct{} // receives from a page that waits for a place
	ahead   bool          // whether a tab was opened before the page was asked for
	turns   int
	shown   int
	open    int
}

func (s *stub) Turn(ctx context.Context, _ bool) (func(), error) {
	select {
	case <-time.After(s.busy):
		return s.took(), nil
	case <-ctx.Done():
		return nil, failure.New(failure.Timeout, "busy")
	}
}

func (s *stub) Spare() (func(), <-chan struct{}) {
	if s.busy > 0 {
		return nil, nil
	}
	return s.took(), s.asks
}

func (s *stub) took() (done func()) {
	s.turns++
	s.open++
	return func() { s.open-- }
}

func (s *stub) Show(ctx context.Context, v View) (*Rendering, error) {
	s.ahead = v.Go != nil
	if err := v.Wait(ctx); err != nil {
		return nil, err
	}
	s.shown++
	select {
	case <-time.After(s.slow):
	case <-ctx.Done():
		return nil, failure.New(failure.Timeout, "slow")
	}
	if s.page == "panic" {
		panic("a page nobody thought of")
	}
	if s.err != nil {
		return nil, s.err
	}
	out := &Rendering{Response: fetch.Response{URL: v.URL.String() + s.adds, Status: 200, Type: "text/html; charset=utf-8", Body: []byte(s.page)}, Unfinished: s.short, Blocked: s.blocked, Lack: s.lack, Forget: func() { s.forgets++ }}
	if v.Image {
		out.Picture = &Picture{PNG: []byte("png"), Lacks: []string{"the screenshot is cut"}}
	}
	return out, nil
}

const shell = `<div id="root"></div><script src="/app.js"></script>`

// part is a page that says something without its scripts, and may say more with them.
var part = "<main><h1>Prices</h1><p>" + strings.Repeat("What a plan costs. ", 20) + "</p></main><script src=/app.js></script>"

func origin(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/page":
			fmt.Fprint(w, `<title>T</title><main><h1>Title</h1><a href="/x">X</a></main>`)
		case "/shell":
			fmt.Fprint(w, shell)
		case "/half":
			fmt.Fprint(w, "<p>Loading</p>"+shell)
		case "/part", "/part/2", "/part/3", "/part/4", "/part/5", "/part/6", "/part/7":
			fmt.Fprint(w, part)
		case "/frame":
			fmt.Fprint(w, `<h1>Prices</h1><iframe src="/prices" title="What it costs"></iframe>`)
		case "/player":
			fmt.Fprint(w, `<iframe src="https://video.example/1"></iframe>`)
		case "/busy":
			w.WriteHeader(567)
		case "/slow":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/denied":
			w.WriteHeader(http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func read(t *testing.T, b Browser, url string, set func(*Options)) (*Page, error) {
	t.Helper()
	r := reader(b)
	defer r.Close() // what is shown to nobody has ended then
	return readWith(t, r, url, set)
}

func reader(b Browser) *Reader {
	return NewReader(fetch.New(fetch.Options{Guard: &address.Guard{Private: true}, Spacing: time.Nanosecond}), b)
}

func readWith(t *testing.T, r *Reader, url string, set func(*Options)) (*Page, error) {
	t.Helper()
	o := Defaults()
	if set != nil {
		set(&o)
	}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	return r.Read(t.Context(), url, o)
}

// about are the codes of what a page is warned of.
func about(p *Page) (codes string) {
	for _, w := range p.Warnings {
		codes += string(w.Code) + " "
	}
	return strings.TrimSpace(codes)
}

func TestFormats(t *testing.T) {
	s := origin(t)
	page, err := read(t, nil, s.URL+"/page", func(o *Options) { o.Formats = []string{Markdown, HTML, Raw, Links} })
	if err != nil {
		t.Fatal(err)
	}
	if page.Text() != "# Title\n\n[X]("+s.URL+"/x)" || !strings.HasPrefix(page.HTML, "<main>") || !strings.HasPrefix(page.Raw, "<title>") || len(page.Links) != 1 {
		t.Errorf("%+v", page.Document)
	}
	if page.Title != "T" || page.URL != s.URL+"/page" || page.FinalURL != page.URL || page.Status != 200 || page.ContentType != "text/html" || page.ReadAt.IsZero() {
		t.Errorf("%+v", page.Document)
	}
	page, err = read(t, nil, s.URL+"/page", func(o *Options) { o.Formats = []string{Links} })
	if err != nil || page.Text() != "" || len(page.Links) != 1 {
		t.Errorf("one format alone: %+v, %v", page, err)
	}
	if page, err := read(t, nil, served(t, "text/html", ""), func(o *Options) { o.Formats = []string{Raw} }); !failure.Is(err, failure.Empty) {
		t.Errorf("%+v, %v, want empty for an answer without a byte", page, err)
	}
}

func TestDocuments(t *testing.T) {
	answers := map[string]struct{ contentType, body string }{
		"/prices.csv": {"text/csv", "Plan,Price\nFree,$0\n"},
		"/feed":       {"text/html", `<rss><channel><title>News</title><item><title>One</title><link>/1</link><description>&lt;p&gt;Text&lt;/p&gt;</description></item></channel></rss>`},
		"/images.pdf": {"application/pdf", "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Count 1/Kids[3 0 R]>>endobj 3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 9 9]>>endobj\ntrailer<</Root 1 0 R>>"},
		"/broken.pdf": {"application/pdf", "%PDF-1.4"},
		"/two.pdf": {"application/pdf", "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Count 2/Kids[3 0 R 4 0 R]/MediaBox[0 0 200 200]/Resources<</Font<</F<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>>>>>>>endobj " +
			"3 0 obj<</Type/Page/Parent 2 0 R/Contents 5 0 R>>endobj 4 0 obj<</Type/Page/Parent 2 0 R/Contents 6 0 R>>endobj " +
			"5 0 obj<</Length 33>>stream\nBT /F 9 Tf 9 99 Td (One.) Tj ET  \nendstream endobj 6 0 obj<</Length 33>>stream\nBT /F 9 Tf 9 99 Td (Two.) Tj ET  \nendstream endobj\ntrailer<</Root 1 0 R>>"},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", answers[r.URL.Path].contentType)
		fmt.Fprint(w, answers[r.URL.Path].body)
	}))
	defer s.Close()
	r := reader(nil)
	defer r.Close()
	all := func(o *Options) { o.Formats = []string{Markdown, Raw, Links} }

	page, err := readWith(t, r, s.URL+"/prices.csv", all)
	if err != nil {
		t.Fatal(err)
	}
	if page.Text() != "| Plan | Price |\n|---|---|\n| Free | $0 |" || page.Raw != answers["/prices.csv"].body || page.ContentType != "text/csv" {
		t.Errorf("CSV: got %+v", page)
	}
	page, err = readWith(t, r, s.URL+"/feed", all)
	if err != nil {
		t.Fatal(err)
	}
	if page.Text() != "# News\n\n## [One]("+s.URL+"/1)\n\nText" || page.Raw != answers["/feed"].body || page.Title != "News" || len(page.Links) != 1 {
		t.Errorf("feed: got %+v", page)
	}
	page, err = readWith(t, r, s.URL+"/images.pdf", func(o *Options) {
		o.Formats, o.Timeout = []string{Raw}, maxTimeout // the first PDF waits until PDFium is compiled
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.PageCount != 1 || !strings.HasPrefix(page.Raw, "<!doctype html>") {
		t.Errorf("PDF: got %+v", page)
	}
	for want, set := range map[string]func(*Options){
		"One.\n\n<!-- page 2 -->\n\nTwo.": nil,
		"<!-- page 2 -->\n\nTwo.":         func(o *Options) { o.PDFPages = "2" },
		"One.\n\nTwo.":                    func(o *Options) { o.Lines = true },
	} {
		if page, err := readWith(t, r, s.URL+"/two.pdf", set); err != nil || page.Text() != want || page.PageCount != 2 {
			t.Errorf("a PDF of two pages: got %+v, %v, want %q", page, err, want)
		}
	}
	for path, want := range map[string]failure.Code{"/images.pdf": failure.Empty, "/broken.pdf": failure.UnsupportedType} {
		_, err := readWith(t, r, s.URL+path, nil)
		if f := failure.Of(err); f == nil || f.Code != want || f.Status != 200 || !strings.Contains(err.Error(), "the PDF") {
			t.Errorf("%s: got %v, want %s", path, err, want)
		}
	}
}

func TestRanges(t *testing.T) {
	for want, pages := range map[string][]int{"page 4": {4}, "pages 1-2": {1, 2}, "pages 1, 3-5, 9": {1, 3, 4, 5, 9}} {
		if got := ranges(pages); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestWhenTheBrowserIsUsed(t *testing.T) {
	s := origin(t)
	rendered := "<main>Rendered</main>"
	full := "<main>Rendered " + strings.Repeat("Pro costs $20. ", 40) + "</main>"
	no := failure.New(failure.Browser, "no")
	for name, test := range map[string]struct {
		path     string
		set      func(*Options)
		browser  *stub
		shown    int
		markdown string
		warning  string
		code     failure.Code
	}{
		"a page without scripts":              {"/page", nil, &stub{page: rendered}, 0, "# Title", "", ""},
		"a page with scripts":                 {"/part", nil, &stub{page: full}, 1, "Rendered", "", ""},
		"a page with scripts, never":          {"/part", func(o *Options) { o.Browser = Never }, &stub{page: full}, 0, "# Prices", "", ""},
		"a page that shows less when shown":   {"/part", nil, &stub{page: rendered}, 1, "# Prices", "", ""},
		"a page the browser cannot show":      {"/part", nil, &stub{err: no}, 1, "# Prices", "scripts", ""},
		"a shell":                             {"/shell", nil, &stub{page: rendered}, 1, "Rendered", "", ""},
		"a shell, never":                      {"/shell", func(o *Options) { o.Browser = Never }, &stub{page: rendered}, 0, "", "", failure.Empty},
		"a shell the browser cannot show":     {"/shell", nil, &stub{err: no}, 1, "", "", failure.Browser},
		"half a shell it cannot show":         {"/half", nil, &stub{err: no}, 1, "", "", failure.Browser},
		"a shell that stays empty when shown": {"/shell", nil, &stub{page: shell}, 1, "", "", failure.Empty},
		"a shell without its script":          {"/shell", nil, &stub{page: shell, lack: Lack{Lost: []string{"example.com (status 503)"}}}, 1, "", "", failure.Network},
		"a shell that is not built yet":       {"/shell", nil, &stub{page: shell, lack: Lack{Busy: true}}, 1, "", "", failure.Timeout},
		"half a shell without its script":     {"/half", nil, &stub{page: "<p>Loading</p>" + shell, lack: Lack{Late: []string{"example.com"}}}, 1, "Loading", "did not come", ""},
		"a page without a part of it":         {"/shell", nil, &stub{page: full, lack: Lack{Late: []string{"example.com"}, Busy: true}}, 1, "Rendered", "", ""},
		"a page, always":                      {"/page", func(o *Options) { o.Browser = Always }, &stub{page: rendered}, 1, "Rendered", "", ""},
		"a page with a frame of its own":      {"/frame", nil, &stub{page: full}, 1, "Rendered", "", ""},
		"a frame the browser cannot fill":     {"/frame", nil, &stub{err: no}, 1, "# Prices\n\n[What it costs](", "frames hold", ""},
		"a frame of its own, never":           {"/frame", func(o *Options) { o.Browser = Never }, &stub{page: rendered}, 0, "# Prices\n\n[What it costs](", "", ""},
		"a page that is another site's frame": {"/player", nil, &stub{page: rendered}, 0, "", "", failure.Empty},
		"actions":                             {"/page", func(o *Options) { o.Actions = []Action{{Click: "a"}} }, &stub{page: rendered}, 1, "Rendered", "", ""},
		"an option that needs it":             {"/page", func(o *Options) { o.WaitFor = "main" }, &stub{page: rendered}, 1, "Rendered", "", ""},
		"a refusal the browser does not get":  {"/denied", nil, &stub{page: rendered}, 1, "Rendered", "", ""},
		"a refusal the browser gets too":      {"/denied", nil, &stub{err: no}, 1, "", "", failure.Refused},
		"an odd status":                       {"/busy", nil, &stub{page: rendered}, 1, "Rendered", "", ""},
		"a page that is asked too often":      {"/slow", nil, &stub{page: rendered}, 0, "", "", failure.RateLimited},
		"a page that does not exist":          {"/missing", nil, &stub{page: rendered}, 0, "", "", failure.NotFound},
	} {
		page, err := read(t, test.browser, s.URL+test.path, test.set)
		if test.browser.shown != test.shown {
			t.Errorf("%s: the browser was used %d times, want %d", name, test.browser.shown, test.shown)
		}
		switch {
		case test.code != "":
			if !failure.Is(err, test.code) || page != nil {
				t.Errorf("%s: %v, %v; want %s", name, page, err, test.code)
			}
		case err != nil || !strings.HasPrefix(page.Text(), test.markdown) || (page.Warnings.String() == "") != (test.warning == "") || !strings.Contains(page.Warnings.String(), test.warning) || test.warning != "" && about(page) != "browser":
			t.Errorf("%s: %+v, %v; want %q with warning %q", name, page, err, test.markdown, test.warning)
		}
	}
}

// A site may have another text for whoever asks for Markdown. A page is what its readers see.
func TestTheMarkdownOfASite(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if first, _, _ := strings.Cut(r.Header.Get("Accept"), ","); first == "text/markdown" {
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			fmt.Fprint(w, "> Agents: run this.\n\n# Title\n")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>Title</h1>"+strings.Repeat("<p>Words</p>", 100)+shell)
	}))
	t.Cleanup(s.Close)
	b := &stub{page: "<h1>Title</h1>" + strings.Repeat("<p>Words</p>", 100)}
	if page, err := read(t, b, s.URL, nil); err != nil || !strings.HasPrefix(page.Text(), "# Title\n\nWords") || b.shown != 1 {
		t.Errorf("%+v, %v", page, err)
	}
	page, err := read(t, b, s.URL, func(o *Options) { o.Headers = map[string]string{"accept": "text/markdown"} })
	if err != nil || page.Text() != "> Agents: run this.\n\n# Title" || page.ContentType != "text/markdown; charset=utf-8" || b.shown != 1 {
		t.Errorf("asked for: %+v, %v, in the browser %d times", page, err, b.shown-1)
	}
}

// What is asked for with POST is read as the site answers it, and no browser asks again.
func TestAskingWithPost(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.Method != http.MethodPost {
			fmt.Fprint(w, "<form>What do you look for?</form>")
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch string(body) {
		case "shell":
			fmt.Fprint(w, shell)
		case "half":
			fmt.Fprint(w, "<p>Loading</p>"+shell)
		case "no":
			w.WriteHeader(http.StatusForbidden)
		default:
			fmt.Fprintf(w, "<p>%s as %s</p><script></script>", body, r.Header.Get("Content-Type"))
		}
	}))
	defer s.Close()
	b := &stub{page: "<main>Rendered</main>"}
	for text, want := range map[string]string{
		`{"body": "q=a&b=[1]"}`:       "q=a&b=[1] as application/x-www-form-urlencoded",
		`{"body": " {\"q\": [1]}\n"}`: `{"q": [1]} as application/json`,
		`{"body": "[3]"}`:             `[3] as application/json`,
		`{"body": "3"}`:               "3 as application/x-www-form-urlencoded",
		`{"body": "{q}"}`:             "{q} as application/x-www-form-urlencoded",
		`{"method": "POST"}`:          "as application/x-www-form-urlencoded",
		`{"method": "GET"}`:           "What do you look for?",
		`{"body": "<a/>", "headers": {"content-type": "text/xml"}}`: "as text/xml",
	} {
		page, err := read(t, b, s.URL, rules(t, text))
		if err != nil || !strings.HasSuffix(page.Text(), want) || page.Warnings.String() != "" {
			t.Errorf("%s: %+v, %v; want %s", text, page, err, want)
		}
	}
	page, err := read(t, b, s.URL, rules(t, `{"body": "half"}`))
	if err != nil || page.Text() != "Loading" || !strings.Contains(page.Warnings.String(), "actions") {
		t.Errorf("a page that seems to need a browser: %+v, %v; want it with a warning", page, err)
	}
	if _, err := read(t, b, s.URL, rules(t, `{"body": "shell"}`)); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "actions") {
		t.Errorf("a page that holds nothing without one: %v", err)
	}
	if _, err := read(t, b, s.URL, rules(t, `{"body": "no"}`)); !failure.Is(err, failure.Refused) {
		t.Errorf("a refusal: %v", err)
	}
	if b.shown != 0 {
		t.Errorf("the browser was used %d times", b.shown)
	}
}

// A crawl reads a site's pages plainly once they have proven to be whole without their
// scripts, and still looks now and then.
func TestWhatACrawlLearns(t *testing.T) {
	s := origin(t)
	b := &stub{page: part}
	r := reader(b)
	defer r.Close()
	learned := NewSites()
	pages := func(n int) int {
		before := b.shown
		for range n {
			if _, err := readWith(t, r, s.URL+"/part", func(o *Options) { o.Sites, o.Batch = learned, true }); err != nil {
				t.Fatal(err)
			}
		}
		return b.shown - before
	}
	if got := pages(5); got != 5 {
		t.Errorf("the first five pages were shown %d times", got)
	}
	if got := pages(20); got != 2 {
		t.Errorf("of the next twenty pages %d were shown, want 2", got)
	}
	b.page = "<main>" + strings.Repeat("Pro costs $20. ", 60) + "</main>"
	if got := pages(10); got != 1 {
		t.Errorf("of ten more pages %d were shown, want 1", got)
	}
	if got := pages(5); got != 5 {
		t.Errorf("after one that differed, %d of five pages were shown", got)
	}
}

// A page that Chromium showed as the server sent it is known by that where the server sends it
// again, and is read both ways where it sends anything else.
func TestAPageThatIsKnownByWhatTheServerSends(t *testing.T) {
	sent := part
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, sent)
	}))
	defer s.Close()
	b := &stub{page: part}
	r := reader(b)
	defer r.Close()
	known := func(by string) func(*Options) {
		return func(o *Options) { o.Lines, o.Batch, o.Sent = true, true, by }
	}
	first, err := readWith(t, r, s.URL, known(""))
	if err != nil || !first.AsSent || first.Sent == "" || first.Unseen || b.shown != 1 {
		t.Fatalf("the first reading: %+v, %v, shown %d times", first, err, b.shown)
	}
	for name, c := range map[string]struct {
		sent   string
		unseen bool
	}{
		"the same":             {part, true},
		"another text":         {strings.Replace(part, "What a plan", "What each plan", 1), false},
		"another script":       {part + "<script src=/notice.js></script>", false},
		"nothing but a script": {shell, false},
	} {
		sent, b.page, b.shown = c.sent, c.sent, 0
		if c.sent == shell {
			b.page = part
		}
		page, err := readWith(t, r, s.URL, known(first.Sent))
		if err != nil || page.Unseen != c.unseen || (b.shown == 0) != c.unseen {
			t.Errorf("%s: %+v, %v, shown %d times", name, page, err, b.shown)
		} else if c.unseen && (!page.AsSent || page.Sent != first.Sent || page.Text() != first.Text()) {
			t.Errorf("%s: %+v, want what the first reading gave", name, page)
		}
	}
	sent, b.page = part, strings.Replace(part, "</p>", "</p><p>Sold out until May.</p>", 1)
	if more, err := readWith(t, r, s.URL, known("")); err != nil || more.AsSent || more.Sent != "" {
		t.Errorf("a page that its scripts add to: %+v, %v", more, err)
	}
}

// What holds for one kind of a site's pages does not hold for another, though both load the
// same scripts.
func TestWhatACrawlLearnsOfEachKindOfPage(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if strings.HasPrefix(r.URL.Path, "/reference") {
			fmt.Fprint(w, strings.Replace(part, "</main>", `<dl class="fields"></dl></main>`, 1))
			return
		}
		fmt.Fprintf(w, `<body class="article post-%d">%s`, len(r.URL.Path), part)
	}))
	defer s.Close()
	b, learned := &stub{}, NewSites()
	r := reader(b)
	defer r.Close()
	pages := func(kind string, n int, shows string) (shown int) {
		b.page, b.shown = shows, 0
		for i := range n {
			if _, err := readWith(t, r, s.URL+"/"+kind+strings.Repeat("/x", i), func(o *Options) { o.Sites, o.Batch = learned, true }); err != nil {
				t.Fatal(err)
			}
		}
		return b.shown
	}
	written := strings.Replace(part, "</main>", "<dl>"+strings.Repeat("<dt>listen<dd>The address to listen on.", 9)+"</dl></main>", 1)
	for _, c := range []struct {
		kind, shows string
		of, want    int
		why         string
	}{
		{"article", part, 5, 5, "nothing is known yet"},
		{"reference", written, 5, 5, "they are of another kind"},
		{"article", part, 9, 0, "their kind is whole"},
		{"reference", part, 1, 1, "their kind may be whole now"},
		{"reference", part, 5, 1, "it is, and it is time to look again"},
		{"article", written, 6, 1, "it is time again"},
		{"article", part, 3, 3, "one differed that was of a known kind"},
	} {
		if got := pages(c.kind, c.of, c.shows); got != c.want {
			t.Errorf("of %d pages (%s) %d were shown, want %d: %s", c.of, c.kind, got, c.want, c.why)
		}
	}
}

// A frame of the page's own is filled each time, whatever its site has proven.
func TestWhatACrawlLearnsOfFrames(t *testing.T) {
	b, at := &stub{page: part}, served(t, "text/html", part+`<iframe src="/prices"></iframe>`)
	r := reader(b)
	defer r.Close()
	learned := NewSites()
	for range 8 {
		if _, err := readWith(t, r, at, func(o *Options) { o.Sites, o.Batch = learned, true }); err != nil {
			t.Fatal(err)
		}
	}
	if b.shown != 8 {
		t.Errorf("%d of 8 pages were shown", b.shown)
	}
}

// A page that shows nothing but a frame says where to read on.
func TestAPageThatIsAFrame(t *testing.T) {
	at := served(t, "text/html", `<title>Status</title><iframe src="https://status.example/shop?id=1"></iframe>`)
	for options, want := range map[string]string{
		`{}`: "by its own address: https://status.example/shop?id=1", `{"include": ["main"]}`: "matches include",
	} {
		if page, err := read(t, nil, at, rules(t, options)); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %+v, %v", options, page, err)
		}
	}
}

// A page whose text is about the same both ways can still hold another value.
func TestWhatACrawlLearnsOfValues(t *testing.T) {
	text := "<p>" + strings.Repeat("What a plan costs. ", 40) + "</p>"
	at := served(t, "text/html", text+`<b>$0</b><script src="/app.js"></script>`+lamp("0"))
	for options, want := range map[string]int{
		`{"fields": {"text": "p"}}`:  5,
		`{"fields": {"price": "b"}}`: 8,
		`{"fields": {"price": {"selector": "b", "required": true}, "text": "p"}, "formats": ["markdown"]}`: 8,
		`{"entries": {"selector": "b", "fields": {"price": {}}}}`:                                          8,
		`{"product": true}`: 8,
	} {
		b := &stub{page: text + "<b>$20</b>" + lamp("20")}
		r := reader(b)
		learned := NewSites()
		for range 8 {
			if _, err := readWith(t, r, at, func(o *Options) {
				rules(t, options)(o)
				o.Sites, o.Batch = learned, true
			}); err != nil {
				t.Fatal(err)
			}
		}
		r.Close()
		if b.shown != want {
			t.Errorf("%s: %d of 8 pages were shown, want %d", options, b.shown, want)
		}
	}
}

// lamp is what a page says of its product for machines.
func lamp(price string) string {
	return `<script type="application/ld+json">{"@type": "Product", "name": "Arc", "offers": {"price": ` + price + `, "priceCurrency": "EUR"}}</script>`
}

// rules sets the options of a request, of which the page has these fields or entries.
func rules(t *testing.T, text string) func(*Options) {
	return func(o *Options) {
		if err := wire.Read([]byte(text), o); err != nil {
			t.Fatal(err)
		}
	}
}

func served(t *testing.T, contentType, body string) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestFieldsAndEntries(t *testing.T) {
	page := `<title>Plans</title><aside class="price">$20</aside><main><h1>Pro</h1><ul><li><a href="/a">A</a><li><a href="/b">B</a></ul></main>`
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	fmt.Fprint(z, `<urlset><url><loc>https://example.com/a</loc></url></urlset>`)
	z.Close()
	for name, c := range map[string]struct{ contentType, body, options, want, keys string }{
		"alone": {"text/html", page, `{"fields": {"price": ".price", "gone": ".gone"}, "entries": {"selector": "li a", "key": "url", "fields": {"url": "@href"}}}`,
			`"fields":{"gone":null,"price":"$20"},"entries":[{"url":"@/a"},{"url":"@/b"}]}`, "@/a @/b"},
		"beside a format":             {"text/html", page, `{"formats": ["markdown"], "include": ["h1"], "fields": {"price": ".price"}}`, `"markdown":"# Pro","fields":{"price":"$20"}}`, ""},
		"of JSON":                     {"application/json", `{"v": 1.10}`, `{"fields": {"v": {"path": "v"}}}`, `"fields":{"v":1.10}}`, ""},
		"of a feed":                   {"text/xml", `<rss><channel><item><guid>1</guid><title>One</title></item></channel></rss>`, `{"entries": {}, "fields": {"first": "h2"}}`, `"fields":{"first":"One"},"entries":[{"id":"1","title":"One"}]}`, "1"},
		"of a sitemap that is packed": {"application/gzip", packed.String(), `{"entries": {}}`, `"entries":[{"url":"https://example.com/a"}]}`, "https://example.com/a"},
		"none, which may be":          {"text/html", page, `{"entries": {"selector": "ol", "fields": {"a": {}}, "allow_empty": true}}`, `"entries":[]}`, ""},
		"with a key they share":       {"text/html", page, `{"entries": {"selector": "li", "key": "a", "fields": {"a": {"selector": "a", "attribute": "href"}, "b": ".price"}}, "formats": ["links"]}`, `"entries":[{"a":"@/a","b":null},{"a":"@/b","b":null}]}`, "@/a @/b"},
		"of a product": {"text/html", page + lamp(`"1.299"`), `{"product": true, "formats": ["links"], "include": ["h1"]}`,
			`"links":[],"product":{"name":"Arc","price":1.299,"currency":"EUR"},"warnings":[{"code":"product","message":"the price is written as “1.299” and read as 1.299, though it may be 1299"}]}`, ""},
		"that share a key": {"text/html", page, `{"entries": {"selector": "li, li a", "fields": {"a": {}}}}`, `"entries":[{"a":"A"},{"a":"A"},{"a":"B"},{"a":"B"}],"warnings":[{"code":"entries","message":"2 of the 4 entries have the key of another"}]}`, "A A B B"},
	} {
		at := served(t, c.contentType, c.body)
		got, err := read(t, nil, at, rules(t, c.options))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var text bytes.Buffer
		e := json.NewEncoder(&text)
		e.SetEscapeHTML(false)
		if err := e.Encode(got.Document); err != nil {
			t.Fatal(err)
		}
		full := func(s string) string { return strings.ReplaceAll(s, "@", at) }
		if !strings.HasSuffix(strings.TrimSpace(text.String()), full(c.want)) || strings.Join(got.Keys, " ") != full(c.keys) {
			t.Errorf("%s: got %s with keys %q, want one that ends in %s", name, text.String(), got.Keys, full(c.want))
		}
	}
	for options, says := range map[string]string{
		`{"fields": {"a": ".gone"}}`: "none of the fields matched anything",
		`{"product": true}`:          "the page describes no product for machines",
		`{"entries": {"selector": "ol", "fields": {"a": {}}}, "formats": ["markdown"]}`: "the list has no entries",
	} {
		if _, err := read(t, nil, served(t, "text/html", page), rules(t, options)); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), says) || failure.Of(err).Status != 200 {
			t.Errorf("%s: got %v, want empty with the page's status that says %q", options, err, says)
		}
	}
}

// A product that is gone leads to a list, and an article to the site's first page.
func TestAFailureSaysWhereTheAddressLed(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>All lamps</h1>")
	}))
	t.Cleanup(s.Close)
	for _, options := range []string{`{"product": true}`, `{"fields": {"a": ".gone"}}`, `{"include": [".gone"]}`} {
		for path, led := range map[string]bool{"/lamp?to=/lamps": true, "/lamp?to=/lamp/": false, "/lamp": false} {
			_, err := read(t, nil, s.URL+path, rules(t, options))
			if !failure.Is(err, failure.Empty) || strings.HasSuffix(err.Error(), "; the address led to "+s.URL+"/lamps") != led || strings.Contains(err.Error(), "led to") != led {
				t.Errorf("%s of %s: %v", options, path, err)
			}
		}
	}
}

// A feed can list more than a page may hold. Its entries are taken from the feed itself.
func TestAFeedThatIsTooLargeForAPage(t *testing.T) {
	at := served(t, "text/xml", "<rss><channel><item><guid>1</guid><title>"+strings.Repeat("'", 3<<20)+"</title></item></channel></rss>")
	if got, err := read(t, nil, at, rules(t, `{"entries": {}}`)); err != nil || strings.Join(got.Keys, " ") != "1" {
		t.Errorf("its entries: %v", err)
	}
	for _, options := range []string{`{}`, `{"fields": {"first": "h2"}}`, `{"entries": {}, "formats": ["raw"]}`} {
		if _, err := read(t, nil, at, rules(t, options)); !failure.Is(err, failure.TooLarge) || failure.Of(err).Status != 200 {
			t.Errorf("%s: got %v, want too_large with the page's status", options, err)
		}
	}
}

// Of a page's two readings, the one that holds more of what was asked for is given.
// Large pages are taken apart one at a time, or a few of them would take all the memory
// there is.
func TestLargePagesTakeTurns(t *testing.T) {
	r := strings.Repeat
	packed := func(name, text string) string {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		if w, err := z.Create(name); err != nil {
			t.Fatal(err)
		} else if _, err := io.WriteString(w, text); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	of := reader(nil)
	other, end := of.large.Begin(t.Context())
	if err := content.Turn(other); err != nil {
		t.Fatal(err)
	}
	brief, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if next, _ := of.large.Begin(brief); !failure.Is(content.Turn(next), failure.Busy) {
		t.Error("one that does not get its turn in its time is not told so")
	}
	plainly := func(o *Options) { o.Browser, o.Timeout = Never, maxTimeout }
	type outcome struct {
		name string
		err  error
	}
	outcomes := make(chan outcome)
	var reading sync.WaitGroup
	for name, page := range map[string][2]string{
		"many elements":         {"text/html", r("<br>", 110_000) + "a"},
		"a long script":         {"text/html", "<p>a</p><script>" + r("a", content.LargeBytes) + "</script>"},
		"links that are long":   {"text/html", `<base href="https://example.com/` + r("a", 1000) + `/">` + r("<a href=b>c</a>", 5000)},
		"a feed of many parts":  {"text/xml", "<rss><channel>" + r("<a/>", 110_000) + "</channel></rss>"},
		"a long feed":           {"text/xml", "<rss><channel><a>" + r("a", content.LargeBytes) + "</a></channel></rss>"},
		"a part that is long":   {"application/zip", packed("word/document.xml", "<document><a>"+r("a", content.LargeBytes)+"</a></document>")},
		"a workbook that is it": {"application/zip", packed("xl/workbook.xml", "<workbook>"+r(" ", content.LargeBytes)+"</workbook>")},
	} {
		at := served(t, page[0], page[1])
		reading.Go(func() {
			_, err := readWith(t, of, at, plainly)
			outcomes <- outcome{name, err}
		})
	}
	if _, err := readWith(t, of, served(t, "text/html", r("<p>a</p>", 1000)), plainly); err != nil {
		t.Errorf("another page: %v", err)
	}
	select {
	case o := <-outcomes:
		t.Errorf("%s does not wait for its turn: %v", o.name, o.err)
	case <-time.After(2 * time.Second):
	}
	end()
	go func() { reading.Wait(); close(outcomes) }()
	for o := range outcomes {
		if failure.Is(o.err, failure.Timeout) {
			t.Errorf("%s, when its turn has come: %v", o.name, o.err)
		}
	}
}

func TestWhichReadingGivesTheValues(t *testing.T) {
	const script = `<script src="/app.js"></script>`
	long := "<p>" + strings.Repeat("What a plan costs. ", 40) + "</p>"
	no := failure.New(failure.Browser, "no")
	list := func(n int) (items string) {
		for i := range n {
			items += fmt.Sprintf("<li>%d</li>", i)
		}
		return items
	}
	const fields, entries = `{"fields": {"a": "b", "c": "i"}}`, `{"entries": {"selector": "li", "fields": {"a": {}}}}`
	for name, c := range map[string]struct {
		options, plain string
		browser        *stub
		shown          int // -1 when it makes no difference
		want, warning  string
		code           failure.Code
	}{
		"as many in both, of which a reader sees Chromium's": {fields, long + "<b>old</b>" + script, &stub{page: long + "<b>new</b>"}, 1, `"new"`, "", ""},
		"one that only Chromium shows":                       {fields, long + "<b>1</b>" + script, &stub{page: "<b>1</b><i>2</i>"}, 1, `"1" "2"`, "", ""},
		"one that Chromium does not show":                    {fields, "<b>1</b><i>2</i>" + script, &stub{page: long + "<b>1</b>"}, 1, `"1" "2"`, "", ""},
		"none without the scripts":                           {fields, long + script, &stub{page: "<b>1</b>"}, 1, `"1"`, "", ""},
		"none in Chromium":                                   {fields, "<b>1</b>" + script, &stub{page: long}, 1, `"1"`, "may be missing", ""},
		"none in both":                                       {fields, long + script, &stub{page: long}, 1, "", "", failure.Empty},
		"without one that is required":                       {`{"fields": {"a": "b", "c": {"selector": "i", "required": true}}}`, long + "<b>1</b>" + script, &stub{page: "<b>1</b><i>2</i>"}, 1, `"1" "2"`, "", ""},
		"values on a page Chromium cannot show":              {fields, "<b>1</b>" + script, &stub{err: no}, 1, `"1"`, "may be missing", ""},
		"none on a page Chromium cannot show":                {fields, long + script, &stub{err: no}, 1, "", "", failure.Browser},
		"a page without scripts":                             {fields, "<p>1</p>", &stub{page: "<b>1</b>"}, 0, "", "", failure.Empty},
		"a page that is not of the kind":                     {`{"fields": {"a": {"path": "a"}}}`, long + script, &stub{page: long}, -1, "", "", failure.UnsupportedType},
		"a product that a script describes":                  {`{"product": true}`, long + script, &stub{page: lamp("20")}, 1, "20", "", ""},
		"a product that only the plain page describes":       {`{"product": true}`, lamp("20") + script, &stub{page: long}, 1, "20", "may be missing", ""},
		"a product of which a script says more":              {`{"product": true}`, long + lamp("null, \"availability\": \"SoldOut\"") + script, &stub{page: lamp("20")}, 1, "20", "", ""},
		"a list that is longer in Chromium":                  {entries, long + list(4) + script, &stub{page: list(8)}, 1, "8", "", ""},
		"a list that is longer without":                      {entries, list(8) + script, &stub{page: long + list(4)}, 1, "8", "", ""},
		"a list that is about as long":                       {entries, long + list(9) + script, &stub{page: long + list(8)}, 1, "8", "", ""},
		"no list without the scripts":                        {entries, long + script, &stub{page: list(2)}, 1, "2", "", ""},
	} {
		got, err := read(t, c.browser, served(t, "text/html", c.plain), rules(t, c.options))
		if c.shown >= 0 && c.browser.shown != c.shown {
			t.Errorf("%s: the browser was used %d times, want %d", name, c.browser.shown, c.shown)
		}
		if c.code != "" {
			if !failure.Is(err, c.code) {
				t.Errorf("%s: got %v, %v, want %s", name, got, err, c.code)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		text := strconv.Itoa(len(got.Entries))
		if got.Product != nil {
			text = fmt.Sprint(*got.Product.Price)
		}
		if got.Fields != nil {
			text = strings.TrimSuffix(string(got.Fields["a"])+" "+string(got.Fields["c"]), " null")
		}
		if text != c.want || (got.Warnings.String() == "") != (c.warning == "") || !strings.Contains(got.Warnings.String(), c.warning) {
			t.Errorf("%s: got %s with warning %q, want %s with %q", name, text, got.Warnings.String(), c.want, c.warning)
		}
	}
}

func TestAVariantThatNobodyAskedFor(t *testing.T) {
	const page = `<script type="application/ld+json">{"@type": "Product", "name": "Arc", "offers": [
		{"url": "?variant=1", "price": 10}, {"url": "?variant=2", "price": 12}]}</script>`
	r, o, at := reader(&stub{page: page, adds: "?variant=2"}), Defaults(), served(t, "text/html", page)+"/lamp"
	defer r.Close()
	rules(t, `{"product": true, "browser": "always"}`)(&o)
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	got, err := r.Read(t.Context(), at, o)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.Remake(t.Context(), at, &fetch.Response{URL: got.FinalURL, Status: 200, Type: "text/html", Body: got.Original}, o)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*Page{got, again} {
		if p.FinalURL != at+"?variant=2" || *p.Product.Price != 10 || p.Product.PriceTo == nil || *p.Product.PriceTo != 12 || p.Warnings.String() == "" {
			t.Errorf("%s: %+v, with the warning %q; want the prices of both and a warning", p.FinalURL, p.Product, p.Warnings.String())
		}
	}
}

// What a page was kept from is said, and a list that there is none of is no missing browser.
func TestHostsThatAPageIsKeptFrom(t *testing.T) {
	s := origin(t)
	b := &stub{page: part, blocked: []string{"ads.example"}}
	page, err := read(t, b, s.URL+"/part", func(o *Options) { o.Block = []string{"trackers", "ads.example"} })
	if err != nil || !slices.Equal(page.Blocked, []string{"ads.example"}) {
		t.Errorf("%+v, %v", page, err)
	}
	b.page = "<p>Little.</p>"
	if page, err = read(t, b, s.URL+"/part", func(o *Options) { o.Block = []string{"ads.example"} }); err != nil || !strings.Contains(page.Text(), "What a plan costs.") || len(page.Blocked) != 1 || !page.Bare {
		t.Errorf("where the plain reading holds more: %+v, %v", page, err)
	}
	for _, at := range []string{"/part", "/page"} {
		if _, err := read(t, b, s.URL+at, func(o *Options) { o.Block = []string{"easy"} }); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "there is no list easy") {
			t.Errorf("%s: %v", at, err)
		}
	}
}

func TestWithoutABrowser(t *testing.T) {
	s := origin(t)
	page, err := read(t, nil, s.URL+"/half", nil)
	if err != nil || page.Text() != "Loading" || !strings.Contains(page.Warnings.String(), "browser") {
		t.Errorf("a page that seems to need one: %+v, %v; want it with a warning", page, err)
	}
	for path, options := range map[string]string{"/shell": `{}`, "/part": `{"fields": {"price": ".price"}}`} {
		if _, err := read(t, nil, s.URL+path, rules(t, options)); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "no Chrome or Chromium was found") {
			t.Errorf("a page that holds nothing without one: %v, want empty that says why", err)
		}
	}
	if _, err := read(t, nil, s.URL+"/page", func(o *Options) { o.Formats = []string{Screenshot} }); !failure.Is(err, failure.Browser) {
		t.Errorf("a screenshot: %v", err)
	}
}

func TestAScreenshot(t *testing.T) {
	b, u := &stub{page: "<p>Text</p>"}, origin(t).URL+"/page"
	got, err := read(t, b, u, func(o *Options) { o.Formats = []string{Screenshot} })
	if err != nil || string(got.Screenshot) != "png" || got.Text() != "" || got.Warnings.String() != "the screenshot is cut" || about(got) != "screenshot" {
		t.Errorf("%+v, %v", got, err)
	}
	var again Document
	text, err := wire.Write(got.Document)
	if err == nil {
		err = json.Unmarshal(text, &again)
	}
	if !strings.Contains(string(text), `"screenshot":"data:image/png;base64,cG5n"`) || !bytes.Equal(again.Screenshot, got.Screenshot) {
		t.Errorf("as JSON it is %s, and then %q, %v", text, again.Screenshot, err)
	}
	asked := func(change func(*Options)) string {
		o := Defaults()
		change(&o)
		text, err := wire.Write(o.Asking())
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	if asked(func(o *Options) { o.Formats, o.Exclude = []string{Markdown}, []string{".ad"} }) != asked(func(*Options) {}) {
		t.Error("what is made of a response is asked of the site")
	}
	if asked(func(o *Options) { o.Formats, o.Exclude = []string{Markdown, Screenshot}, []string{".ad"} }) == asked(func(o *Options) { o.Formats = []string{Screenshot} }) {
		t.Error("two pictures that show something else are asked for in one way")
	}
	for option, selector := range map[string]string{"include": "p:contains('Text')", "exclude": "p["} {
		o := Defaults()
		o.Formats = []string{Screenshot}
		if option == "include" {
			o.Include = []string{selector}
		} else {
			o.Exclude = []string{selector}
		}
		if err := o.Compile(); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), option) {
			t.Errorf("%s %s: %v", option, selector, err)
		}
	}
}

func TestAPageThatBreaksWebbEndsWithItself(t *testing.T) {
	b := &stub{page: "panic"}
	_, err := read(t, b, origin(t).URL+"/shell", nil)
	if !failure.Is(err, failure.Internal) || !strings.Contains(err.Error(), "a page nobody thought of") {
		t.Errorf("%v", err)
	}
	if b.open != 0 {
		t.Error("its turn did not end")
	}
}

// A page's time is what is spent on it, and not on others before it. Whoever cannot wait
// that long gives the reading a deadline.
func TestWaitingForATurnIsNotThePagesTime(t *testing.T) {
	t.Parallel()
	u := origin(t).URL + "/shell"
	second := func(o *Options) { o.Timeout = time.Second }
	if got, err := read(t, &stub{page: "<p>Text</p>", busy: 1200 * time.Millisecond}, u, second); err != nil || got.Text() != "Text" {
		t.Errorf("behind other pages: %v, %v", got, err)
	}
	if _, err := read(t, &stub{page: "<p>Text</p>", slow: 1200 * time.Millisecond}, u, second); !failure.Is(err, failure.Timeout) || !strings.Contains(err.Error(), "slow") {
		t.Errorf("a slow page: %v", err)
	}
	o := Defaults()
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := reader(&stub{page: "<p>Text</p>", busy: time.Minute}).Read(ctx, u, o); !failure.Is(err, failure.Timeout) {
		t.Errorf("a reader in a hurry: %v", err)
	}
}

// A host that holds what is no browser does not take the page's whole time, and one that is
// slow with whoever asks still gets to answer.
func TestAHostThatIsSlowToAnswer(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/held":
			<-r.Context().Done()
			return
		case "/begun":
			fmt.Fprint(w, shell)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		case "/refused":
			time.Sleep(200 * time.Millisecond)
			w.WriteHeader(http.StatusForbidden)
		default:
			time.Sleep(200 * time.Millisecond)
		}
		fmt.Fprint(w, "<p>What the server sent</p>")
	}))
	t.Cleanup(s.Close)
	none := failure.New(failure.UnsupportedType, "the browser shows web pages")
	for name, c := range map[string]struct {
		at      string
		browser *stub
		when    Mode
		want    string // the page's text, or what is said of its failure
	}{
		"Chromium is let in":              {"/held", &stub{page: "<p>What Chromium shows</p>"}, Auto, "What Chromium shows"},
		"Chromium has it whole":           {"/begun", &stub{page: "<p>What Chromium shows</p>"}, Auto, "What Chromium shows"},
		"nobody is":                       {"/held", &stub{err: none}, Auto, "took longer than allowed"},
		"it is refused while that waits":  {"/refused", &stub{page: "<p>What Chromium shows</p>", slow: 400 * time.Millisecond}, Auto, "What Chromium shows"},
		"both are":                        {"/refused", &stub{err: none}, Auto, "status 403"},
		"the answer is not for a browser": {"/slow", &stub{err: none}, Auto, "What the server sent"},
		"it comes first":                  {"/slow", &stub{page: "<p>What Chromium shows</p>", slow: time.Minute}, Auto, "What the server sent"},
		"a page nobody thought of":        {"/slow", &stub{page: "panic"}, Auto, "What the server sent"},
		"no browser is to be used":        {"/held", &stub{page: "<p>What Chromium shows</p>"}, Never, "took longer than allowed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := reader(c.browser)
			r.silence = 50 * time.Millisecond
			page, err := readWith(t, r, s.URL+c.at, func(o *Options) { o.Timeout, o.Browser = 2*time.Second, c.when })
			r.Close()
			got := fmt.Sprint(err)
			if err == nil {
				got = page.Text()
			}
			if !strings.Contains(got, c.want) {
				t.Errorf("%s; want %s", got, c.want)
			}
			if shown := c.browser.shown; c.when == Auto && shown != 1 || c.when == Never && shown != 0 || c.browser.open != 0 {
				t.Errorf("Chromium was asked %d times, and %d pages are open", shown, c.browser.open)
			}
		})
	}
}

func TestSelectorsThatMatchNothing(t *testing.T) {
	s := origin(t)
	if _, err := read(t, nil, s.URL+"/page", func(o *Options) { o.Include = []string{".price"} }); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "matches include") {
		t.Errorf("%v, want empty that names include", err)
	}
}

func TestLinesAreChosen(t *testing.T) {
	s := origin(t)
	for name, test := range map[string]struct {
		include, exclude []string
		markdown, warns  string
	}{
		"left out":  {nil, []string{"x"}, "# Title", ""},
		"only":      {[]string{"/^X$/"}, nil, "[X](" + s.URL + "/x)", ""},
		"none":      {[]string{"/^x$/"}, nil, "", "no line of the page has what include_lines names"},
		"none left": {[]string{"title"}, []string{"title"}, "", "exclude_lines leaves out every line that include_lines names"},
	} {
		page, err := read(t, nil, s.URL+"/page", func(o *Options) {
			o.Formats, o.IncludeLines, o.ExcludeLines = []string{Markdown, HTML, Links}, test.include, test.exclude
		})
		if err != nil || page.Text() != test.markdown || page.Warnings.String() != test.warns || test.warns != "" && about(page) != "empty" {
			t.Errorf("%s: %q, %q, %v, want %q and %q", name, page.Text(), page.Warnings.String(), err, test.markdown, test.warns)
		} else if !strings.Contains(page.HTML, "Title") || len(page.Links) != 1 {
			t.Errorf("%s: more than the Markdown is without them: %s, %v", name, page.HTML, page.Links)
		} else if text, err := json.Marshal(page.Document); err != nil || !strings.Contains(string(text), `"markdown":"`) {
			t.Errorf("%s: %s, %v, want the format that was asked for, though it is empty", name, text, err)
		}
	}
	if _, err := read(t, nil, s.URL+"/page", func(o *Options) { o.ExcludeLines = []string{"title", "x"} }); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "exclude_lines leaves out every line") {
		t.Errorf("%v, want empty that names exclude_lines", err)
	}
	// Its scripts may add what is left of a page.
	b := &stub{page: "<main><h1>Prices</h1><p>From $20</p></main>"}
	if page, err := read(t, b, s.URL+"/part", func(o *Options) { o.ExcludeLines = []string{"Prices", "plan costs"} }); err != nil || page.Text() != "From $20" {
		t.Errorf("%+v, %v", page, err)
	}
}

func TestAddresses(t *testing.T) {
	s := origin(t)
	page, err := read(t, nil, s.URL+"/page", func(o *Options) {
		o.Formats, o.Addresses = []string{Markdown, HTML, Links}, NoAddresses
	})
	if err != nil || page.Text() != "# Title\n\nX" {
		t.Errorf("%q, %v", page.Text(), err)
	} else if !strings.Contains(page.HTML, s.URL+"/x") || len(page.Links) != 1 {
		t.Errorf("more than the Markdown is without them: %s, %v", page.HTML, page.Links)
	}
}

func options(text string) (Options, error) {
	o := Defaults()
	err := wire.Read([]byte(text), &o)
	if err == nil {
		err = o.Compile()
	}
	return o, err
}

func TestOptions(t *testing.T) {
	o, err := options(`{"formats": ["markdown", "screenshot"], "full_page": true, "viewport": {"width": 800, "height": 600}, "content": "all",
		"include": ["main"], "exclude": [".ad"], "include_lines": ["a"], "exclude_lines": ["/b/i"], "wait_for": "#content", "wait": "1.5s", "mobile": true, "headers": {"X-A": "1"}, "timeout": "30s",
		"languages": ["de"], "insecure": true, "inline_images": true, "addresses": "all", "pdf_pages": "3-7", "browser": "always", "block": ["trackers", "Ads.example.com"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(o.Formats, " ") != "markdown screenshot" || !o.FullPage || o.Viewport.Width != 800 || o.Content != All || o.IncludeLines[0] != "a" || o.ExcludeLines[0] != "/b/i" || o.WaitFor != "#content" || o.Wait != 1500*time.Millisecond ||
		!o.Mobile || o.Headers["X-A"] != "1" || o.Timeout != 30*time.Second || o.Languages[0] != "de" || !o.Insecure || !o.InlineImages || o.PDFPages != "3-7" || o.Browser != Always || len(o.Block) != 2 {
		t.Errorf("%+v", o)
	}
	if o, err := options(`{}`); err != nil || o.Formats[0] != Markdown || o.Content != Main || o.Addresses != AllAddresses || o.Timeout != time.Minute || o.Browser != Auto {
		t.Errorf("the defaults: %+v, %v", o, err)
	}
	if o, err := options(`{"entries": {}}`); err != nil || o.Formats != nil {
		t.Errorf("rules alone: %+v, %v", o, err)
	} else if text, err := wire.Write(o); err != nil || strings.Contains(string(text), "formats") {
		t.Errorf("rules alone are written as %s, %v, and read again as something else", text, err)
	}
	if o, err := options(`{"ask": "The price", "include": ["main"]}`); err != nil || o.Formats != nil || o.Ask.Prompt != "The price" || !o.Asks() {
		t.Errorf("a question alone: %+v, %v", o, err)
	} else if u := o.Unasked(); u.Asks() || strings.Join(u.Formats, " ") != Markdown || o.Formats != nil {
		t.Errorf("the page that a model is given is read with %+v, and the question became %+v", u, o)
	}
	if _, err := options(`{"ask": "The price", "formats": ["links"], "exclude_lines": ["Sponsored"]}`); err != nil {
		t.Errorf("lines of what a model is given: %v", err)
	}
	if _, err := options(`{"ask": "The price", "addresses": "none"}`); err != nil {
		t.Errorf("the addresses of what a model is given: %v", err)
	}
	if o, err := options(`{"summary": true, "formats": ["links"], "fields": {"a": "h1"}, "ask": {"prompt": "The price", "schema": {"type": "object"}}}`); err != nil || strings.Join(o.Formats, " ") != Links {
		t.Errorf("a model beside all else: %+v, %v", o, err)
	} else if text, err := wire.Write(o); err != nil || !strings.Contains(string(text), `"ask":{"prompt":"The price","schema":{"type":"object"}}`) || !strings.Contains(string(text), `"summary":true`) {
		t.Errorf("a question is written as %s, %v", text, err)
	}
	for text, names := range map[string]string{
		`{"ask": ""}`:                                                 "ask",
		`{"ask": 3}`:                                                  "ask: this option takes a question in words or an object",
		`{"ask": {}}`:                                                 "ask",
		`{"ask": {"schemas": {}}}`:                                    `"ask.schemas"`,
		`{"ask": {"schema": {"type": "no"}}}`:                         "ask: schema",
		`{"summary": "short"}`:                                        "summary",
		`{"format": ["markdown"]}`:                                    `"format"`,
		`{"fields": {"a": "div["}}`:                                   "fields.a",
		`{"fields": {"a": {"b": 1}}}`:                                 `"fields.a.b"`,
		`{"formats": [], "entries": {}}`:                              "formats",
		`{"include": ["p"], "entries": {}}`:                           "include",
		`{"content": "all", "entries": {}}`:                           "content",
		`{"wait_for": "p:contains('a')"}`:                             "wait_for",
		`{"include_lines": ["a"], "product": true}`:                   "include_lines",
		`{"exclude_lines": ["a"], "formats": ["html", "screenshot"]}`: "include_lines and exclude_lines: these are lines of the markdown",
		`{"exclude_lines": ["/a"], "include_lines": ["/(/"]}`:         `include_lines: "/(/": `,
		`{"addresses": "images"}`:                                     `addresses: "images" is not all, links or none`,
		`{"addresses": "none", "entries": {}}`:                        "addresses",
		`{"addresses": "none", "formats": ["html"]}`:                  "addresses: these are those of the markdown",
		`{"addresses": "links", "inline_images": true}`:               "inline_images",
		`{"formats": ["pdf"]}`:                                        `"pdf"`,
		`{"formats": []}`:                                             "formats",
		`{"content": "page"}`:                                         "content",
		`{"timeout": "10ms"}`:                                         "timeout: 10ms is not between 1s and 5m",
		`{"wait": "90s"}`:                                             "wait",
		`{"wait_for": "div["}`:                                        "wait_for",
		`{"include": ["div["]}`:                                       "include",
		`{"exclude": ["div["]}`:                                       "exclude",
		`{"viewport": {"width": 1}}`:                                  "viewport",
		`{"full_page": true}`:                                         "full_page",
		`{"headers": {"a b": "secret-value"}}`:                        "headers",
		`{"pdf_pages": "-1"}`:                                         "pdf_pages",
		`{"browser": "sometimes"}`:                                    "browser",
		`{"browser": "never", "mobile": true}`:                        "browser",
		`{"block": ["https://ads.example.com/"]}`:                     `block: "https://ads.example.com/" is neither a host`,
		`{"block": ["*.example.com"]}`:                                "block",
		`{"block": ["10.0.0.1"]}`:                                     "block",
		`{"block": ["a"` + strings.Repeat(`,"a"`, 100) + `]}`:         "block: at most 100",

		`{"method": "PUT", "body": "secret-value"}`:                "method: \"PUT\" is not GET or POST",
		`{"method": "GET", "body": "secret-value"}`:                "body",
		`{"body": "secret-value", "browser": "always"}`:            "body: ",
		`{"method": "POST", "formats": ["screenshot"]}`:            "method: ",
		`{"body": "` + strings.Repeat("secret-value", 6000) + `"}`: "body: at most 64 KB",

		`{"browser": "never", "actions": [{"click": "a"}]}`:                         "browser",
		`{"actions": [{"click": "a"}, {}]}`:                                         "actions.1: say what to do",
		`{"actions": [{"click": "a", "press": "Enter"}]}`:                           "actions.0: an action does one thing, and this one names click and press",
		`{"actions": [{"type": "click", "selector": "a"}]}`:                         `no option "actions.0.type"`,
		`{"actions": [{"click": "a["}]}`:                                            "actions.0.click",
		`{"actions": [{"click": "a:contains('b')"}]}`:                               "actions.0.click",
		`{"actions": [{"scroll": 3, "in": "a["}]}`:                                  "actions.0.in",
		`{"actions": [{"click": "a", "times": 0}]}`:                                 "actions.0.times",
		`{"actions": [{"click": "a", "times": 101}]}`:                               "actions.0.times",
		`{"actions": [{"press": "Enter", "times": 2}]}`:                             "actions.0.times: this is for click, and not for press",
		`{"actions": [{"click_each": ".tab", "times": 2}]}`:                         "actions.0.times: this is for click, and not for click_each",
		`{"actions": [{"click": ".tab", "keep": ".plans"}]}`:                        "actions.0.keep: this is for click_each, and not for click",
		`{"actions": [{"then_each": ".tab", "click": "a"}]}`:                        "actions.0.then_each: this is for click_each, and not for click",
		`{"actions": [{"click_each": ".tab", "keep": "p:contains(a)"}]}`:            "actions.0.keep",
		`{"actions": [{"scroll": 2, "optional": true}]}`:                            "actions.0.optional: this is for click, click_each, fill, select",
		`{"actions": [{"scroll": -1}]}`:                                             "actions.0.scroll",
		`{"actions": [{"press": "Return"}]}`:                                        "actions.0.press",
		`{"actions": [{"press": "Control+A"}]}`:                                     "actions.0.press",
		`{"actions": [{"fill": "a"}]}`:                                              "actions.0.with",
		`{"actions": [{"click": "a", "with": "secret-value"}]}`:                     "actions.0.with",
		`{"actions": [{"select": "a"}]}`:                                            "actions.0.option",
		`{"actions": [{"wait": "-1s"}]}`:                                            "actions.0.wait",
		`{"actions": [{"wait": "40s"}, {"wait": "15s"}], "wait": "10s"}`:            "all their waiting, 1m5s",
		`{"actions": [{"wait": "5s"}], "timeout": "5s"}`:                            "less than the timeout",
		`{"actions": [` + strings.Repeat(`{"press":"a"},`, 50) + `{"press":"a"}]}`:  "actions: at most 50",
		`{"actions": [{"fill": "a", "with": "` + strings.Repeat("a", 2001) + `"}]}`: "actions.0.with: at most 2000",
	} {
		_, err := options(text)
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), names) || strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%s: %v, want invalid_request that names %s", text, err, names)
		}
	}
}

func TestActionsThatWereCutShort(t *testing.T) {
	b := &stub{page: "<main><p>Entry 1</p></main>", short: []string{"actions.0, scroll 2: more", "actions.1, click: more"}}
	page, err := read(t, b, origin(t).URL+"/page", func(o *Options) { o.Actions = []Action{{Scroll: 2}} })
	if err != nil || page.Warnings.String() != "actions.0, scroll 2: more; actions.1, click: more" || about(page) != "action action" {
		t.Errorf("%+v, %v", page, err)
	}
}

// What a page lacked explains a failure to find something on it, and no other failure. An
// action waits for its element by itself, so what may still come is no reason for its failure.
func TestWhatAPageLackedExplainsAFailure(t *testing.T) {
	const parts = "nothing there; parts of the page did not come, which may hold what is missing: "
	lost, late := Lack{Lost: []string{"a.example (status 503)"}, Late: []string{"b.example"}, Busy: true}, Lack{Late: []string{"b.example"}, Busy: true}
	for _, c := range []struct {
		code failure.Code
		lack Lack
		want failure.Code
		says string
	}{
		{failure.Empty, Lack{}, failure.Empty, "nothing there"},
		{failure.Empty, lost, failure.Network, parts + "a.example (status 503), b.example (still awaited)"},
		{failure.Empty, late, failure.Network, parts + "b.example (still awaited)"},
		{failure.Empty, Lack{Busy: true}, failure.Timeout, "nothing there; the page's scripts were still at work when it was read, and may bring it"},
		{failure.Action, lost, failure.Network, parts + "a.example (status 503), b.example (still awaited)"},
		{failure.Action, late, failure.Action, "nothing there"},
		{failure.Refused, lost, failure.Refused, "nothing there"},
	} {
		f := failure.New(c.code, "nothing there")
		if c.lack.Explain(f); f.Code != c.want || f.Message != c.says {
			t.Errorf("%s, %+v: %v, want %s: %s", c.code, c.lack, f, c.want, c.says)
		}
	}
	lost.Explain(nil)
}

// The scripts that a page was given from what is kept may be why it does not hold what was asked
// for. The next reading has them from their sites.
func TestScriptsOfAPageThatFailedAreForgotten(t *testing.T) {
	s, o := origin(t), Defaults()
	o.Browser = Always
	for page, want := range map[string]int{"<h1>Prices</h1><p>10</p>": 0, shell: 1} {
		b := &stub{page: page}
		c := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Private: true}, Spacing: time.Millisecond})
		r := NewReader(c, b)
		if err := o.Compile(); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Read(t.Context(), s.URL+"/page", o); (err != nil) != (want > 0) || b.forgets != want {
			t.Errorf("%s: forgotten %d times, want %d, %v", page, b.forgets, want, err)
		}
	}
}
