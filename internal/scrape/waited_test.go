package scrape

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// A way whose line is long leaves its place to the next, and nothing is said of a site that it
// never got to ask.
func TestAWayWithALongLine(t *testing.T) {
	t.Parallel()
	proxies := fetch.Proxies{}
	for _, name := range []string{"crowded", "open"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<p>from " + name))
		}))
		t.Cleanup(s.Close)
		proxies[name], _ = url.Parse(s.URL)
	}
	client := fetch.New(fetch.Options{Guard: &address.Guard{Private: true}, Spacing: 1500 * time.Millisecond, Proxies: proxies})
	r := NewReader(client, nil)
	defer r.Close()
	crowded, err := client.By("crowded", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := crowded.Wait(t.Context(), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	page, err := readWith(t, r, "http://127.0.0.1:1/", func(o *Options) { o.Proxy, o.Timeout = Ways{"crowded", "open"}, 2400*time.Millisecond })
	if err != nil || page.Text() != "from open" {
		t.Fatalf("%+v, %v", page, err)
	}
	if first := page.Ways[0]; first.Code != failure.Timeout || first.Message != "it was not the turn to ask 127.0.0.1 in this way's share of the time" {
		t.Errorf("the crowded way: %+v", first)
	}
}

// A page that runs out of time says how much of it went by in webb's own lines, and one that
// was never asked for says that webb was busy, and nothing of the site.
func TestWhatRanOutOfTimeWaitedFor(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(s.Close)
	at, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	const spacing = time.Second
	for name, c := range map[string]struct {
		browser *stub
		when    Mode
		after   bool // whether another page has just had its turn
		timeout time.Duration
		code    failure.Code
		want    string
	}{
		"nothing":               {nil, Never, false, spacing, failure.Timeout, "127.0.0.1 took longer than allowed"},
		"the site":              {nil, Never, true, 3 * spacing / 2, failure.Timeout, "127.0.0.1 took longer than allowed; 1s went by waiting for a turn to ask the site"},
		"the browser":           {&stub{busy: spacing, slow: time.Minute}, Always, false, spacing, failure.Timeout, "slow; 1s went by waiting for a turn in the browser"},
		"the site, to no avail": {nil, Never, true, spacing / 2, failure.Busy, "the time was over before it was the turn to ask 127.0.0.1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := fetch.New(fetch.Options{Guard: &address.Guard{Private: true}, Spacing: spacing})
			var b Browser
			if c.browser != nil {
				b = c.browser
			}
			r := NewReader(client, b)
			defer r.Close()
			if c.after {
				if err := client.Wait(context.Background(), at.Hostname()); err != nil {
					t.Fatal(err)
				}
			}
			o := Defaults()
			o.Browser = c.when
			if err := o.Compile(); err != nil {
				t.Fatal(err)
			}
			o.Timeout = c.timeout
			_, err := r.Read(t.Context(), s.URL, o)
			f := failure.Of(err)
			if f == nil || f.Code != c.code || f.Message != c.want {
				t.Fatalf("%v, want %s: %s", err, c.code, c.want)
			}
			if !strings.HasSuffix(f.Own(), c.want) {
				t.Errorf("in webb's own words: %q", f.Own())
			}
		})
	}
}
