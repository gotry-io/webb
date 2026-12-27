package browser

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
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
)

// A world is a server that answers for every host there is, as the proxy of the browser.
type world struct {
	*httptest.Server
	mu   sync.Mutex
	seen map[string]string // the cookies each host and path was sent last
}

func newWorld(t *testing.T, answer http.HandlerFunc) (*world, *Browser) {
	t.Helper()
	path := Find()
	if path == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	w := &world{seen: map[string]string{}}
	w.Server = httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			w.connect(out)
			return
		}
		w.mu.Lock()
		w.seen[r.Host+r.URL.Path] = r.Header.Get("Cookie")
		w.mu.Unlock()
		out.Header().Set("Content-Type", "text/html; charset=utf-8")
		answer(out, r)
	}))
	t.Cleanup(w.Close)
	via, err := url.Parse(w.URL)
	if err != nil {
		t.Fatal(err)
	}
	here := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	b := New(Options{Path: path, NoSandbox: os.Getenv("CI") != "", Client: fetch.New(fetch.Options{Version: "1.0", Guard: &address.Guard{Private: true, Lookup: here}, Proxy: via, Spacing: time.Millisecond})})
	t.Cleanup(b.Close)
	return w, b
}

// connect leads each connection to the server itself.
func (w *world) connect(out http.ResponseWriter) {
	in, _, err := http.NewResponseController(out).Hijack()
	if err != nil {
		return
	}
	defer in.Close()
	back, err := net.Dial("tcp", w.Listener.Addr().String())
	if err != nil {
		return
	}
	defer back.Close()
	io.WriteString(in, "HTTP/1.1 200 OK\r\n\r\n")
	go func() {
		io.Copy(back, in)
		back.Close()
	}()
	io.Copy(in, back)
}

// sent are the cookies a host and path was sent, in order, and whether it was asked at all.
func (w *world) sent(at string) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	cookies, asked := w.seen[at]
	return ordered(cookies), asked
}

func ordered(cookies string) string {
	parts := strings.Split(cookies, "; ")
	slices.Sort(parts)
	return strings.Join(parts, "; ")
}

func visit(t *testing.T, hosts string) *session.Visit {
	t.Helper()
	s, err := session.Read([]byte(`{"hosts": [`+hosts+`],
		"cookies": [
			{"name": "sid", "value": "s1", "domain": ".example.test", "path": "/", "expires": -1, "httpOnly": true, "secure": false, "sameSite": "Lax"},
			{"name": "old", "value": "1", "domain": ".example.test", "path": "/", "expires": 4000000000, "httpOnly": false, "secure": false},
			{"name": "own", "value": "1", "domain": "app.example.test", "path": "/", "expires": -1, "httpOnly": false, "secure": false},
			{"name": "__Host-no", "value": "1", "domain": ".example.test", "path": "/", "expires": -1, "httpOnly": false, "secure": false}
		],
		"origins": [{"origin": "http://app.example.test", "localStorage": [{"name": "token", "value": "t1"}, {"name": "done", "value": "1"}]}]
	}`), clock.System{}.Now())
	if err != nil {
		t.Fatal(err)
	}
	return s.Visit("work", 0, clock.System{})
}

func shows(t *testing.T, b *Browser, at string, v *session.Visit, set func(*scrape.Options)) (*scrape.Rendering, error) {
	t.Helper()
	o := scrape.Defaults()
	if set != nil {
		set(&o)
	}
	of := view(t, at, o)
	of.Session = v
	ctx, cancel := context.WithTimeout(t.Context(), o.Timeout)
	defer cancel()
	return b.Show(ctx, of)
}

