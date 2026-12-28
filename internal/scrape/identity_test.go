package scrape

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// doors is a browser that takes note of the names under which it asks. The site lets in who is
// named in open, and answers others with a refusal.
type doors struct {
	Fake
	open  []Identity
	asked []Identity
}

func (d *doors) Show(ctx context.Context, v View) (*Rendering, error) {
	by := AsWebb
	if v.Own {
		by = AsBrowser
	}
	d.asked = append(d.asked, by)
	if !slices.Contains(d.open, by) {
		return nil, failure.New(failure.Challenge, "%s answers with a challenge", v.URL.Hostname()).WithStatus(403)
	}
	return &Rendering{Response: fetch.Response{URL: v.URL.String(), Status: 200, Type: "text/html", Body: []byte("<p>what the page says"), At: time.Now()}}, nil
}

func TestThePageIsReadUnderTheNameThatIsAskedFor(t *testing.T) {
	plain := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plain++
		w.WriteHeader(http.StatusForbidden)
	}))
	defer s.Close()
	for name, test := range map[string]struct {
		identity Identity
		open     []Identity
		plain    int
		asked    []Identity // for the first page, and then for another one of the host
		again    []Identity
		code     failure.Code
		said     string
	}{
		"webb's":                       {AsWebb, []Identity{AsBrowser}, 2, []Identity{AsWebb}, []Identity{AsWebb}, failure.Refused, "status 403"},
		"the browser's":                {AsBrowser, []Identity{AsBrowser}, 0, []Identity{AsBrowser}, []Identity{AsBrowser}, "", ""},
		"the browser's, and refused":   {AsBrowser, nil, 0, []Identity{AsBrowser}, []Identity{AsBrowser}, failure.Challenge, ""},
		"either, and webb is let in":   {AsEither, []Identity{AsWebb, AsBrowser}, 2, []Identity{AsWebb}, []Identity{AsWebb}, "", ""},
		"either, and the browser is":   {AsEither, []Identity{AsBrowser}, 1, []Identity{AsWebb, AsBrowser}, []Identity{AsBrowser}, "", ""},
		"either, and both are refused": {AsEither, nil, 2, []Identity{AsWebb, AsBrowser}, []Identity{AsWebb, AsBrowser}, failure.Challenge, "; that was under the name of browser, after refused under the other"},
	} {
		plain = 0
		d := &doors{open: test.open}
		r := reader(d)
		for i, want := range [][]Identity{test.asked, test.again} {
			d.asked = nil
			page, err := readWith(t, r, fmt.Sprintf("%s/%d", s.URL, i), func(o *Options) { o.Identity = test.identity })
			if code := failure.Of(err); test.code == "" && err != nil || test.code != "" && (code == nil || code.Code != test.code || !strings.Contains(code.Message, test.said)) {
				t.Errorf("%s: %v, want %q", name, err, test.code)
			}
			if !slices.Equal(d.asked, want) {
				t.Errorf("%s, page %d: the browser asked as %q, want %q", name, i, d.asked, want)
			}
			if own := len(d.asked) > 0 && d.asked[len(d.asked)-1] == AsBrowser; err == nil && (page.Identity == AsBrowser) != own {
				t.Errorf("%s: the page says it was read as %q", name, page.Identity)
			}
		}
		if plain != test.plain {
			t.Errorf("%s: %d plain requests, want %d", name, plain, test.plain)
		}
	}
}

func TestWhatDoesNotGoWithTheBrowsersName(t *testing.T) {
	for text, want := range map[string]string{
		`{"identity": "browser", "browser": "never"}`: "identity: under the browser's own name a page is read in the browser",
		`{"identity": "auto", "body": "a=1"}`:         "and a POST (body) is sent without it",
		`{"identity": "firefox"}`:                     `identity: "firefox" is not webb, browser or auto`,
	} {
		o := Defaults()
		if err := json.Unmarshal([]byte(text), &o); err != nil {
			t.Fatal(err)
		}
		if err := o.Compile(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
	_, err := readWith(t, reader(nil), "http://127.0.0.1:1/", func(o *Options) { o.Identity = AsBrowser })
	if !failure.Is(err, failure.Browser) {
		t.Errorf("without a browser: %v", err)
	}
}
