package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

var start = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// client reaches this machine, where the tests' servers are, on a clock of its own.
func client() (*Client, *clock.Fake) {
	c := clock.NewFake(start)
	return New(Options{Version: "1.0", Guard: &address.Guard{Private: true}, Clock: c}), c
}

// nobody is a resolver that knows no name, as this machine's own may not know those that a
// proxy does.
func nobody(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }

func at(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := address.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func TestGetSaysWhoAsks(t *testing.T) {
	var got http.Header
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<p>hello")
	})
	c, _ := client()
	resp, err := c.Get(t.Context(), Request{URL: at(t, s.URL+"/a#part"), Languages: []string{"de-DE", "de"}, Header: http.Header{"X-Mine": {"1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "<p>hello" || resp.URL != s.URL+"/a" || resp.Status != 200 || resp.Type != "text/html" || !resp.At.Equal(start) {
		t.Errorf("got %+v", resp)
	}
	if want := "Mozilla/5.0 (compatible; webb/1.0; +https://github.com/gotry-io/webb)"; got.Get("User-Agent") != want {
		t.Errorf("sent as %q, want %q", got.Get("User-Agent"), want)
	}
	if got.Get("Accept-Language") != "de-DE,de;q=0.9" || got.Get("X-Mine") != "1" {
		t.Errorf("sent %v", got)
	}
}

func TestStatusesAreFailures(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var status int
		fmt.Sscanf(r.URL.Path, "/%d", &status)
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(status)
		fmt.Fprint(w, "<h1>Something about this page</h1>")
	})
	for status, want := range map[int]failure.Code{
		401: failure.Refused, 403: failure.Refused, 451: failure.Refused, 404: failure.NotFound, 410: failure.NotFound,
		400: failure.HTTPError, 500: failure.HTTPError, 503: failure.HTTPError, 429: failure.RateLimited,
	} {
		c, _ := client()
		resp, err := c.Get(t.Context(), Request{URL: at(t, fmt.Sprintf("%s/%d", s.URL, status))})
		if !failure.Is(err, want) || failure.Of(err).Status != status {
			t.Errorf("status %d: %v, want %s", status, err, want)
		}
		if resp == nil || len(resp.Body) == 0 {
			t.Errorf("status %d came without what was served", status)
		}
	}
}

func TestChallengesAreNotPages(t *testing.T) {
	page, kind, status := "", "text/html; charset=utf-8", http.StatusOK
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", kind)
		w.WriteHeader(status)
		fmt.Fprint(w, page)
	})
	c, _ := client()
	page = "<html><head><title>Just a moment...</title></head></html>"
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.Challenge) || !strings.Contains(err.Error(), "Cloudflare") {
		t.Errorf("a challenge page with status 200: %v", err)
	}
	page = `<script>window['ppConfig'] = {productName: 'RecaptchaChallengePageUi'}</script>Checking your browser`
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.Challenge) || !strings.Contains(err.Error(), "reCAPTCHA") {
		t.Errorf("a challenge page of Google's: %v", err)
	}
	page = `<p>Unfortunately, bots use DuckDuckGo too.</p><form id="challenge-form" action="//duckduckgo.com/anomaly.js?sv=html" method="POST">`
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.Challenge) || !strings.Contains(err.Error(), "DuckDuckGo") {
		t.Errorf("a challenge page of a search engine's: %v", err)
	}
	status = http.StatusTooManyRequests // as some protection services answer with
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.Challenge) {
		t.Errorf("a challenge page with status 429: %v", err)
	}
	status = http.StatusOK
	page = "<html><p>Just a moment... was all the page said.</html>"
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); err != nil {
		t.Errorf("an article about challenges: %v", err)
	}
	page, kind = "<title>Just a moment...</title>", "text/plain"
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); err != nil {
		t.Errorf("a text that quotes a challenge: %v", err)
	}
}