func TestASessionInTheBrowser(t *testing.T) {
	t.Parallel()
	w, b := newWorld(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "app.example.test/reports":
			w.Header().Add("Set-Cookie", "sid=s2; Domain=example.test; Path=/; HttpOnly")
			w.Header().Add("Set-Cookie", "old=; Domain=example.test; Path=/; Max-Age=0")
			fmt.Fprint(w, `<h1></h1><script>
				document.querySelector("h1").textContent = "Hello " + localStorage.getItem("token");
				localStorage.setItem("token", "t2"); localStorage.removeItem("done");
				document.cookie = "script=1";
				const no = () => {};
				fetch("http://api.example.test/me", {credentials: "include"}).then(r => r.text())
					.then(t => { document.body.append(" api: " + t); return fetch("/data") }).catch(e => document.body.append(" api failed: " + e));
				document.head.append(Object.assign(document.createElement("script"), {src: "http://static.example.test/app.js"}));
				fetch("http://api.example.test/data", {mode: "no-cors", credentials: "include"}).catch(no);
				fetch("http://app.example.test:8080/data", {mode: "no-cors", credentials: "include"}).catch(no);
				fetch("http://cdn.other.test/data", {mode: "no-cors", credentials: "include"}).catch(no);
				new WebSocket("ws://live.example.test/data"); new WebSocket("ws://app.example.test/live");
			</script>`)
		case "api.example.test/me":
			if r.Header.Get("Cookie") == "" { // it would have a stranger be one everywhere
				w.Header().Add("Set-Cookie", "sid=anybody; Domain=example.test; Path=/; HttpOnly")
			}
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			fmt.Fprint(w, "you are ", cmp.Or(r.Header.Get("Cookie"), "nobody"))
		case "static.example.test/app.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `document.body.append(" static ran")`)
		case "app.example.test/closed":
			fmt.Fprint(w, `<p>Text</p><script>navigator.sendBeacon("http://count.example.test/closed", "x"); fetch("http://api.example.test/closed").catch(() => {})</script>`)
		case "api.example.test/closed", "count.example.test/closed":
			w.WriteHeader(http.StatusUnauthorized)
		case "app.example.test/around":
			fmt.Fprint(w, `<p></p><script>addEventListener("message", e => document.querySelector("p").textContent = e.data)</script>
				<iframe src="http://pages.example.test/theirs"></iframe>`)
		case "pages.example.test/theirs":
			fmt.Fprint(w, `<script>
				let seen;
				try { seen = document.cookie; document.cookie = "sid=theirs; Domain=example.test"; document.cookie = "planted=1; Domain=example.test" } catch { seen = "nothing" }
				parent.postMessage("They see " + seen, "*");
			</script>`)
		case "app.example.test/away":
			http.Redirect(w, r, "http://login.example.test/", http.StatusFound)
		case "app.example.test/far":
			http.Redirect(w, r, "http://login.other.test/", http.StatusFound)
		case "app.example.test/slow":
			w.Header().Add("Set-Cookie", "sid=s3; Domain=example.test; Path=/; HttpOnly")
			fmt.Fprint(w, `<p>Text<script>localStorage.setItem("token", "t3")</script>`)
		case "app.example.test/stored":
			fmt.Fprint(w, `<p><script>document.querySelector("p").textContent = "Hello " + localStorage.getItem("token")</script>`)
		default:
			fmt.Fprint(w, "<p>Text")
		}
	})
	const app = `"http://app.example.test"`
	home, _ := url.Parse("http://app.example.test/")

	t.Run("goes to its host only, and is renewed", func(t *testing.T) {
		v := visit(t, app)
		got, err := shows(t, b, "http://app.example.test/reports", v, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got.Body), "Hello t1") {
			t.Errorf("the page did not find its local storage: %s", got.Body)
		}
		// What is at the domain's other hosts is there, as for a stranger.
		if body := string(got.Body); !strings.Contains(body, "api: you are nobody") || !strings.Contains(body, "static ran") {
			t.Errorf("the other hosts did not answer: %s", body)
		}
		if _, asked := w.sent("app.example.test/"); asked {
			t.Error("the site was asked for the page that local storage was set on")
		}
		for at, want := range map[string]string{
			"app.example.test/reports": "old=1; own=1; sid=s1",
			"app.example.test/data":    "own=1; script=1; sid=s2",
			"app.example.test/live":    "own=1; script=1; sid=s2",
			"cdn.other.test/data":      "",
			"api.example.test/me":      "", "api.example.test/data": "", "static.example.test/app.js": "", "app.example.test:8080/data": "",
		} {
			if cookies, asked := w.sent(at); !asked || cookies != want {
				t.Errorf("%s was asked: %t, and sent %q, want %q", at, asked, cookies, want)
			}
		}
		if cookies, asked := w.sent("live.example.test/data"); asked {
			t.Errorf("a WebSocket sent %q", cookies)
		}
		slices.Sort(got.Unnamed)
		if want := []string{"http://api.example.test", "http://app.example.test:8080", "http://live.example.test"}; !slices.Equal(got.Unnamed, want) {
			t.Errorf("the page was a stranger to %q, want %q", got.Unnamed, want)
		}
		if now := ordered(v.Cookie(home)); now != "__Host-no=1; own=1; script=1; sid=s2" {
			t.Errorf("the session sends %q now", now)
		}
		if s := v.Stored("http://app.example.test"); len(s) != 1 || s["token"] != "t2" {
			t.Errorf("the session stores %v now", s)
		}
	})

	t.Run("goes to each host it names", func(t *testing.T) {
		got, err := shows(t, b, "http://app.example.test/reports", visit(t, app+`, "http://api.example.test"`), nil)
		if err != nil {
			t.Fatal(err)
		}
		if cookies, _ := w.sent("api.example.test/data"); cookies != "sid=s2" {
			t.Errorf("sent %q", cookies)
		}
		if !strings.Contains(string(got.Body), "api: you are sid=s2") || slices.Contains(got.Unnamed, "http://api.example.test") {
			t.Errorf("a stranger to %q: %s", got.Unnamed, got.Body)
		}
	})

	// The other host may be run by somebody else, and a script reads the cookies of its domain.
	t.Run("is not to be seen by the frame of another host", func(t *testing.T) {
		v := visit(t, app)
		got, err := shows(t, b, "http://app.example.test/around", v, func(o *scrape.Options) { o.WaitFor = "p:not(:empty)" })
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got.Body), "They see nothing") {
			t.Errorf("the page: %s", got.Body)
		}
		if now := ordered(v.Cookie(home)); now != "__Host-no=1; old=1; own=1; sid=s1" {
			t.Errorf("the session sends %q now", now)
		}
	})

	t.Run("a host that wants to know who asks", func(t *testing.T) {
		got, err := shows(t, b, "http://app.example.test/closed", visit(t, app), nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"http://api.example.test"}; !slices.Equal(got.Denied, want) {
			t.Errorf("denied by %q, want %q", got.Denied, want)
		}
	})

	t.Run("a page that leads to another host", func(t *testing.T) {
		_, err := shows(t, b, "http://app.example.test/away", visit(t, app), nil)
		if !failure.Is(err, failure.Session) || !strings.Contains(err.Error(), "led to http://login.example.test, ") {
			t.Errorf("one of its domain: %v", err)
		}
		if _, asked := w.sent("login.example.test/"); asked {
			t.Error("it was asked")
		}
		got, err := shows(t, b, "http://app.example.test/far", visit(t, app), nil)
		if err != nil || got.URL != "http://login.other.test/" {
			t.Errorf("one of another: %+v, %v", got, err)
		}
		if cookies, asked := w.sent("login.other.test/"); !asked || cookies != "" {
			t.Errorf("it was asked: %t, and sent %q", asked, cookies)
		}
	})

	t.Run("a page that takes too long has renewed it", func(t *testing.T) {
		v := visit(t, app)
		_, err := shows(t, b, "http://app.example.test/slow", v, func(o *scrape.Options) { o.Timeout, o.WaitFor = 4*time.Second, ".never" })
		if !failure.Is(err, failure.Timeout) {
			t.Errorf("the failure is %v", err)
		}
		if now := v.Cookie(home); !strings.Contains(now, "sid=s3") {
			t.Errorf("the session sends %q now", now)
		}
		if s := v.Stored("http://app.example.test"); s["token"] != "t3" {
			t.Errorf("the session stores %v now", s)
		}
	})

	t.Run("local storage alone, of several hosts", func(t *testing.T) {
		s, err := session.Read([]byte(`{"hosts": ["http://api.example.test", `+app+`, "http://example.test"], "origins": [
			{"origin": "http://api.example.test", "localStorage": [{"name": "token", "value": "t4"}]},
			{"origin": "http://app.example.test", "localStorage": [{"name": "token", "value": "t5"}]},
			{"origin": "http://example.test", "localStorage": [{"name": "token", "value": "t6"}]}]}`), clock.System{}.Now())
		if err != nil {
			t.Fatal(err)
		}
		got, err := shows(t, b, "http://app.example.test/stored", s.Visit("work", 0, clock.System{}), nil)
		if err != nil || !strings.Contains(string(got.Body), "Hello t5") {
			t.Errorf("%+v, %v", got, err)
		}
	})

	t.Run("and none is there without it", func(t *testing.T) {
		if _, err := shows(t, b, "http://app.example.test/data", nil, nil); err != nil {
			t.Fatal(err)
		}
		if cookies, _ := w.sent("app.example.test/data"); cookies != "" {
			t.Errorf("sent %q", cookies)
		}
	})
}
