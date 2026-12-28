package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/session"
)

// Logins are sessions that are held by nobody but the test.
type logins struct {
	mu   sync.Mutex
	held map[string]*session.State
	full bool
}

func (l *logins) OpenSession(_ context.Context, name string) (*session.Visit, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.held[name]
	if s == nil {
		return nil, failure.New(failure.Session, "there is no session %q", name)
	}
	return s.Visit(name, 0, clock.System{}), nil
}

func (l *logins) KeepSession(ctx context.Context, v *session.Visit) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.full {
		return failure.New(failure.InvalidRequest, "the session is too large")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return l.held[v.Name].Change(v.Changes(), time.Now())
}

// sends is what a session sends to an address by now.
func (l *logins) sends(t *testing.T, name, at string) string {
	t.Helper()
	v, err := l.OpenSession(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(at)
	if err != nil {
		t.Fatal(err)
	}
	return v.Cookie(u)
}

func loggedIn(t *testing.T, host, more string) *logins {
	t.Helper()
	u, err := url.Parse(host)
	if err != nil {
		t.Fatal(err)
	}
	s, err := session.Read(fmt.Appendf(nil, `{"hosts": [%q], "cookies": [{"name": "sid", "value": "s1", "domain": %q, "path": "/", "expires": -1}]%s}`, host, u.Hostname(), more), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return &logins{held: map[string]*session.State{"work": s}}
}

// members is a site for who is logged in, which gives a new cookie with each page.
func members(t *testing.T) (s *httptest.Server, elsewhere string) {
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Set-Cookie", "sid=s2; Path=/")
		form := `<h1>Log in</h1><form><input name=user><input type="Password" name=p></form>`
		switch path := r.URL.Path; {
		case path == "/reports":
			fmt.Fprintf(w, "<h1>Reports</h1><p>for %s</p>", r.Header.Get("Cookie"))
		case path == "/401":
			w.WriteHeader(http.StatusUnauthorized)
		case path == "/403":
			w.WriteHeader(http.StatusForbidden)
		case path == "/empty":
		case path == "/old":
			http.Redirect(w, r, "/reports", http.StatusFound)
		case path == "/ended":
			http.Redirect(w, r, "/users/sign_in", http.StatusFound)
		case path == "/ended/2":
			http.Redirect(w, r, "/start", http.StatusFound)
		case path == "/start", path == "/form":
			fmt.Fprint(w, form)
		case path == "/users/sign_in":
			fmt.Fprint(w, "<h1>Your email</h1>")
		case path == "/settings":
			http.Redirect(w, r, "/settings/account", http.StatusFound)
		case path == "/settings/account":
			fmt.Fprint(w, `<h1>Account</h1><input type="password" autocomplete="new-password">`)
		case path == "/away":
			http.Redirect(w, r, "//localhost"+strings.TrimPrefix(r.Host, "127.0.0.1")+"/form", http.StatusFound)
		}
	}))
	t.Cleanup(s.Close)
	return s, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
}

func TestAPageThatLedToALogin(t *testing.T) {
	s, _ := members(t)
	for path, warned := range map[string]bool{"/ended": true, "/users/sign_in": false, "/ended/2": false, "/old": false, "/reports": false} {
		page, err := read(t, nil, s.URL+path, nil)
		if err != nil || page.Text() == "" {
			t.Errorf("%s: %+v, %v", path, page, err)
			continue
		}
		if want := "127.0.0.1 led to its login, so this is probably not the page that was asked for; to read that one, make a session with \"webb session login\" and give it in the option session"; (page.Warnings.String() == want && about(page) == "session") != warned || !warned && page.Warnings.String() != "" {
			t.Errorf("%s: warning %q", path, page.Warnings.String())
		}
	}
}

