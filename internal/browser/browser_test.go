package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

// installed is the browser of this machine. The test is skipped when there is none.
func installed(t *testing.T) string {
	t.Helper()
	path := Find()
	if path == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	return path
}

// local is a browser of this machine that may reach what the guard allows.
func local(t *testing.T, g *address.Guard) *Browser {
	t.Helper()
	path := installed(t)
	// The runners of CI give a browser no user namespace to build its sandbox in, and the
	// pages here are the test's own.
	b := New(Options{Path: path, NoSandbox: os.Getenv("CI") != "", Client: fetch.New(fetch.Options{Version: "1.0", Guard: g, Spacing: time.Millisecond})})
	t.Cleanup(b.Close)
	return b
}

func view(t *testing.T, raw string, o scrape.Options) scrape.View {
	t.Helper()
	u, err := address.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	image := false
	for _, f := range o.Formats {
		image = image || f == scrape.Screenshot
	}
	return scrape.View{URL: u, Options: &o, Languages: o.Languages, Image: image}
}

type site struct {
	*httptest.Server
	mu   sync.Mutex
	seen map[string]http.Header
}

func newSite(t *testing.T) *site {
	s := &site{seen: map[string]http.Header{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen[r.URL.Path] = r.Header
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/app":
			fmt.Fprint(w, `<title>App</title><div id="root"></div><img src="/image.png"><script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `alert("wait"); fetch("/data").then(r => r.text()).then(t => {
				document.getElementById("root").innerHTML = "<p>" + t + " " + innerWidth + " " + navigator.language + "</p>";
				setTimeout(() => document.getElementById("root").innerHTML += "<p id=late>late</p>", 1500);
			})`)
		case "/data":
			fmt.Fprint(w, "from the server")
		case "/denied":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<h1>No</h1>")
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "text")
		case "/unfinished":
			fmt.Fprint(w, "<p>The first")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/cut":
			w.Header().Set("Content-Length", "1000")
			fmt.Fprint(w, "<p>The first")
		case "/hangs":
			fmt.Fprint(w, `<p>Text</p><script async src="/never.js"></script>`)
		case "/never.js":
			<-r.Context().Done()
		case "/lost", "/waits", "/failing", "/works":
			fmt.Fprintf(w, `<div id="root"></div><script src="%s.js"></script>`, r.URL.Path)
		case "/lost.js":
			panic(http.ErrAbortHandler) // the connection breaks
		case "/waits.js":
			fmt.Fprint(w, `fetch("/never.js").then(() => root.textContent = "It is built")`)
		case "/failing.js":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/works.js":
			fmt.Fprint(w, `for (const began = Date.now(); Date.now() < began + 11000;); root.textContent = "It is built"`)
		case "/slow":
			fmt.Fprint(w, `<div id="root"></div><script>import("/slow.js")</script>`)
		case "/slow.js":
			w.Header().Set("Content-Type", "text/javascript")
			for range 50 { // for longer than a request is waited for that brings nothing
				fmt.Fprintf(w, "/* %s */\n", strings.Repeat("a", 4<<10))
				w.(http.Flusher).Flush()
				select {
				case <-time.After(100 * time.Millisecond):
				case <-r.Context().Done():
				}
			}
			fmt.Fprint(w, `root.textContent = "It is built"`)
		case "/busy":
			// As frameworks do it: in short pieces, one after another, for longer than a page is
			// quiet before it is ready.
			fmt.Fprint(w, `<p id="root"></p><script>
				const began = Date.now(), next = new MessageChannel();
				next.port1.onmessage = () => {
					for (const now = performance.now(); performance.now() < now + 5;);
					if (Date.now() < began + 1500) next.port2.postMessage(""); else root.textContent = "It is built";
				};
				next.port2.postMessage("");</script>`)
		case "/bare":
			fmt.Fprint(w, `<p>Text</p><script>setTimeout(() => document.documentElement.remove())</script>`)
		case "/bare/again":
			fmt.Fprint(w, `<p>Text</p><script>const all = document.documentElement;
				setTimeout(() => all.remove()); setTimeout(() => { all.append("again"); document.append(all) }, 1500)</script>`)
		case "/tall":
			fmt.Fprint(w, `<body style="margin:0"><div style="height:3000px">tall</div>`)
		case "/away":
			http.Redirect(w, r, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)+"/tall", http.StatusFound)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) header(path string) http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[path]
}

func TestShow(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)

	t.Run("a page its scripts build", func(t *testing.T) {
		o := scrape.Defaults()
		o.Headers, o.Languages = map[string]string{"X-Mine": "secret", "Cookie": "a=1"}, []string{"de-DE", "de"}
		got, err := b.Show(t.Context(), view(t, s.URL+"/app", o))
		if err != nil {
			t.Fatal(err)
		}
		if body := string(got.Body); !strings.Contains(body, "<p>from the server 1280 de-DE</p>") || strings.Contains(body, "late") {
			t.Errorf("the page as shown: %s", body)
		}
		if got.Status != 200 || got.URL != s.URL+"/app" {
			t.Errorf("%d %s", got.Status, got.URL)
		}
		h := s.header("/app")
		if a := h.Get("User-Agent"); !strings.HasSuffix(a, " webb/1.0") || strings.Contains(a, "Headless") {
			t.Errorf("sent as %q", a)
		}
		if h.Get("X-Mine") != "secret" || h.Get("Cookie") != "a=1" || !strings.HasPrefix(h.Get("Accept-Language"), "de-DE,de") {
			t.Errorf("sent %v", h)
		}
		if s.header("/image.png") != nil {
			t.Error("an image was loaded that no picture needs")
		}
	})

	t.Run("a page its scripts take long to build", func(t *testing.T) {
		got, err := b.Show(t.Context(), view(t, s.URL+"/busy", scrape.Defaults()))
		if err != nil || !strings.Contains(string(got.Body), ">It is built</p>") {
			t.Errorf("%v, %s", err, got.Body)
		}
	})

	t.Run("an element that comes late", func(t *testing.T) {
		o := scrape.Defaults()
		o.WaitFor = "#late"
		got, err := b.Show(t.Context(), view(t, s.URL+"/app", o))
		if err != nil || !strings.Contains(string(got.Body), "late") {
			t.Errorf("%v", err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		o.WaitFor = "#never"
		if _, err := b.Show(ctx, view(t, s.URL+"/app", o)); !failure.Is(err, failure.Timeout) || !strings.Contains(err.Error(), "#never") {
			t.Errorf("an element that never comes: %v", err)
		}
	})

	t.Run("a phone", func(t *testing.T) {
		o := scrape.Defaults()
		o.Mobile = true
		if _, err := b.Show(t.Context(), view(t, s.URL+"/app", o)); err != nil {
			t.Fatal(err)
		}
		if a := s.header("/app").Get("User-Agent"); !strings.Contains(a, "(Linux; Android 10; K)") || !strings.Contains(a, " Mobile Safari/") {
			t.Errorf("sent as %q", a)
		}
	})

	t.Run("pictures", func(t *testing.T) {
		for full, height := range map[bool]int{false: 600, true: 3000} {
			o := scrape.Defaults()
			o.Formats, o.FullPage, o.Viewport = []string{scrape.Screenshot}, full, &scrape.Viewport{Width: 900, Height: 600}
			got, err := b.Show(t.Context(), view(t, s.URL+"/tall", o))
			if err != nil {
				t.Fatal(err)
			}
			image, err := png.DecodeConfig(bytes.NewReader(got.Picture.PNG))
			if err != nil || image.Width != 900 || image.Height != height {
				t.Errorf("full page %v: %+v, %v; want 900 by %d", full, image, err, height)
			}
		}
	})

	t.Run("failures", func(t *testing.T) {
		if _, err := b.Show(t.Context(), view(t, s.URL+"/denied", scrape.Defaults())); !failure.Is(err, failure.Refused) || failure.Of(err).Status != 403 {
			t.Errorf("a refusal: %v", err)
		}
		if _, err := b.Show(t.Context(), view(t, s.URL+"/text", scrape.Defaults())); !failure.Is(err, failure.UnsupportedType) {
			t.Errorf("a text file: %v", err)
		}
		if _, err := b.Show(t.Context(), view(t, "http://127.0.0.1:1/", scrape.Defaults())); !failure.Is(err, failure.Network) {
			t.Errorf("a host that is down: %v", err)
		}
		if _, err := b.Show(t.Context(), view(t, s.URL+"/cut", scrape.Defaults())); !failure.Is(err, failure.Network) {
			t.Errorf("a page that is cut short: %v", err)
		}
	})
}

// open is a page as it is once it was shown, to look at what follows step by step.
func open(t *testing.T, b *Browser, raw string) *page {
	t.Helper()
	root, agent, err := b.take(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.give)
	tab, closeTab := chromedp.NewContext(root)
	t.Cleanup(closeTab)
	tab, end := context.WithTimeout(tab, 30*time.Second)
	t.Cleanup(end)
	p := b.page(tab, end, view(t, raw, scrape.Defaults()))
	if _, err := p.show(agent); err != nil {
		t.Fatal(err)
	}
	return p
}

// While Chromium puts a page of its own in the place of one that failed, there is for a
// moment a document without an element. What failed is said then, and not what a script
// makes of it.
func TestWhatFailedIsSaidFirst(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)
	for name, test := range map[string]struct {
		status int64
		want   failure.Code
	}{"a page that is down": {0, failure.Network}, "a page that refuses": {403, failure.Refused}} {
		p := open(t, b, s.URL+"/tall")
		if _, err := chromedp.Run(p.ctx, chromedp.Evaluate[bool]("document.documentElement.remove(), true")); err != nil {
			t.Fatal(err)
		}
		p.mu.Lock()
		p.shown.failed = "net::ERR_FAILED"
		p.shown.response = nil
		if test.status != 0 {
			p.shown.response = &network.Response{URL: s.URL + "/tall", Status: test.status}
		}
		p.mu.Unlock()
		for step, do := range map[string]func() error{
			"it is read":       func() error { _, err := p.capture(); return err },
			"it has to settle": func() error { return p.settle(quiet) },
			"it is waited for": func() error { return p.appears("div") },
			"it is acted on":   func() error { _, err := p.ready(ask{Do: "click", Selector: "div"}, false); return err },
		} {
			began := time.Now()
			if err := do(); !failure.Is(err, test.want) || time.Since(began) > 2*time.Second {
				t.Errorf("%s, as %s: %v after %v, want %s at once", name, step, err, time.Since(began), test.want)
			}
		}
	}
}

func TestADocumentWithoutAnElement(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)
	got, err := b.Show(t.Context(), view(t, s.URL+"/bare", scrape.Defaults()))
	if !failure.Is(err, failure.Empty) {
		t.Errorf("%v, %v; want empty", got, err)
	}
	// One that comes to have an element is a page.
	if got, err := b.Show(t.Context(), view(t, s.URL+"/bare/again", scrape.Defaults())); err != nil || !strings.Contains(string(got.Body), "again") {
		t.Errorf("one that is built anew: %v, %v", got, err)
	}
}

func TestAHostThatIsAskedTooOftenIsLeftAlone(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string][2]string{"with a page": {"text/html", "<p>Too many requests</p>"}, "with a text": {"text/plain", "Too many"}, "with nothing": {"text/html", ""}} {
		b, asked := local(t, &address.Guard{Private: true}), atomic.Int32{}
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				asked.Add(1)
			}
			w.Header().Set("Content-Type", answer[0])
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, answer[1])
		}))
		defer s.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		for range 2 {
			_, err := b.Show(ctx, view(t, s.URL+"/", scrape.Defaults()))
			if f := failure.Of(err); f == nil || f.Code != failure.RateLimited || time.Until(f.RetryAt).Round(time.Minute) != time.Hour {
				t.Errorf("%s: %v, want rate_limited for an hour", name, err)
			}
		}
		if n := asked.Load(); n != 1 {
			t.Errorf("%s: the host was asked %d times, want once", name, n)
		}
	}
}

// A tab can be open before it is known whether its page is to be shown.
func TestATabWaitsUntilItMayAsk(t *testing.T) {
	t.Parallel()
	s, b := newSite(t), local(t, &address.Guard{Private: true})
	no := errors.New("the page needs no browser")
	for name, says := range map[string]error{"it may not": no, "it may": nil} {
		v := view(t, s.URL+"/text", scrape.Defaults())
		v.Go = func(context.Context) error {
			if s.header("/text") != nil {
				t.Errorf("%s: the site was asked before", name)
			}
			return says
		}
		if says == nil {
			v.URL = v.URL.JoinPath("/tall")
		}
		if _, err := b.Show(t.Context(), v); !errors.Is(err, says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.header("/text") != nil {
		t.Error("the site was asked for a page that was not to be shown")
	}
}

func TestHeadersStayWithTheHostTheUserNamed(t *testing.T) {
	t.Parallel()
	b, s, other := local(t, &address.Guard{Private: true}), newSite(t), newSite(t)
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen[r.URL.Path] = r.Header
		s.mu.Unlock()
		switch r.URL.Path {
		case "/moved", "/part":
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
		case "/own":
			http.Redirect(w, r, "/page", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<p>Text</p><script src="/part"></script><script src="%s/script"></script>`, other.URL)
		}
	})
	o := scrape.Defaults()
	o.Headers = map[string]string{"X-Mine": "secret", "Cookie": "a=1", "Authorization": "Bearer mine"}
	for _, path := range []string{"/own", "/moved"} {
		if _, err := b.Show(t.Context(), view(t, s.URL+path, o)); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range o.Headers {
		for _, path := range []string{"/own", "/page", "/part", "/moved"} {
			if got := s.header(path).Get(name); got != value {
				t.Errorf("%s was sent to %s of the host named as %q", name, path, got)
			}
		}
		for _, path := range []string{"/part", "/script", "/moved"} {
			if h := other.header(path); h == nil || h.Get(name) != "" {
				t.Errorf("%s was sent to %s of another host: %v", name, path, h)
			}
		}
	}
}