func TestRedirects(t *testing.T) {
	var secret atomic.Value
	secret.Store("")
	other := serve(t, func(w http.ResponseWriter, r *http.Request) {
		secret.Store(r.Header.Get("Authorization"))
		fmt.Fprint(w, "elsewhere")
	})
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/set":
			http.SetCookie(w, &http.Cookie{Name: "seen", Value: "1", Path: "/"})
			http.Redirect(w, r, "/check", http.StatusFound)
		case "/check":
			if _, err := r.Cookie("seen"); err != nil {
				http.Redirect(w, r, "/set", http.StatusFound)
				return
			}
			fmt.Fprint(w, "welcome "+r.Header.Get("Authorization"))
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/away":
			http.Redirect(w, r, elsewhere+"/", http.StatusMovedPermanently)
		case "/file":
			w.Header().Set("Location", "file:///etc/passwd")
			w.WriteHeader(http.StatusFound)
		case "/steers":
			w.Header().Set("Location", "/check\u009b?to=\u009b2J&said='ü'")
			w.WriteHeader(http.StatusFound)
		}
	})
	c, _ := client()
	header := http.Header{"Authorization": {"Bearer mine"}}
	resp, err := c.Get(t.Context(), Request{URL: at(t, s.URL+"/check"), Header: header})
	if err != nil || string(resp.Body) != "welcome Bearer mine" || resp.URL != s.URL+"/check" {
		t.Errorf("a page that wants its cookie back: %v, %v", resp, err)
	}
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL+"/loop")}); !failure.Is(err, failure.HTTPError) {
		t.Errorf("a loop: %v", err)
	}
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL+"/file")}); !failure.Is(err, failure.HTTPError) {
		t.Errorf("a redirect to a file: %v", err)
	}
	resp, err = c.Get(t.Context(), Request{URL: at(t, s.URL+"/steers")})
	if err != nil || resp.URL != s.URL+"/check%C2%9B?to=%C2%9B2J&said=%27%C3%BC%27" {
		t.Errorf("a redirect that would steer a terminal: %v, %v", resp, err)
	}
	resp, err = c.Get(t.Context(), Request{URL: at(t, s.URL+"/away"), Header: header})
	if err != nil || resp.URL != elsewhere+"/" {
		t.Errorf("a redirect to another host: %v, %v", resp, err)
	}
	if got := secret.Load(); got != "" {
		t.Errorf("the user's header went on to another host: %q", got)
	}
}

// What is sent with POST goes to the scheme and host it was for, and on from there as a
// browser would have it, but for a page that has moved.
func TestAPageAskedForWithPost(t *testing.T) {
	saw := func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %q %s", r.Method, r.URL.Path, body, r.Header.Get("Content-Type"))
	}
	var elsewhere atomic.Int32
	other := serve(t, func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		saw(w, r)
	})
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("to"); to != "" {
			status, _ := strconv.Atoi(r.URL.Path[1:])
			http.Redirect(w, r, strings.Replace(to, "OTHER", other.URL, 1), status)
			return
		}
		saw(w, r)
	})
	c, _ := client()
	send := func(path string) (string, error) {
		resp, err := c.Get(t.Context(), Request{URL: at(t, s.URL+path), Method: http.MethodPost, Body: "q=lamp", Header: http.Header{"Content-Type": {"text/mine"}}})
		if err != nil {
			return "", err
		}
		return string(resp.Body), nil
	}
	const again, instead = `POST /a "q=lamp" text/mine`, `GET /a "" `
	for path, want := range map[string]string{
		"/a": again, "/301?to=/a": again, "/302?to=/a": instead, "/303?to=/a": instead, "/307?to=/a": again, "/308?to=/a": again,
		"/303?to=OTHER/a": instead, "/302?to=OTHER/a": instead,
	} {
		if got, err := send(path); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", path, got, err, want)
		}
	}
	elsewhere.Store(0)
	for _, path := range []string{"/301?to=OTHER/a", "/307?to=OTHER/a", "/308?to=OTHER/a"} {
		if _, err := send(path); !failure.Is(err, failure.HTTPError) || !strings.Contains(err.Error(), other.URL+"/a") || elsewhere.Load() != 0 {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// A 302 that changes only the scheme or the host is the page's right address, and not that
// of the answer.
func TestWhereAPostGoesOn(t *testing.T) {
	for _, test := range []struct {
		status   int
		from, to string
		again    bool
	}{
		{302, "http://example.com/search?a=1", "https://example.com/search?a=1", true},
		{302, "https://example.com/search", "https://www.example.com/search", true},
		{302, "https://example.com/search", "https://example.com/search", false},
		{302, "https://example.com/search", "https://example.com/search?id=7", false},
		{303, "http://example.com/search", "https://example.com/search", false},
		{301, "https://example.com/search", "https://example.com/search/", true},
	} {
		if got := moved(at(t, test.from), at(t, test.to), test.status); got != test.again {
			t.Errorf("%+v: %v", test, got)
		}
	}
}

func TestARedirectDoesNotReachAPrivateAddress(t *testing.T) {
	inside := serve(t, func(w http.ResponseWriter, r *http.Request) { t.Error("the private address was asked") })
	front := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, inside.URL, http.StatusFound) })
	u := at(t, front.URL)
	name := "localhost"
	c := New(Options{Guard: &address.Guard{Hosts: []string{name}}, Clock: clock.NewFake(start)})
	u.Host = name + ":" + u.Port()
	if _, err := c.Get(t.Context(), Request{URL: u}); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("%v, want address_not_allowed", err)
	}
}

