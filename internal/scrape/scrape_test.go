package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// A stub is a browser that shows one page, or fails.
type stub struct {
	page  string
	err   error
	shown int
}

func (s *stub) Show(_ context.Context, v View) (*Rendering, error) {
	s.shown++
	if s.page == "panic" {
		panic("a page nobody thought of")
	}
	if s.err != nil {
		return nil, s.err
	}
	return &Rendering{Response: fetch.Response{URL: v.URL.String(), Status: 200, Type: "text/html; charset=utf-8", Body: []byte(s.page)}, Image: []byte("png")}, nil
}

const shell = `<div id="root"></div><script src="/app.js"></script>`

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
	o := Defaults()
	if set != nil {
		set(&o)
	}
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	u, err := address.Parse(url)
	if err != nil {
		t.Fatal(err)
	}
	c := fetch.New(fetch.Options{Guard: &address.Guard{Private: true}, Spacing: time.Nanosecond})
	return NewReader(c, b).Read(t.Context(), u, o)
}

func TestFormats(t *testing.T) {
	s := origin(t)
	page, err := read(t, nil, s.URL+"/page", func(o *Options) { o.Formats = []string{Markdown, HTML, RawHTML, Links} })
	if err != nil {
		t.Fatal(err)
	}
	if page.Markdown != "# Title\n\n[X]("+s.URL+"/x)" || !strings.HasPrefix(page.HTML, "<main>") || !strings.HasPrefix(page.RawHTML, "<title>") || len(page.Links) != 1 {
		t.Errorf("%+v", page.Document)
	}
	if m := page.Metadata; m.Title != "T" || m.SourceURL != s.URL+"/page" || m.URL != s.URL+"/page" || m.StatusCode != 200 || m.ContentType != "text/html" {
		t.Errorf("%+v", m)
	}
	page, err = read(t, nil, s.URL+"/page", func(o *Options) { o.Formats = []string{Links} })
	if err != nil || page.Markdown != "" || len(page.Links) != 1 {
		t.Errorf("one format alone: %+v, %v", page, err)
	}
}

func TestWhenTheBrowserIsUsed(t *testing.T) {
	s := origin(t)
	rendered := "<main>Rendered</main>"
	for name, test := range map[string]struct {
		path     string
		set      func(*Options)
		browser  *stub
		shown    int
		markdown string
		code     failure.Code
	}{
		"a page with content":                 {"/page", nil, &stub{page: rendered}, 0, "# Title", ""},
		"a shell":                             {"/shell", nil, &stub{page: rendered}, 1, "Rendered", ""},
		"a shell, never":                      {"/shell", func(o *Options) { o.Browser = Never }, &stub{page: rendered}, 0, "", failure.Empty},
		"a page, always":                      {"/page", func(o *Options) { o.Browser = Always }, &stub{page: rendered}, 1, "Rendered", ""},
		"an option that needs it":             {"/page", func(o *Options) { o.WaitSelector = "main" }, &stub{page: rendered}, 1, "Rendered", ""},
		"a refusal the browser does not get":  {"/denied", nil, &stub{page: rendered}, 1, "Rendered", ""},
		"a refusal the browser gets too":      {"/denied", nil, &stub{err: failure.New(failure.Browser, "no")}, 1, "", failure.Refused},
		"a page that does not exist":          {"/missing", nil, &stub{page: rendered}, 0, "", failure.NotFound},
		"a shell the browser cannot show":     {"/shell", nil, &stub{err: failure.New(failure.Browser, "no")}, 1, "", failure.Browser},
		"a shell that stays empty when shown": {"/shell", nil, &stub{page: shell}, 1, "", failure.Empty},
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
		case err != nil || !strings.HasPrefix(page.Markdown, test.markdown):
			t.Errorf("%s: %+v, %v; want %q", name, page, err, test.markdown)
		}
	}
}

