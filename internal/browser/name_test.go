package browser

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// Under its own name the browser is the one that it is, whatever part of a page asks: neither
// webb nor one that a program holds.
func TestTheBrowsersOwnName(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	names := map[string]http.Header{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		names[r.URL.Path] = r.Header
		have := len(names)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<p id="says"></p><iframe src="/frame"></iframe><button onclick="window.open('/popup')">open</button><script>
				new Worker("/worker.js"); new SharedWorker("/shared.js")
				navigator.userAgentData.getHighEntropyValues(["fullVersionList", "platformVersion", "architecture"]).then((d) =>
					says.textContent = [navigator.webdriver, navigator.userAgent, JSON.stringify(d)].join(" | "))
				setInterval(async () => { if ((await fetch("/all")).ok) document.body.id = "all" }, 1000)
			</script>`)
		case "/worker.js", "/shared.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprintf(w, `fetch("/from%s")`, r.URL.Path)
		case "/all":
			if have < 8 {
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}))
	defer s.Close()
	b := local(t, &address.Guard{Private: true})
	b.own.o.Notes = filepath.Join(t.TempDir(), "own.json")
	for _, test := range []struct {
		name   string
		mobile bool
		system *regexp.Regexp
	}{
		{"at a desk", false, regexp.MustCompile(`"platform":"(macOS|Linux|Windows)"`)},
		{"a phone", true, regexp.MustCompile(`"platform":"Android"`)},
	} {
		o := scrape.Defaults()
		o.Mobile, o.Actions, o.WaitFor = test.mobile, []scrape.Action{{Click: "button"}}, "#all"
		v := view(t, s.URL+"/", o)
		v.Own = true
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		out, err := b.Show(ctx, v)
		mu.Lock()
		if err != nil {
			t.Fatalf("%s: %v; asked for %v", test.name, err, maps.Collect(maps.All(names)))
		}
		own := regexp.MustCompile(`^Mozilla/5\.0 \([^)]+\) AppleWebKit/537\.36 \(KHTML, like Gecko\) Chrome/\d+\.0\.0\.0 (Mobile )?Safari/537\.36$`)
		for path, h := range names {
			if agent := h.Get("User-Agent"); !own.MatchString(agent) {
				t.Errorf("%s, %s: asked for by %q", test.name, path, agent)
			}
		}
		if brands := names["/"].Get("Sec-Ch-Ua"); !strings.Contains(brands, `"Chromium"`) || strings.Contains(brands, "Headless") {
			t.Errorf("%s: its brands are %s", test.name, brands)
		}
		clear(names)
		mu.Unlock()
		says := strings.ReplaceAll(string(out.Body), "&quot;", `"`)
		if !strings.Contains(says, "false | Mozilla/5.0 (") || strings.Contains(says, "Headless") || strings.Contains(says, "webb") || !test.system.MatchString(says) || !regexp.MustCompile(`"Chromium","version":"\d+\.\d+\.\d+\.\d+"`).MatchString(says) {
			t.Errorf("%s: a script is told %s", test.name, says)
		}
	}
	if noted, err := os.ReadFile(b.own.o.Notes); err != nil || !strings.Contains(string(noted), `"hints":{"brands"`) {
		t.Errorf("noted: %s, %v", noted, err)
	}
	if _, err := b.Show(t.Context(), view(t, s.URL+"/popup", scrape.Defaults())); err != nil {
		t.Fatal(err)
	}
	if agent := names["/popup"].Get("User-Agent"); !strings.HasSuffix(agent, " webb/1.0") {
		t.Errorf("beside it, webb's own page is asked for by %q", agent)
	}
}

// A challenge may let a browser in by itself. That is waited for under the browser's own name;
// under webb's the refusal is the answer.
func TestAChallengeThatLetsTheBrowserIn(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if c, err := r.Cookie("passed"); err == nil && c.Value == "1" {
			fmt.Fprint(w, "<h1>Let in</h1><p>What the page says.</p>")
			return
		}
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "<title>Just a moment...</title><p>Looking at your browser</p>")
		if r.URL.Path == "/opens" {
			fmt.Fprint(w, `<script>setTimeout(() => { document.cookie = "passed=1"; location.reload() }, 2500)</script>`)
		}
	}))
	defer s.Close()
	b := local(t, &address.Guard{Private: true})
	show := func(path string, own bool, within time.Duration) (string, time.Duration, error) {
		v := view(t, s.URL+path, scrape.Defaults())
		v.Own = own
		ctx, cancel := context.WithTimeout(t.Context(), within)
		defer cancel()
		began := time.Now()
		out, err := b.Show(ctx, v)
		if err != nil {
			return "", time.Since(began), err
		}
		return string(out.Body), time.Since(began), nil
	}
	if body, _, err := show("/opens", true, time.Minute); err != nil || !strings.Contains(body, "What the page says.") {
		t.Errorf("one that opens: %v, %s", err, body)
	}
	if _, _, err := show("/shut", true, 6*time.Second); !failure.Is(err, failure.Challenge) {
		t.Errorf("one that stays shut until the page's time is over: %v", err)
	}
	if _, took, err := show("/shut", false, time.Minute); !failure.Is(err, failure.Challenge) || took > 20*time.Second {
		t.Errorf("under webb's name: %v after %v", err, took)
	}
}

// What is asked for under the browser's own name is asked for by the browser, a file too.
func TestAFileUnderTheBrowsersOwnName(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	agents := map[string][]string{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		agents[r.URL.Path] = append(agents[r.URL.Path], r.Header.Get("User-Agent"))
		mu.Unlock()
		switch r.URL.Path {
		case "/data.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"price": 20}`)
		case "/leads":
			http.Redirect(w, r, "/table.csv", http.StatusFound)
		case "/table.csv":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="table.csv"`)
			fmt.Fprint(w, "name,price\nPro,20 €\n")
		case "/large":
			w.Header().Set("Content-Type", "application/pdf")
			w.Write(make([]byte, 33<<20))
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<h1>A page</h1><iframe src="/data.json"></iframe><script>setTimeout(() => location = "/table.csv", 100)</script>`)
		case "/gone.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer s.Close()
	b := local(t, &address.Guard{Private: true})
	for path, test := range map[string]struct {
		at, kind, body string
		code           failure.Code
	}{
		"/data.json": {at: "/data.json", kind: "application/json", body: `{"price": 20}`},
		"/leads":     {at: "/table.csv", kind: "text/csv; charset=utf-8", body: "name,price\nPro,20 €\n"},
		"/page":      {at: "/page", kind: "text/html; charset=utf-8", body: "<h1>A page</h1>"},
		"/large":     {code: failure.TooLarge},
		"/gone.pdf":  {code: failure.NotFound},
	} {
		v := view(t, s.URL+path, scrape.Defaults())
		v.Own = true
		out, err := b.Show(t.Context(), v)
		if test.code != "" {
			if !failure.Is(err, test.code) {
				t.Errorf("%s: %v, want %s", path, err, test.code)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if out.URL != s.URL+test.at || out.Status != 200 || out.Type != test.kind || !strings.Contains(string(out.Body), test.body) {
			t.Errorf("%s: %s, %d, %s, %.200s", path, out.URL, out.Status, out.Type, out.Body)
		}
	}
	for path, by := range agents {
		for _, agent := range by {
			if strings.Contains(agent, "webb") || !strings.Contains(agent, " Chrome/") {
				t.Errorf("%s was asked for by %q", path, agent)
			}
		}
	}
	if n := len(agents["/data.json"]); n != 2 { // alone, and as the page's frame
		t.Errorf("the file was asked for %d times", n)
	}
}