func TestSpacing(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
	c, now := client()
	for range 3 {
		if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := now.Now().Sub(start); got != 2*DefaultSpacing {
		t.Errorf("3 requests took %v, want %v", got, 2*DefaultSpacing)
	}
}

func TestRetryAfterIsKept(t *testing.T) {
	var asked atomic.Int32
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	c, now := client()
	_, err := c.Get(t.Context(), Request{URL: at(t, s.URL)})
	if f := failure.Of(err); f == nil || f.Code != failure.RateLimited || !f.RetryAt.Equal(start.Add(30*time.Second)) {
		t.Fatalf("%v, want rate_limited until 12:00:30", err)
	}
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); err != nil {
		t.Fatal(err)
	}
	if now.Now().Before(start.Add(30 * time.Second)) {
		t.Errorf("the host was asked again at %v", now.Now())
	}
}

// Whoever sends a request need not think of a host that never comes to an end.
func TestEveryRequestEnds(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/later":
			w.Header().Set("Retry-After", "604800")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		case "/redirects":
			time.Sleep(30 * time.Millisecond)
			http.Redirect(w, r, "/redirects", http.StatusFound)
			return
		}
		for r.Context().Err() == nil {
			fmt.Fprintln(w, "# a line now and then")
			w.(http.Flusher).Flush()
			time.Sleep(10 * time.Millisecond)
		}
	})
	c := New(Options{Guard: &address.Guard{Private: true}, Spacing: time.Millisecond})
	c.most = 100 * time.Millisecond
	ends := func(what string, code failure.Code, ask func(ctx context.Context) error) {
		t.Helper()
		ended := make(chan error, 1)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { ended <- ask(ctx) }()
		select {
		case err := <-ended:
			if !failure.Is(err, code) {
				t.Errorf("%s: %v, want %s", what, err, code)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s does not end", what)
		}
	}
	get := func(path string) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := c.Get(ctx, Request{URL: at(t, s.URL+path)})
			return err
		}
	}
	ends("a body without an end", failure.Timeout, get("/robots.txt"))
	ends("one redirect after the other", failure.Timeout, get("/redirects"))
	ends("a host that asks for a week", failure.RateLimited, get("/later"))
	ends("a page of a host that asked for a week", failure.RateLimited, get("/robots.txt"))
	ends("something sent to it", failure.RateLimited, func(ctx context.Context) error {
		_, err := c.Post(ctx, Post{URL: at(t, s.URL)})
		return err
	})
	ends("a connection to it", failure.RateLimited, func(ctx context.Context) error {
		_, err := c.Dial(ctx, strings.TrimPrefix(s.URL, "http://"))
		return err
	})
	ends("a turn for the browser", failure.RateLimited, func(ctx context.Context) error { return c.Wait(ctx, "127.0.0.1") })
}

func TestHowLongAHostIsLeftAlone(t *testing.T) {
	for after, want := range map[string]time.Duration{
		"": 0, "0": 0, "-5": 0, "soon": 0, "120": 2 * time.Minute, "99999999": 7 * 24 * time.Hour,
		start.Add(time.Hour).Format(http.TimeFormat): time.Hour, start.Add(-time.Hour).Format(http.TimeFormat): 0,
		"Fri, 31 Dec 9999 23:59:59 GMT": 7 * 24 * time.Hour,
	} {
		ts := &turns{clock: clock.NewFake(start), hosts: map[string]*turn{}}
		f := failure.Of(ts.hold("example.com", &Response{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {after}}}))
		if f == nil || f.Code != failure.RateLimited || (want == 0) != f.RetryAt.IsZero() || want > 0 && !f.RetryAt.Equal(start.Add(want)) {
			t.Errorf("%q: %+v, want a pause of %v", after, f, want)
		}
	}
}