func TestWithoutABrowser(t *testing.T) {
	s := origin(t)
	page, err := read(t, nil, s.URL+"/half", nil)
	if err != nil || page.Markdown != "Loading" || !strings.Contains(page.Warning, "browser") {
		t.Errorf("a page that seems to need one: %+v, %v; want it with a warning", page, err)
	}
	if _, err := read(t, nil, s.URL+"/page", func(o *Options) { o.Formats = []string{Screenshot} }); !failure.Is(err, failure.Browser) {
		t.Errorf("a screenshot: %v", err)
	}
}

func TestAPageThatBreaksWebbEndsWithItself(t *testing.T) {
	_, err := read(t, &stub{page: "panic"}, origin(t).URL+"/shell", nil)
	if !failure.Is(err, failure.Internal) || !strings.Contains(err.Error(), "a page nobody thought of") {
		t.Errorf("%v", err)
	}
}

func TestSelectorsThatMatchNothing(t *testing.T) {
	s := origin(t)
	if _, err := read(t, nil, s.URL+"/page", func(o *Options) { o.IncludeTags = []string{".price"} }); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "includeTags") {
		t.Errorf("%v, want empty that names includeTags", err)
	}
}

func options(text string) (Options, error) {
	f, err := ParseFields([]byte(text))
	if err != nil {
		return Options{}, err
	}
	o, err := f.TakeOptions()
	if err == nil {
		err = f.Rest(nil)
	}
	if err == nil {
		err = o.Compile()
	}
	return o, err
}

func TestOptions(t *testing.T) {
	o, err := options(`{"formats": ["markdown", {"type": "screenshot", "fullPage": true, "viewport": {"width": 800, "height": 600}}], "onlyMainContent": false,
		"includeTags": ["main"], "excludeTags": null, "waitFor": 1500, "mobile": true, "headers": {"X-A": "1"}, "timeout": 30000,
		"location": {"country": "DE", "languages": ["de"]}, "skipTlsVerification": true, "removeBase64Images": false, "maxAge": 0, "proxy": "auto", "origin": "sdk"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(o.Formats, " ") != "markdown screenshot" || !o.FullPage || o.Viewport.Width != 800 || o.OnlyMainContent || o.WaitFor != 1500*time.Millisecond ||
		!o.Mobile || o.Headers["X-A"] != "1" || o.Timeout != 30*time.Second || o.Languages[0] != "de" || !o.Insecure || !o.KeepImages {
		t.Errorf("%+v", o)
	}
	if o, err := options(`{"waitFor": "#content", "formats": ["screenshot@fullPage"]}`); err != nil || o.WaitSelector != "#content" || !o.FullPage {
		t.Errorf("%+v, %v", o, err)
	}
	if _, err := options(`{"fastMode": false, "lockdown": null}`); err != nil {
		t.Errorf("options that ask for nothing: %v", err)
	}
	if o, err := options(`{}`); err != nil || o.Formats[0] != Markdown || !o.OnlyMainContent || o.Timeout != time.Minute {
		t.Errorf("the defaults: %+v, %v", o, err)
	}
	for text, names := range map[string]string{
		`[]`:                       "JSON object",
		`{"format": ["markdown"]}`: `"format"`,
		`{"formats": ["pdf"]}`:     `"pdf"`,
		`{"formats": [{"type": "json", "schema": {}}]}`: "json",
		`{"onlyMainContent": "yes"}`:                    "onlyMainContent",
		`{"timeout": 10}`:                               "timeout",
		`{"waitFor": 90000}`:                            "waitFor",
		`{"waitFor": "div["}`:                           "waitFor",
		`{"viewport": {"width": 1}}`:                    "viewport",
		`{"proxy": "enhanced"}`:                         "proxy",
		`{"headers": {"a b": "secret-value"}}`:          "headers",
		`{"browser": "sometimes"}`:                      "browser",
		`{"browser": "never", "mobile": true}`:          "browser",
		`{"actions": [{"type": "click"}]}`:              `"actions"`,
	} {
		_, err := options(text)
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), names) || strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%s: %v, want invalid_request that names %s", text, err, names)
		}
	}
}