// A page of another host, to which the one named led or that stands in a frame of it, asks
// that one for things as anybody would and not in the user's name.
func TestAnotherHostsPageDoesNotUseTheHeaders(t *testing.T) {
	t.Parallel()
	b, s, other := local(t, &address.Guard{Private: true}), newSite(t), newSite(t)
	const asks = `<p>Text</p><script src="%[1]s/%[2]s-script"></script><script src="%[1]s/%[2]s-silent" referrerpolicy="no-referrer"></script>
		<iframe src="%[1]s/%[2]s-frame"></iframe><iframe src="%[1]s/%[2]s-hidden" referrerpolicy="no-referrer"></iframe><script>fetch("%[1]s/%[2]s-post", {method: "POST", mode: "no-cors", body: "x"})</script>`
	page := func(whose string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			s.mu.Lock()
			s.seen[r.URL.Path] = r.Header
			s.mu.Unlock()
			switch r.URL.Path {
			case "/moved":
				http.Redirect(w, r, other.URL+"/page", http.StatusFound)
			case "/around":
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, `<p>Text</p><iframe src="%s/framed"></iframe>`, other.URL)
			case "/page":
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, asks, s.URL, whose)
			case "/framed":
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, asks, s.URL, "framed")
			}
		}
	}
	s.Config.Handler, other.Config.Handler = page("own"), page("other")
	o := scrape.Defaults()
	o.Headers = map[string]string{"Authorization": "Bearer mine"}
	for _, path := range []string{"/page", "/moved", "/around"} {
		if _, err := b.Show(t.Context(), view(t, s.URL+path, o)); err != nil {
			t.Fatal(err)
		}
	}
	for whose, want := range map[string]string{"own": "Bearer mine", "other": "", "framed": ""} {
		for _, what := range []string{"script", "silent", "frame", "hidden", "post"} {
			if h := s.header("/" + whose + "-" + what); h == nil || h.Get("Authorization") != want {
				t.Errorf("the %s page's %s was sent with %q, want %q: %v", whose, what, h.Get("Authorization"), want, h)
			}
		}
	}
}