func TestAWaitThatOutlastsTheRequestEndsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts := &turns{clock: clock.System{}, spacing: time.Second, hosts: map[string]*turn{}}
		ts.of("example.com").held = time.Now().Add(time.Hour)
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		before := time.Now()
		if err := ts.wait(ctx, "example.com"); !failure.Is(err, failure.RateLimited) {
			t.Errorf("a held host: %v", err)
		}
		ts.of("busy.example").next = time.Now().Add(time.Hour)
		if err := ts.wait(ctx, "busy.example"); !failure.Is(err, failure.Busy) {
			t.Errorf("a busy host: %v", err)
		}
		if time.Since(before) != 0 {
			t.Errorf("waited %v for nothing", time.Since(before))
		}

		// The next turn after a single request is no crowd: whoever has less time than that
		// is told so when it is over, and can see that it is. Who has asked before took longer
		// than allowed, and who never got to it found webb busy.
		for _, c := range []struct {
			before string
			want   failure.Code
		}{{"", failure.Busy}, {"example.org", failure.Timeout}} {
			w := NewWaited(ts.clock)
			brief, end := context.WithTimeout(w.In(t.Context()), ts.spacing/2)
			defer end()
			if c.before != "" {
				if err := ts.wait(brief, c.before); err != nil {
					t.Fatal(err)
				}
			}
			ts.of("example.net").next = time.Now().Add(ts.spacing)
			err := ts.wait(brief, "example.net")
			if !failure.Is(err, c.want) || !strings.Contains(err.Error(), "the time was over before it was the turn to ask example.net") || brief.Err() == nil {
				t.Errorf("a turn that comes too late, after %q was asked: %v, want %s, and the context says %v", c.before, err, c.want, brief.Err())
			}
			if w.Time() != ts.spacing/2 {
				t.Errorf("it waited %v, want %v", w.Time(), ts.spacing/2)
			}
		}
	})
}

// A page can stand in two lines at once, for a request and for Chromium, and waits no longer
// for that.
func TestHowLongAPageWaited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := NewWaited(clock.System{})
		first := w.Stands()
		time.Sleep(time.Second)
		second := w.Stands()
		time.Sleep(time.Second)
		first()
		time.Sleep(time.Second)
		if w.Time() != 3*time.Second {
			t.Errorf("while it waits: %v, want 3s", w.Time())
		}
		second()
		time.Sleep(time.Minute)
		w.Stands()()
		if w.Time() != 3*time.Second {
			t.Errorf("afterwards: %v, want 3s", w.Time())
		}
	})
}

// Whoever gives up leaves the line: those behind move up, and a line that is given up as a
// whole, as that of a crawl that was cancelled, holds nobody up.
func TestATurnThatIsGivenUpIsTheNextOnes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts := &turns{clock: clock.System{}, spacing: time.Second, hosts: map[string]*turn{}}
		began := time.Now()
		took := make(chan time.Duration, 1)
		ask := func(ctx context.Context) {
			if err := ts.wait(ctx, "example.com"); err != nil {
				t.Error(err)
			}
			took <- time.Since(began)
		}
		ask(t.Context())
		if at := <-took; at != 0 {
			t.Errorf("the first has its turn after %v", at)
		}

		many, giveUp := context.WithCancel(t.Context())
		var gone sync.WaitGroup
		for range 400 {
			gone.Go(func() {
				if err := ts.wait(many, "example.com"); err != nil && !errors.Is(err, context.Canceled) {
					t.Error(err)
				}
			})
		}
		synctest.Wait()
		go ask(t.Context())
		time.Sleep(2500 * time.Millisecond)
		giveUp()
		gone.Wait()
		if at := time.Since(began); at != 2500*time.Millisecond {
			t.Errorf("they were gone after %v", at)
		}
		if at := <-took; at != 3*time.Second {
			t.Errorf("the one behind them has its turn after %v, want 3s", at)
		}
		for range 400 { // whose request is over takes no turn either
			if err := ts.wait(many, "example.com"); !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}
		ask(t.Context())
		if at := <-took; at != 4*time.Second {
			t.Errorf("the next has its turn after %v, want 4s", at)
		}
	})
}