func TestWhosePageItIs(t *testing.T) {
	s, elsewhere := members(t)
	with := func(name string) func(*Options) { return func(o *Options) { o.Session = name } }
	get := func(at string, set func(*Options)) (*Page, *logins, error) {
		r := reader(nil)
		defer r.Close()
		l := loggedIn(t, s.URL, "")
		r.Sessions = l
		page, err := readWith(t, r, at, set)
		return page, l, err
	}

	page, l, err := get(s.URL+"/reports", with("work"))
	if err != nil || page.Session != "work" || !strings.Contains(page.Text(), "for sid=s1") {
		t.Fatalf("a page of the session's: %+v, %v", page, err)
	}
	if now := l.sends(t, "work", s.URL+"/"); now != "sid=s2" {
		t.Errorf("renewed, it sends %q", now)
	}
	page, _, err = get(s.URL+"/reports", nil)
	if err != nil || page.Session != "" || strings.Contains(page.Text(), "sid") {
		t.Errorf("a page without one: %+v, %v", page, err)
	}
	for _, path := range []string{"/old", "/settings", "/form", "/users/sign_in"} {
		if page, _, err := get(s.URL+path, with("work")); err != nil || page.Session != "work" {
			t.Errorf("%s: %+v, %v", path, page, err)
		}
	}

	for path, says := range map[string]string{
		"/401":     "status 401",
		"/ended":   "led to its login, /users/sign_in,",
		"/ended/2": "led to /start, which asks for a password,",
		"/away":    "led to " + elsewhere + ", which the session is not for",
	} {
		page, l, err := get(s.URL+path, with("work"))
		if page != nil || !failure.Is(err, failure.Session) || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %+v, %v", path, page, err)
		}
		if now := l.sends(t, "work", s.URL+"/"); now != "sid=s1" {
			t.Errorf("%s: what a stranger was given took the login's place: %q", path, now)
		}
	}
	if _, l, err := get(s.URL+"/403", with("work")); !failure.Is(err, failure.Refused) || l.sends(t, "work", s.URL) != "sid=s1" {
		t.Errorf("a page the user may not see: %v, %q", err, l.sends(t, "work", s.URL))
	}
	if _, l, err := get(s.URL+"/empty", with("work")); !failure.Is(err, failure.Empty) || l.sends(t, "work", s.URL) != "sid=s2" {
		t.Errorf("a page that failed for another reason: %v, %q", err, l.sends(t, "work", s.URL))
	}

	// A page that is named is to be the user's, and one that was found can be anybody's.
	if _, _, err := get(elsewhere+"/reports", with("work")); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "is for "+s.URL+", and not for "+elsewhere) {
		t.Errorf("a page of another host: %v", err)
	}
	page, _, err = get(elsewhere+"/reports", func(o *Options) { o.Session, o.Found = "work", true })
	if err != nil || page.Session != "" || strings.Contains(page.Text(), "sid") {
		t.Errorf("a page of another host that was found: %+v, %v", page, err)
	}
	if _, _, err := get(s.URL+"/reports", with("none")); !failure.Is(err, failure.Session) {
		t.Errorf("a session that is not there: %v", err)
	}
}

// A page that names a proxy is read through it, and not at all when there is none.
func TestAProxyByName(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<p>from Berlin")
	}))
	defer proxy.Close()
	by, _ := url.Parse(proxy.URL)
	r := NewReader(fetch.New(fetch.Options{Guard: &address.Guard{Private: true}, Spacing: time.Nanosecond, Proxies: fetch.Proxies{"berlin": by}}), nil)
	defer r.Close()
	s := origin(t)
	with := func(proxy string) Options {
		o := Defaults()
		o.Proxy = Ways{proxy}
		return o
	}
	page, err := readWith(t, r, s.URL+"/page", func(o *Options) { o.Proxy = Ways{"berlin"} })
	if err != nil || page.Text() != "from Berlin" {
		t.Errorf("%+v, %v", page, err)
	}
	if err := r.Allows(t.Context(), with("berlin"), s.URL); err != nil {
		t.Error(err)
	}
	if err := r.Allows(t.Context(), with("paris"), s.URL); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "it has berlin") {
		t.Errorf("one that is not there: %v", err)
	}
	if page, err := readWith(t, r, s.URL+"/page", func(o *Options) { o.Proxy = Ways{"paris"} }); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("one that is gone: %+v, %v", page, err)
	}
	for _, text := range []string{"http://user:hush@proxy.example:3128", "proxy.example", "Berlin"} {
		o := with(text)
		if err := o.Compile(); !failure.Is(err, failure.InvalidRequest) || strings.Contains(err.Error(), "hush") {
			t.Errorf("%s: %v", text, err)
		}
	}
	a := with("berlin")
	if !slices.Equal(a.Asking().Proxy, a.Proxy) || a.ForFile() == nil {
		t.Error("a proxy says how a site is asked")
	}
}

func TestASessionThatCannotBeUsed(t *testing.T) {
	s, elsewhere := members(t)
	r := reader(nil)
	defer r.Close()
	o := Defaults()
	o.Session = "work"
	if err := r.Allows(t.Context(), o, s.URL); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("where there are none: %v", err)
	}
	l := loggedIn(t, s.URL, "")
	r.Sessions = l
	if err := r.Allows(t.Context(), o, s.URL+"/a", s.URL+"/b"); err != nil {
		t.Errorf("for its pages: %v", err)
	}
	if err := r.Allows(t.Context(), o, s.URL+"/a", elsewhere+"/b"); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("for another host's too: %v", err)
	}
	o.Session = "none"
	if err := r.Allows(t.Context(), o, s.URL); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), `session: there is no session "none"`) {
		t.Errorf("one that is not there: %v", err)
	}

	l.full = true
	page, err := readWith(t, r, s.URL+"/reports", func(o *Options) { o.Session = "work" })
	if err != nil || !strings.Contains(page.Warnings.String(), "is lost: the session is too large") || about(page) != "session" {
		t.Errorf("what cannot be kept: %+v, %v", page, err)
	}
	l.held["work"].Cookies[0].Expires = 5
	if _, err := readWith(t, r, s.URL+"/reports", func(o *Options) { o.Session = "work" }); !failure.Is(err, failure.Session) || !strings.Contains(err.Error(), "passed its end") {
		t.Errorf("one that has expired: %v", err)
	}

	for name, set := range map[string]func(*Options){
		"insecure": func(o *Options) { o.Insecure = true },
		"a cookie": func(o *Options) { o.Headers = map[string]string{"cookie": "a=b"} },
	} {
		o := Defaults()
		o.Session = "work"
		set(&o)
		if err := o.Compile(); !failure.Is(err, failure.InvalidRequest) || !strings.HasPrefix(failure.Of(err).Message, "session: ") {
			t.Errorf("with %s: %v", name, err)
		}
	}
}