// A tab that is opened before its page is known to need one takes no other page's place.
func TestAPlaceToSpare(t *testing.T) {
	t.Parallel()
	b := New(Options{Pages: 2})
	one, _ := b.Spare()
	two, asked := b.Spare()
	if one == nil || two == nil {
		t.Fatal("no place in a browser that shows nothing")
	}
	if none, _ := b.Spare(); none != nil {
		t.Error("a third place of two")
	}
	brief, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := b.Turn(brief, false); !failure.Is(err, failure.Busy) {
		t.Errorf("a page that gets no place in its time: %v", err)
	}
	one()
	last, err := b.Turn(t.Context(), false) // without asking for the other
	if err != nil {
		t.Fatal(err)
	}
	given := make(chan struct{})
	go func() {
		<-asked
		two()
		close(given)
	}()
	next, err := b.Turn(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	<-given
	last()
	next()
}

// The end of what a worker is loaded from is told to nobody.
func TestAWorkerHoldsNoPageUp(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/worker.js" {
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, "postMessage(1)")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<p id="all"></p><script>
			for (const at of ["/worker.js", URL.createObjectURL(new Blob(["postMessage(1)"]))])
				new Worker(at).onmessage = () => all.append("one ");</script>`)
	}))
	defer s.Close()
	p := open(t, local(t, &address.Guard{Private: true}), s.URL)
	if _, err := run[bool](p.ctx, `new Promise((done) => (function look() {
		all.innerText === "one one" ? done(true) : setTimeout(look, 10);
	})())`); err != nil {
		t.Errorf("the workers did not run: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.underWay {
		if !r.aside {
			t.Error("a worker holds the page up")
		}
	}
}

// A part of a page that never comes does not keep the page from being read, or not for
// longer than the page may take.
func TestAPageThatNeverSettles(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)
	t.Cleanup(s.CloseClientConnections)
	v := view(t, s.URL+"/hangs", scrape.Defaults())
	brief, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := b.Show(brief, v); !failure.Is(err, failure.Timeout) {
		t.Errorf("within a second: %v", err)
	}
	got, err := b.Show(t.Context(), v)
	if err != nil || !strings.Contains(string(got.Body), "<p>Text</p>") {
		t.Errorf("given time: %v", err)
	}
}

// A page that shows nothing because a part of it did not come is not an empty one, and what
// became of the part is said with it.
func TestAPartThatDoesNotCome(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)
	t.Cleanup(s.CloseClientConnections)
	for path, lost := range map[string]string{"/lost": "127.0.0.1 (net::ERR_", "/waits": "127.0.0.1", "/failing": "127.0.0.1 (status 503)", "/app": "", "/bare/again": ""} {
		got, err := b.Show(t.Context(), view(t, s.URL+path, scrape.Defaults()))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if all := strings.Join(append(got.Lack.Lost, got.Lack.Late...), ", "); !strings.HasPrefix(all, lost) || lost == "" && all != "" {
			t.Errorf("%s: lost %q, not %q", path, all, lost)
		}
	}
	kept, _ := proxied(t, installed(t), `<div id="root"></div><script src="http://parts.example/a.js"></script><script src="http://www.googletagmanager.com/gtm.js"></script>`, public)
	o := scrape.Defaults()
	o.Block = []string{"parts.example", "trackers"}
	if got, err := kept.Show(t.Context(), view(t, "http://example.net/", o)); err != nil || len(got.Lack.Lost)+len(got.Lack.Late) > 0 || len(got.Blocked) != 2 {
		t.Errorf("parts that the user keeps out: %+v, %v", got, err)
	}
	o = scrape.Defaults()
	o.Actions = []scrape.Action{{Click: "#buy"}}
	if _, err := b.Show(t.Context(), view(t, s.URL+"/failing", o)); !failure.Is(err, failure.Network) || !strings.Contains(err.Error(), "#buy") || !strings.Contains(err.Error(), "status 503") {
		t.Errorf("an element that a part was to bring: %v", err)
	}
}

// The browser tells of a script as it comes, and not only once all of it is there: one that takes
// its time is no request that brings nothing.
func TestAScriptThatComesSlowly(t *testing.T) {
	t.Parallel()
	b, s := local(t, &address.Guard{Private: true}), newSite(t)
	got, err := b.Show(t.Context(), view(t, s.URL+"/slow", scrape.Defaults()))
	if err != nil {
		t.Fatal(err)
	}
	if body := string(got.Body); !strings.Contains(body, `<div id="root">It is built</div>`) || len(got.Lack.Late) > 0 {
		t.Errorf("the page as shown: %s, without %v", body, got.Lack.Late)
	}
}

// A browser that ends without a word was ended by somebody, as by a system that is short of
// memory.
func TestABrowserThatEndsAsItStarts(t *testing.T) {
	t.Parallel()
	for script, want := range map[string]string{
		"kill -9 $$":              "chrome failed to start: signal: killed",
		"exit 3":                  "chrome failed to start: exit status 3",
		"echo no display; exit 1": "chrome failed to start: no display",
	} {
		path := filepath.Join(t.TempDir(), "browser")
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		b := New(Options{Path: path, Client: fetch.New(fetch.Options{Version: "1.0"})})
		if _, err := b.Show(t.Context(), view(t, "https://example.com/", scrape.Defaults())); !failure.Is(err, failure.Browser) || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v, want %s", script, err, want)
		}
	}
}

// Whoever asked for a page may be gone while the browser starts for it. The next one gets a
// browser all the same.
func TestAStartThatNobodyWaitsFor(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	for _, after := range []time.Duration{0, time.Millisecond, 3 * time.Millisecond, 10 * time.Millisecond, 100 * time.Millisecond} {
		gone, cancel := context.WithTimeout(t.Context(), after)
		defer cancel()
		taken := make(chan error, 1)
		go func() {
			_, _, err := b.take(gone)
			taken <- err
		}()
		select {
		case err := <-taken:
			if !failure.Is(err, failure.Timeout) {
				t.Errorf("a start given up after %v: %v", after, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("a start given up after %v never ends", after)
		}
	}
	if got, err := b.Show(t.Context(), view(t, written(t, "<p>Text"), scrape.Defaults())); err != nil || !strings.Contains(string(got.Body), "Text") {
		t.Errorf("the next page: %v", err)
	}
}

func TestABrowserReachesOnlyWhatWebbMay(t *testing.T) {
	t.Parallel()
	inside := newSite(t)
	named := newSite(t)
	b := local(t, &address.Guard{Hosts: []string{"localhost"}})
	allowed := strings.Replace(named.URL, "127.0.0.1", "localhost", 1)

	named.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, inside.URL+"/tall", http.StatusFound)
			return
		}
		fmt.Fprintf(w, `<p>here</p><p id="answer"></p><iframe src="%[1]s/frame"></iframe><script>
			fetch("%[1]s/data", {mode: "no-cors"}).then(() => "reached", () => "refused").then(t => document.getElementById("answer").textContent = t)</script>`, inside.URL)
	})
	got, err := b.Show(t.Context(), view(t, allowed+"/", scrape.Defaults()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got.Body), "refused") {
		t.Errorf("a page's request to a private address: %s", got.Body)
	}
	if _, err := b.Show(t.Context(), view(t, allowed+"/redirect", scrape.Defaults())); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a redirect to a private address: %v", err)
	}
	inside.mu.Lock()
	defer inside.mu.Unlock()
	if len(inside.seen) > 0 {
		t.Errorf("the private address was asked for %v", inside.seen)
	}
}

// proxied is a browser that goes out through a proxy, behind which every host shows one
// page and speaks only http, and what the proxy was asked for.
func proxied(t *testing.T, path, page string, lookup func(context.Context, string) ([]netip.Addr, error)) (*Browser, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.Host)
		mu.Unlock()
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		if r.Method != http.MethodConnect || !strings.HasSuffix(r.Host, ":80") {
			return
		}
		fmt.Fprint(conn, "HTTP/1.1 200 OK\r\n\r\n")
		conn.Read(make([]byte, 4096))
		fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nConnection: close\r\n\r\n", page)
	}))
	t.Cleanup(proxy.Close)
	via, _ := url.Parse(proxy.URL)
	b := New(Options{Path: path, NoSandbox: os.Getenv("CI") != "", Client: fetch.New(fetch.Options{Version: "1.0", Proxy: via, Guard: &address.Guard{Lookup: lookup}})})
	t.Cleanup(b.Close)
	return b, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
}

// public is where every name leads for a guard that is to take it for a public one.
func public(context.Context, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("93.184.215.14")}, nil
}

func TestABrowserGoesOutThroughTheUsersProxy(t *testing.T) {
	t.Parallel()
	b, _ := proxied(t, installed(t), "<p>by proxy</p>", func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") })
	got, err := b.Show(t.Context(), view(t, "http://unknown.example/", scrape.Defaults()))
	if err != nil || !strings.Contains(string(got.Body), "by proxy") {
		t.Errorf("%v, %v", got, err)
	}
}

// A page that names a proxy goes out through it, whatever the way of the others is.
func TestAPageThatNamesAProxy(t *testing.T) {
	t.Parallel()
	path := installed(t)
	by := func(name string) *url.URL {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			fmt.Fprint(conn, "HTTP/1.1 200 OK\r\n\r\n")
			conn.Read(make([]byte, 4096))
			fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nConnection: close\r\n\r\n<p>by ", name)
		}))
		t.Cleanup(s.Close)
		u, _ := url.Parse(s.URL)
		return u
	}
	shut := by("nobody")
	shut.Host = "127.0.0.1:1"
	all := fetch.New(fetch.Options{Version: "1.0", Proxy: by("all"), Guard: &address.Guard{Lookup: public}, Spacing: time.Millisecond,
		Proxies: fetch.Proxies{"berlin": by("berlin"), "shut": shut}})
	b := New(Options{Path: path, NoSandbox: os.Getenv("CI") != "", Client: all})
	t.Cleanup(b.Close)
	for proxy, want := range map[string]string{"": "by all", "berlin": "by berlin", "shut": "network: the proxy shut does not answer"} {
		v := view(t, "http://example.net/", scrape.Defaults())
		answers := 0
		v.Answers = func() { answers++ }
		if proxy != "" {
			var err error
			if v.Client, err = all.By(proxy, ""); err != nil {
				t.Fatal(err)
			}
		}
		got, err := b.Show(t.Context(), v)
		if (answers == 1) != (err == nil) {
			t.Errorf("%q: the site was said to answer %d times", proxy, answers)
		}
		if err == nil && !strings.Contains(string(got.Body), want) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, %v; want %q", proxy, got, err, want)
		}
	}
}

// A host that is kept out of a page is asked by nothing in it: no script, frame, worker or
// WebSocket.
func TestAHostThatIsKeptOut(t *testing.T) {
	t.Parallel()
	b, asked := proxied(t, installed(t), `<p>Pro costs $20.</p><script src="http://ads.example/a.js"></script><iframe src="http://eu.ads.example/"></iframe>
		<script>
			new WebSocket("ws://live.ads.example/");
			new Worker(URL.createObjectURL(new Blob(["fetch('http://count.ads.example/')"])));
			fetch("http://www.google-analytics.com/collect").catch(() => {});
		</script>`, public)
	o := scrape.Defaults()
	o.Block = []string{"ads.example", "trackers"}
	got, err := b.Show(t.Context(), view(t, "http://example.net/", o))
	if err != nil || !strings.Contains(string(got.Body), "Pro costs $20.") {
		t.Fatalf("%v, %v", got, err)
	}
	if hosts := asked(); len(hosts) == 0 || slices.ContainsFunc(hosts, func(h string) bool { return h != "CONNECT example.net:80" }) {
		t.Errorf("asked for %v", hosts)
	}
	for _, host := range []string{"ads.example", "eu.ads.example", "live.ads.example", "www.google-analytics.com"} {
		if !slices.Contains(got.Blocked, host) {
			t.Errorf("%s is not among those kept out, %v", host, got.Blocked)
		}
	}
	o.Block = nil
	if _, err := b.Show(t.Context(), view(t, "http://example.net/", o)); err != nil || !slices.Contains(asked(), "CONNECT ads.example:80") {
		t.Errorf("without the option, asked for %v, %v", asked(), err)
	}
}

// An address is read as it was given. Chrome would rather have public sites speak https,
// which it asks for first, and warns of those that do not in place of their page.
func TestASiteThatOnlySpeaksHTTP(t *testing.T) {
	t.Parallel()
	b, asked := proxied(t, installed(t), "<p>by proxy</p>", public)
	got, err := b.Show(t.Context(), view(t, "http://example.net/", scrape.Defaults()))
	if err != nil || !strings.Contains(string(got.Body), "by proxy") || got.URL != "http://example.net/" {
		t.Errorf("%v, %v", got, err)
	}
	if hosts := asked(); slices.ContainsFunc(hosts, func(h string) bool { return h != "CONNECT example.net:80" }) {
		t.Errorf("asked for %v", hosts)
	}
}

func TestWhyABrowserDidNotStart(t *testing.T) {
	for text, want := range map[string]string{
		"chrome failed to start:\n[1:1:ERROR:zygote_host_impl_linux.cc:130] No usable sandbox! If this is a Debian system\n": "browser: the browser may not set up its sandbox on this machine: https://github.com/gotry-io/webb/blob/main/docs/install.md#the-sandbox says what to do",
		"chrome failed to start:\nlibnss3.so: cannot open shared object file\nmore\n":                                        "browser: the browser did not start: chrome failed to start: libnss3.so: cannot open shared object file",
		"exec: no such file": "browser: the browser did not start: exec: no such file",
	} {
		if got := notStarted(t.Context(), errors.New(text)).Error(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