// A host that asks to be left alone is, by those too that waited for their turn by then.
func TestAHoldIsForThoseWhoWaitToo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts := &turns{clock: clock.System{}, spacing: time.Second, hosts: map[string]*turn{}}
		began := time.Now()
		if err := ts.wait(t.Context(), "example.com"); err != nil {
			t.Fatal(err)
		}
		type end struct {
			after time.Duration
			err   error
		}
		ends := make([]chan end, 4)
		for i, most := range []time.Duration{10 * time.Second, 10 * time.Second, time.Hour, time.Hour} {
			ends[i] = make(chan end, 1)
			go func() {
				ctx, cancel := context.WithTimeout(t.Context(), most)
				defer cancel()
				err := ts.wait(ctx, "example.com")
				ends[i] <- end{time.Since(began), err}
			}()
			synctest.Wait()
		}
		ts.hold("example.com", &Response{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"60"}}})
		for i, want := range []end{{time.Second, heldUntil("example.com", began.Add(time.Minute))}, {0, heldUntil("example.com", began.Add(time.Minute))}, {time.Minute, nil}, {time.Minute + time.Second, nil}} {
			if e := <-ends[i]; e.after != want.after || fmt.Sprint(e.err) != fmt.Sprint(want.err) {
				t.Errorf("the one at %d: %v after %v, want %v after %v", i, e.err, e.after, want.err, want.after)
			}
		}
	})
}

func TestAConnectionThatFailsIsTriedOnceMore(t *testing.T) {
	var asked atomic.Int32
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			panic(http.ErrAbortHandler)
		}
		fmt.Fprint(w, "ok")
	})
	c, _ := client()
	if resp, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); err != nil || string(resp.Body) != "ok" {
		t.Errorf("%v, %v", resp, err)
	}
	asked.Store(0)
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL), Method: http.MethodPost, Body: "a"}); !failure.Is(err, failure.Network) || asked.Load() != 1 {
		t.Errorf("a POST was sent %d times: %v", asked.Load(), err)
	}
	s.Close()
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.Network) {
		t.Errorf("a host that is down: %v", err)
	}
}

func TestAPageCutShortIsAFailure(t *testing.T) {
	var asked atomic.Int32
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Length", "100")
		fmt.Fprint(w, "half")
	})
	c, _ := client()
	if resp, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.Network) || resp != nil || asked.Load() != 1 {
		t.Errorf("%v, %v after %d requests; want a network failure after one", resp, err, asked.Load())
	}
}

// Who wants to know hears each part of an answer as it comes.
func TestAnAnswerIsHeardWhileItArrives(t *testing.T) {
	heard := make(chan string, 10)
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>One</h1>")
		w.(http.Flusher).Flush()
		if got := <-heard; got != "200 text/html <h1>One</h1>" {
			t.Errorf("heard %q", got)
		}
		fmt.Fprint(w, "<h1>Two</h1>")
	})
	c, _ := client()
	got, err := c.Get(t.Context(), Request{URL: at(t, s.URL), Arrives: func(r *Response, part []byte) {
		heard <- fmt.Sprintf("%d %s %s", r.Status, r.Type, part)
	}})
	if err != nil || string(got.Body) != "<h1>One</h1><h1>Two</h1>" || <-heard != "200 text/html <h1>Two</h1>" {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestLimits(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		chunk := make([]byte, 1<<20)
		for range MaxBody>>20 + 1 {
			w.Write(chunk)
		}
	})
	c, _ := client()
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.TooLarge) {
		t.Errorf("a body over the limit: %v", err)
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(50*time.Millisecond))
	defer cancel()
	c = New(Options{Guard: &address.Guard{Private: true}})
	if _, err := c.Get(ctx, Request{URL: at(t, s.URL+"/slow")}); !failure.Is(err, failure.Timeout) {
		t.Errorf("a page that takes too long: %v", err)
	}
}