// A shower is a browser that shows what the test says it does.
type shower struct {
	stub
	show func(v View) (*Rendering, error)
}

func (s *shower) Show(_ context.Context, v View) (*Rendering, error) {
	s.shown++
	return s.show(v)
}

func TestASessionInTwoWays(t *testing.T) {
	s, elsewhere := members(t)
	const storage = `, "origins": [{"origin": %q, "localStorage": [{"name": "token", "value": "t1"}]}]`
	shows := func(at, body string, unnamed, denied []string) func(View) (*Rendering, error) {
		return func(v View) (*Rendering, error) {
			if v.Session == nil {
				t.Error("the browser was given no session")
			}
			return &Rendering{Response: fetch.Response{URL: at, Status: 200, Type: "text/html", Body: []byte(body)}, Unnamed: unnamed, Denied: denied}, nil
		}
	}
	get := func(more string, b *shower, path string) (*Page, error) {
		var browser Browser
		if b != nil {
			browser = b
		}
		r := reader(browser)
		defer r.Close()
		r.Sessions = loggedIn(t, s.URL, more)
		return readWith(t, r, s.URL+path, func(o *Options) { o.Session = "work" })
	}
	local := fmt.Sprintf(storage, s.URL)
	const mine = "<h1>From the browser</h1><p>Text of mine</p>"

	b := &shower{show: shows(s.URL+"/reports", mine, nil, nil)}
	if page, err := get(local, b, "/reports"); err != nil || b.shown != 1 || !strings.Contains(page.Text(), "From the browser") {
		t.Errorf("with local storage: shown %d times, %+v, %v", b.shown, page, err)
	}
	b = &shower{show: shows(s.URL+"/reports", mine, nil, nil)}
	if page, err := get("", b, "/reports"); err != nil || b.shown != 0 || !strings.Contains(page.Text(), "Reports") {
		t.Errorf("without: shown %d times, %+v, %v", b.shown, page, err)
	}
	if page, err := get(local, nil, "/reports"); err != nil || !strings.Contains(page.Warnings.String(), "local storage") || about(page) != "session" {
		t.Errorf("without a browser: %+v, %v", page, err)
	}
	// The browser may get in where the request did not, by the login and not by what the
	// site gave the stranger it took the request for.
	b = &shower{show: func(v View) (*Rendering, error) {
		if sends := v.Session.Cookie(&url.URL{Scheme: "http", Host: strings.TrimPrefix(s.URL, "http://")}); sends != "sid=s1" {
			t.Errorf("the browser is given %q", sends)
		}
		return shows(s.URL+"/ended", mine, nil, nil)(v)
	}}
	if page, err := get("", b, "/ended"); err != nil || b.shown != 1 || page.Session != "work" {
		t.Errorf("a login the browser gets past: shown %d times, %+v, %v", b.shown, page, err)
	}

	api := []string{"https://api.example.com"}
	for name, c := range map[string]struct {
		show func(View) (*Rendering, error)
		code failure.Code // empty for a page
		says string
	}{
		"led to a login of another host":  {shows(elsewhere+"/", mine, nil, nil), failure.Session, "led to " + elsewhere},
		"led to a login by its script":    {shows(s.URL+"/reports#/login", mine, nil, nil), failure.Session, "led to its login, /reports#/login,"},
		"wants data from an unnamed host": {shows(s.URL+"/reports", mine, api, nil), "", "data from api.example.com, where it was a stranger"},
		"has nothing without it":          {shows(s.URL+"/reports", shell+"<h1>App</h1>", api, nil), failure.Session, "next to nothing is on the page; the page also wants data from api.example.com"},
		"is empty without it":             {shows(s.URL+"/reports", "<main></main>", api, nil), failure.Empty, "add it to the hosts of the session"},
		"was let in nowhere else":         {shows(s.URL+"/reports", mine, api, api), failure.Session, "https://api.example.com lets in only who is logged in"},
	} {
		page, err := get(local, &shower{show: c.show}, "/reports")
		if c.code == "" {
			if err != nil || !strings.Contains(page.Warnings.String(), c.says) {
				t.Errorf("a page that %s: %+v, %v", name, page, err)
			}
			continue
		}
		if page != nil || !failure.Is(err, c.code) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("a page that %s: %+v, %v", name, page, err)
		}
	}
}
