package scrape

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/wire"
)

// proxied is a reader with proxies that answer as they are told: with a status, or a page for
// one that begins with "<", and never for "silent".
func proxied(t *testing.T, b Browser, answers map[string]string) *Reader {
	proxies := fetch.Proxies{}
	for name, answer := range answers {
		end := make(chan struct{})
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var status int
			switch n, _ := fmt.Sscanf(answer, "%d", &status); {
			case answer == "silent":
				select {
				case <-end:
				case <-r.Context().Done():
				}
			case n == 1:
				w.WriteHeader(status)
			default:
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, answer)
			}
		}))
		t.Cleanup(s.Close)
		t.Cleanup(func() { close(end) })
		proxies[name], _ = url.Parse(s.URL)
	}
	r := NewReader(fetch.New(fetch.Options{Guard: &address.Guard{Private: true}, Spacing: time.Nanosecond, Proxies: proxies}), b)
	t.Cleanup(r.Close)
	return r
}

func through(names ...string) func(*Options) { return func(o *Options) { o.Proxy = names } }

func TestAPageIsReadByTheNextWay(t *testing.T) {
	r := proxied(t, nil, map[string]string{"shut": "403", "gone": "404", "open": "<p>from Berlin", "limited": "429"})
	page, err := readWith(t, r, "http://127.0.0.1:1/page", through("direct", "shut", "limited", "open", "gone"))
	if err != nil || page.Text() != "from Berlin" {
		t.Fatalf("%+v, %v", page, err)
	}
	var tried []string
	for _, way := range page.Ways {
		tried = append(tried, way.Proxy+" "+string(way.Code))
	}
	if want := []string{"direct network", "shut refused", "limited rate_limited", "open "}; !slices.Equal(tried, want) {
		t.Errorf("tried %q, want %q", tried, want)
	}
	page, err = readWith(t, r, "http://127.0.0.1:1/other", through("direct", "shut", "limited", "open", "gone"))
	if err != nil || len(page.Ways) != 1 || page.Ways[0].Proxy != "open" {
		t.Errorf("the next page of the host: %+v, %v", page, err)
	}
	_, err = readWith(t, r, "http://127.0.0.1:1/page", through("shut", "gone", "open"))
	if f := failure.Of(err); f == nil || f.Code != failure.NotFound || len(f.Ways) != 2 {
		t.Errorf("a page that is not there, by the second way: %v", err)
	}
	text, _ := json.Marshal(failure.Of(err))
	if want := `"ways":[{"proxy":"shut","code":"refused","message":"127.0.0.1 refused the request: status 403","status":403},{"proxy":"gone","code":"not_found"`; !strings.Contains(string(text), want) {
		t.Errorf("the failure is %s, want it to have %s", text, want)
	}
	page, err = readWith(t, r, "http://127.0.0.1:1/page", through("open"))
	if err != nil || page.Ways != nil {
		t.Errorf("by one way: %+v, %v", page, err)
	}
}

// A way by which nothing answers leaves time for the others, and one that is slow has what
// there is.
func TestAWayThatIsSilent(t *testing.T) {
	r := proxied(t, nil, map[string]string{"silent": "silent", "open": "<p>from Berlin"})
	began := time.Now()
	page, err := readWith(t, r, "http://127.0.0.1:1/", func(o *Options) { o.Proxy, o.Timeout = Ways{"silent", "open"}, 3*time.Second })
	if err != nil || page.Text() != "from Berlin" {
		t.Fatalf("%+v, %v", page, err)
	}
	if first := page.Ways[0]; first.Code != failure.Timeout || !strings.Contains(first.Message, "began no answer") {
		t.Errorf("the silent way: %+v", first)
	}
	if took := time.Since(began); took < time.Second || took > 2900*time.Millisecond {
		t.Errorf("it took %s, and the silent way has half of 3s", took)
	}
	_, err = readWith(t, r, "http://127.0.0.1:1/x", func(o *Options) { o.Proxy, o.Timeout = Ways{"open", "silent"}, 3*time.Second; o.WaitFor = "" })
	if err != nil {
		t.Error(err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<p>Pro ")
		w.(http.Flusher).Flush()
		time.Sleep(1800 * time.Millisecond)
		fmt.Fprint(w, "costs $20.")
	}))
	defer slow.Close()
	page, err = readWith(t, r, slow.URL, func(o *Options) { o.Proxy, o.Timeout = Ways{"direct", "open"}, 3*time.Second })
	if err != nil || page.Text() != "Pro costs $20." {
		t.Errorf("a page that takes more than its share: %+v, %v", page, err)
	}
}

// Chromium takes the same way as the request, and its answer counts as well.
func TestChromiumTakesTheWay(t *testing.T) {
	fake := &Fake{}
	r := proxied(t, fake, map[string]string{"shut": "403", "open": "<p>from Berlin"})
	page, err := readWith(t, r, "http://127.0.0.1:1/", func(o *Options) { o.Proxy, o.Browser = Ways{"shut", "open"}, Always })
	if err != nil || page.Text() != "from Berlin" || len(page.Ways) != 2 {
		t.Errorf("%+v, %v", page, err)
	}
}

func TestSeveralProxiesInARequest(t *testing.T) {
	for text, want := range map[string]Ways{
		`{"proxy": "berlin"}`:             {"berlin"},
		`{"proxy": ["berlin"]}`:           {"berlin"},
		`{"proxy": ["direct", "berlin"]}`: {"direct", "berlin"},
		`{"proxy": ""}`:                   nil,
		`{"proxy": null}`:                 nil,
	} {
		o := Defaults()
		if err := wire.Read([]byte(text), &o); err != nil || !reflect.DeepEqual(o.Proxy, want) {
			t.Errorf("%s: %q, %v", text, o.Proxy, err)
		}
		if err := o.Compile(); err != nil {
			t.Errorf("%s: %v", text, err)
		}
		written, err := wire.Write(o)
		if err != nil || strings.Contains(string(written), `"proxy":["berlin"]`) || strings.Contains(string(written), `"proxy"`) != (want != nil) {
			t.Errorf("%s is written as %s, %v", text, written, err)
		}
	}
	for text, want := range map[string]string{
		`{"proxy": 7}`:                            "proxy: this option takes the name of a proxy or a list of them",
		`{"proxy": []}`:                           "proxy: a list has 1 to 10 names",
		`{"proxy": ["a", "b", "a"]}`:              "proxy: a is in the list twice",
		`{"proxy": ["a", "http://hush.example"]}`: "and no address",
		`{"proxy": ["a","b","c","d","e","f","g","h","i","j","k"]}`: "proxy: a list has 1 to 10 names",
	} {
		o := Defaults()
		err := wire.Read([]byte(text), &o)
		if err == nil {
			err = o.Compile()
		}
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hush") {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
}