func TestCertificates(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	s.Config.ErrorLog = nil
	s.StartTLS()
	defer s.Close()
	c, _ := client()
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL)}); !failure.Is(err, failure.Network) || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a certificate nobody signed: %v", err)
	}
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL), Insecure: true}); err != nil {
		t.Errorf("taken as it is: %v", err)
	}
	plain := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
	if _, err := c.Get(t.Context(), Request{URL: at(t, strings.Replace(plain.URL, "http:", "https:", 1))}); !failure.Is(err, failure.Network) || !strings.Contains(err.Error(), "http://") {
		t.Errorf("a server without TLS: %v", err)
	}
}

func TestThroughAProxy(t *testing.T) {
	var asked atomic.Value
	proxy := serve(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.URL.String())
		fmt.Fprint(w, "by proxy")
	})
	p, _ := url.Parse(proxy.URL)
	c := New(Options{Guard: &address.Guard{Lookup: nobody}, Proxy: p, Clock: clock.NewFake(start)})
	resp, err := c.Get(t.Context(), Request{URL: at(t, "http://unknown.example/a")})
	if err != nil || string(resp.Body) != "by proxy" || asked.Load() != "http://unknown.example/a" {
		t.Errorf("%v, %v; the proxy was asked for %v", resp, err, asked.Load())
	}
	if _, err := c.Get(t.Context(), Request{URL: at(t, "http://127.0.0.1:1/")}); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a private address through the proxy: %v", err)
	}
}

func TestTheUsersOwnHosts(t *testing.T) {
	near := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "near") })
	proxy := serve(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "by proxy") })
	p, _ := url.Parse(proxy.URL)
	inside := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil
	}
	c := New(Options{Guard: &address.Guard{Lookup: inside}, Proxy: p, Clock: clock.NewFake(start)})
	for to, want := range map[string]string{
		near.URL:                "near", // a proxy leads out, and not back in
		"http://home.example/a": "by proxy",
	} {
		u := at(t, to)
		if _, err := c.Get(t.Context(), Request{URL: u}); !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("%s for anybody: %v", to, err)
		}
		own := c.Own(u)
		if resp, err := own.Get(t.Context(), Request{URL: u}); err != nil || string(resp.Body) != want {
			t.Errorf("%s: %v, %v", to, resp, err)
		}
		if err := own.Allowed(at(t, "http://10.0.0.2/")); !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("another host by the client for %s: %v", to, err)
		}
	}
}

// A login is a session of one host.
type login struct {
	host    string
	mu      sync.Mutex
	value   string
	answers []string
}

func (l *login) For(u *url.URL) bool { return u.Scheme+"://"+u.Host == l.host }

func (l *login) Cookie(*url.URL) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return "sid=" + l.value
}

func (l *login) Answered(u *url.URL, h http.Header) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.answers = append(l.answers, u.Path)
	if _, value, ok := strings.Cut(h.Get("Set-Cookie"), "="); ok {
		l.value = value
	}
}

func TestASessionGoesToItsHostOnly(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	var s *httptest.Server
	answer := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, strings.Split(r.Host, ":")[0]+r.URL.Path+" "+r.Header.Get("Cookie"))
		mu.Unlock()
		elsewhere := strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
		switch r.URL.Path {
		case "/":
			w.Header().Set("Set-Cookie", "sid=2")
			http.Redirect(w, r, elsewhere+"/other", http.StatusFound)
		case "/other":
			w.Header().Set("Set-Cookie", "sid=anybody")
			http.Redirect(w, r, elsewhere+"/again", http.StatusFound)
		case "/again":
			http.Redirect(w, r, s.URL+"/back", http.StatusFound)
		}
	}
	s = serve(t, answer)
	c, _ := client()
	l := &login{host: s.URL, value: "1"}
	if _, err := c.Get(t.Context(), Request{URL: at(t, s.URL+"/"), Session: l}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"127.0.0.1/ sid=1", "localhost/other ", "localhost/again sid=anybody", "127.0.0.1/back sid=2"}; !slices.Equal(seen, want) {
		t.Errorf("sent %q, want %q", seen, want)
	}
	if want := []string{"/", "/back"}; !slices.Equal(l.answers, want) {
		t.Errorf("the session was told of %q, want %q", l.answers, want)
	}
}
