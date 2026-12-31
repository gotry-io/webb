package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/crawls"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

func origin(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<title>Home</title><h1>Home</h1><a href="/a">A</a> <a href="/large">L</a> <a href="/large2">L</a> <a href="/denied">D</a> <a href="/private">P</a>`)
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "User-agent: *\nDisallow: /private")
		case "/a":
			fmt.Fprintf(w, "<h1>A</h1><p>%s</p>", r.Header.Get("X-Key"))
		case "/large", "/large2":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, strings.Repeat("x", 6<<20))
		case "/denied":
			w.WriteHeader(http.StatusForbidden)
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// readers is what the feed of every server in these tests is read with.
const readers = "for-readers-of-the-feed"

// server is a webb whose pages may come from this machine, and that has a language model
// unless it is told otherwise.
func server(t *testing.T, token string, set ...func(*site.Crawler)) *httptest.Server {
	return serverWith(t, token, nil, set...)
}

// serverWith is a server that has the destinations of these variables, too.
func serverWith(t *testing.T, token string, environ []string, set ...func(*site.Crawler)) *httptest.Server {
	t.Helper()
	named, err := notify.FromEnvironment(append(environ, "WEBB_NOTIFY_TEAM=ntfy://ntfy.example/topic"))
	if err != nil {
		t.Fatal(err)
	}
	kept, err := store.Open(t.TempDir(), clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	client := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Hosts: []string{"127.0.0.1"}}, Spacing: time.Microsecond})
	reader := scrape.NewReader(client, &scrape.Fake{Client: client})
	reader.Sessions = kept
	crawler := site.Crawler{Client: client, Reader: reader, Model: &model.Fake{}}
	for _, s := range set {
		s(&crawler)
	}
	sender := notify.New(client, named)
	runner := crawls.Start(kept, crawler, named, sender, log)
	watcher := monitors.Start(kept, crawler, named, sender, log)
	s := httptest.NewServer(watch(t, (&Server{Crawler: crawler, Crawls: runner, Monitors: watcher, Store: kept, Token: token, Readers: readers, Log: log}).Handler()))
	t.Cleanup(func() {
		s.Close()
		runner.Close()
		watcher.Close()
		kept.Close()
	})
	return s
}

type object = map[string]any

// why is the error in an answer.
func why(body object) object {
	e, _ := body["error"].(object)
	return e
}

// ask sends a request and returns its answer.
func ask(t *testing.T, method, url, body string, headers ...string) (int, object) {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			r.Host = headers[i+1]
		}
		r.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out object
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatalf("%s %s: %v: %.200s", method, url, err, text)
	}
	return resp.StatusCode, out
}

func TestWhoIsAnswered(t *testing.T) {
	open, closed := server(t, ""), server(t, "secret")
	for name, test := range map[string]struct {
		at      string
		headers []string
		status  int
		code    string
	}{
		"this machine, without a token":         {open.URL, nil, 404, "unknown_route"},
		"by its name":                           {open.URL, []string{"Host", "localhost:9322"}, 404, "unknown_route"},
		"by a name that was led here":           {open.URL, []string{"Host", "evil.example"}, 403, "forbidden"},
		"by a name that looks like it":          {open.URL, []string{"Host", "localhost.evil.example"}, 403, "forbidden"},
		"another site's page":                   {open.URL, []string{"Origin", "https://evil.example"}, 403, "forbidden"},
		"another site's page, by its own claim": {open.URL, []string{"Sec-Fetch-Site", "cross-site"}, 403, "forbidden"},
		"no token":                              {closed.URL, nil, 401, "unauthorized"},
		"a wrong token":                         {closed.URL, []string{"Authorization", "Bearer secre"}, 401, "unauthorized"},
		"another scheme":                        {closed.URL, []string{"Authorization", "Basic secret"}, 401, "unauthorized"},
		"the token":                             {closed.URL, []string{"Authorization", "Bearer secret", "Host", "webb.example"}, 404, "unknown_route"},
	} {
		if status, body := ask(t, "POST", test.at+"/v1/none", "{}", test.headers...); status != test.status || why(body)["code"] != test.code || why(body)["message"] == "" {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
	for site, want := range map[string]int{"cross-site": 403, "same-site": 403, "same-origin": 404, "none": 404} {
		if status, _ := ask(t, "GET", open.URL+"/v1/monitors/prices", "", "Sec-Fetch-Site", site, "Sec-Fetch-Dest", "script"); status != want {
			t.Errorf("a GET from %s: %d, want %d", site, status, want)
		}
	}
	if status, _ := ask(t, "GET", open.URL+"/v1/openapi.json", "", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "document"); status != 200 {
		t.Errorf("a link that is followed: %d", status)
	}
	if status, body := ask(t, "GET", closed.URL+"/health", ""); status != 200 || body["status"] != "ok" || len(body) != 1 {
		t.Errorf("health: %d %v", status, body)
	}
}

func TestWhatWasMeant(t *testing.T) {
	s := server(t, "")
	for _, c := range [][4]string{
		{"GET", "/v1/scrape", "", "webb has no GET /v1/scrape; it has POST /v1/scrape"},
		{"POST", "/v1/monitors/plans", "{}", "webb has no POST /v1/monitors/plans; it has GET /v1/monitors/{name} and PUT /v1/monitors/{name} and DELETE /v1/monitors/{name}"},
		{"POST", "/v1/crawl", "{}", "webb has no POST /v1/crawl; it has GET /v1/crawls and POST /v1/crawls"},
		{"GET", "/", "", "webb has no GET /; GET /v1/openapi.json describes what it has"},
		{"POST", "/v1/crawls", `{"url": "https://example.com/", "formats": ["html"]}`, `webb has no option "formats"; did you mean "page.formats"?`},
	} {
		if _, body := ask(t, c[0], s.URL+c[1], c[2]); why(body)["message"] != c[3] {
			t.Errorf("%s %s: %v, want %q", c[0], c[1], body, c[3])
		}
	}
}

func TestScrape(t *testing.T) {
	at, s := origin(t), server(t, "")
	status, page := ask(t, "POST", s.URL+"/v1/scrape", fmt.Sprintf(`{"url":%q,"headers":{"X-Key":"k"},"formats":["markdown","links"]}`, at+"/a"))
	links, listed := page["links"].([]any)
	if status != 200 || page["markdown"] != "# A\n\nk" || page["status"] != 200.0 || page["url"] != at+"/a" || page["final_url"] != at+"/a" || page["read_at"] == nil || !listed || len(links) != 0 {
		t.Errorf("%d %v", status, page)
	}
	for request, want := range map[string]object{
		`{"url":"` + at + `/denied"}`:                    {"status": 422, "code": "refused", "page": 403.0},
		`{"url":"` + at + `/none"}`:                      {"status": 422, "code": "not_found", "page": 404.0},
		`{"url":"` + at + `/slow","timeout":"1s"}`:       {"status": 422, "code": "timeout"},
		`{"url":"http://localhost:1/"}`:                  {"status": 400, "code": "address_not_allowed"},
		`{"url":"` + at + `","formats":["summary"]}`:     {"status": 400, "code": "invalid_request"},
		`{"url":"` + at + `","cookies":[]}`:              {"status": 400, "code": "invalid_request"},
		`{"url":"ftp://a.example"}`:                      {"status": 400, "code": "invalid_request"},
		`{}`:                                             {"status": 400, "code": "invalid_request"},
		`[]`:                                             {"status": 400, "code": "invalid_request"},
		`{"url":"` + strings.Repeat("x", maxBody) + `"}`: {"status": 400, "code": "invalid_request"},
	} {
		status, body := ask(t, "POST", s.URL+"/v1/scrape", request)
		if e := why(body); status != want["status"] || e["code"] != want["code"] || e["status"] != want["page"] || e["message"] == "" || len(body) != 1 {
			t.Errorf("%.80s: %d %v", request, status, body)
		}
	}
}

// A crowded browser never gets to the page.
type crowded struct{ scrape.Browser }

func (crowded) Turn(ctx context.Context, _ bool) (func(), error) {
	<-ctx.Done()
	return nil, failure.New(failure.Busy, "the browser is busy with other pages")
}

func TestABusyBrowserIsAnsweredInTime(t *testing.T) {
	client := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Hosts: []string{"127.0.0.1"}}})
	crawler := site.Crawler{Client: client, Reader: scrape.NewReader(client, crowded{})}
	s := httptest.NewServer((&Server{Crawler: crawler, Log: slog.New(slog.DiscardHandler)}).Handler())
	defer s.Close()
	status, body := ask(t, "POST", s.URL+"/v1/scrape", `{"url":"http://127.0.0.1/","browser":"always","timeout":"1s"}`)
	if status != 429 || why(body)["code"] != "busy" {
		t.Errorf("%d %v", status, body)
	}
}

// Whoever asks for one page waits for its host's turn too, and hears within the page's time
// what came of it, however many others wait for the same host.
func TestWaitingForAHostIsPartOfAPagesTime(t *testing.T) {
	const timeout = time.Second
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>A page</h1>")
	}))
	defer host.Close()
	client := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Hosts: []string{"127.0.0.1"}}, Spacing: 2 * timeout / 5})
	s := httptest.NewServer((&Server{Crawler: site.Crawler{Client: client, Reader: scrape.NewReader(client, nil)}, Log: slog.New(slog.DiscardHandler)}).Handler())
	defer s.Close()
	var all sync.WaitGroup
	var read atomic.Int32
	for range 8 {
		all.Go(func() {
			began := time.Now()
			status, body := ask(t, "POST", s.URL+"/v1/scrape", `{"url":"`+host.URL+`","timeout":"`+timeout.String()+`"}`)
			if status == 200 {
				read.Add(1)
			} else if code := why(body)["code"]; code != "busy" && code != "timeout" {
				t.Errorf("%d %v", status, body)
			}
			if took := time.Since(began); took > 2*timeout {
				t.Errorf("the answer came after %v, want it within %v", took, timeout)
			}
		})
	}
	all.Wait()
	if n := read.Load(); n < 1 || n > 3 {
		t.Errorf("%d pages were read, want those three whose turn came in time", n)
	}
}

// A timed model takes note of how long it is given for a page.
type timed struct {
	model.Fake
	given time.Duration
}

func (m *timed) Page(ctx context.Context, title, text string, ask *model.Ask, summarize bool) (*model.Said, error) {
	until, _ := ctx.Deadline()
	m.given = time.Until(until)
	return m.Fake.Page(ctx, title, text, ask, summarize)
}

// A page that may take a second is given up after one, and what a model is asked about it is
// not.
func TestALanguageModelHasItsOwnTime(t *testing.T) {
	var m timed
	s := server(t, "", func(c *site.Crawler) { c.Model = &m })
	if status, body := ask(t, "POST", s.URL+"/v1/scrape", `{"url": "`+origin(t)+`", "timeout": "1s", "summary": true}`); status != 200 {
		t.Fatalf("%d %v", status, body)
	}
	if m.given < model.AnswerTime {
		t.Errorf("the model was given %v, want %v", m.given, model.AnswerTime)
	}
}

func TestALanguageModel(t *testing.T) {
	page := origin(t)
	const wants = `"ask": "What is it?", "summary": true`
	for name, test := range map[string]struct {
		model  site.Model
		status int
		code   string
	}{
		"one that answers":      {&model.Fake{}, 200, ""},
		"none":                  {nil, 400, "invalid_request"},
		"one that fails":        {&model.Fake{Fails: failure.New(failure.Model, "it is out of reach")}, 422, "model"},
		"one that is not asked": {&model.Fake{Busy: failure.New(failure.Model, "used up")}, 422, "model"},
	} {
		s := server(t, "", func(c *site.Crawler) { c.Model = test.model })
		status, body := ask(t, "POST", s.URL+"/v1/scrape", `{"url": "`+page+`", `+wants+`}`)
		if status != test.status {
			t.Errorf("%s: %d %v", name, status, body)
			continue
		}
		if test.status != 200 {
			if why(body)["code"] != test.code {
				t.Errorf("%s: %v", name, body)
			}
		} else if said := fmt.Sprint(body["model"]); said != "map[answer:map[asked:What is it?] input_tokens:100 name:a-model output_tokens:7 summary:About Home]" || body["markdown"] != nil {
			t.Errorf("%s: %v", name, body)
		}
		if status, body = ask(t, "POST", s.URL+"/v1/crawls", `{"urls": ["`+page+`/a"], "page": {`+wants+`}}`); test.model == nil {
			if status != 400 || !strings.Contains(why(body)["message"].(string), "WEBB_MODEL") {
				t.Errorf("a crawl without a model: %d %v", status, body)
			}
			continue
		}
		pages, _ := follow(t, s.URL+"/v1/crawls/"+body["id"].(string))
		if len(pages) != 1 || (test.status == 200) != (pages[0]["model"] != nil) || test.code != "" && why(pages[0])["code"] != test.code {
			t.Errorf("%s: a crawl's pages are %v", name, pages)
		}
	}
}

func TestMap(t *testing.T) {
	at, s := origin(t), server(t, "")
	status, body := ask(t, "POST", s.URL+"/v1/map", fmt.Sprintf(`{"url":%q,"search":"a","limit":2}`, at))
	links, _ := body["links"].([]any)
	if status != 200 || len(links) != 2 || links[0].(object)["url"] != at+"/a" || links[0].(object)["text"] != "A" || body["left"] != 2.0 {
		t.Errorf("%d %v", status, body)
	}
	if status, body := ask(t, "POST", s.URL+"/v1/map", fmt.Sprintf(`{"url":%q,"timeout":"1ms"}`, at)); status != 400 {
		t.Errorf("%d %v", status, body)
	}
}

// follow asks for a crawl's pages until there are no more, as a program does.
func follow(t *testing.T, crawl string) (pages []object, answers int) {
	t.Helper()
	next := ""
	for end := time.Now().Add(time.Minute); time.Now().Before(end); {
		status, body := ask(t, "GET", crawl+"/pages?cursor="+next, "")
		if status != 200 {
			t.Fatalf("%d %v", status, body)
		}
		answers++
		for _, p := range body["pages"].([]any) {
			pages = append(pages, p.(object))
		}
		if body["next_cursor"] == nil {
			return pages, answers
		}
		next = body["next_cursor"].(string)
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the crawl does not end")
	return nil, 0
}

func TestCrawl(t *testing.T) {
	at, s := origin(t), server(t, "")
	status, started := ask(t, "POST", s.URL+"/v1/crawls", fmt.Sprintf(`{"url":%q,"page":{"headers":{"X-Key":"k"}},"concurrency":1}`, at))
	crawl := s.URL + "/v1/crawls/" + started["id"].(string)
	if status != 201 || started["state"] != "running" || started["url"] != at || started["created_at"] == nil || started["ended_at"] != nil {
		t.Fatalf("%d %v", status, started)
	}
	pages, _ := follow(t, crawl)
	got := map[string]object{}
	for _, p := range pages {
		got[strings.TrimPrefix(p["url"].(string), at)] = p
	}
	if len(pages) != 6 || len(got) != 6 || got["/a"]["markdown"] != "# A\n\nk" || why(got["/denied"])["code"] != "refused" || why(got["/denied"])["status"] != 403.0 || got["/denied"]["read_at"] == nil || why(got["/private"])["code"] != "robots" {
		t.Errorf("%d pages: %v", len(pages), got["/denied"])
	}
	_, ended := ask(t, "GET", crawl, "")
	if ended["state"] != "completed" || ended["read"] != 4.0 || ended["failed"] != 1.0 || ended["disallowed"] != 1.0 || ended["left"] != 0.0 || ended["ended_at"] == nil || ended["expires_at"] == nil || ended["error"] != nil {
		t.Errorf("%v", ended)
	}
	// The two large pages do not fit in one answer.
	if again, answers := follow(t, crawl); len(again) != 6 || answers != 2 {
		t.Errorf("%d pages in %d answers", len(again), answers)
	}
	if status, body := ask(t, "POST", crawl+"/cancel", ""); status != 409 || why(body)["code"] != "ended" {
		t.Errorf("cancelling a crawl that ended: %d %v", status, body)
	}
	if status, body := ask(t, "GET", crawl+"/pages?cursor=x", ""); status != 404 || why(body)["code"] != "unknown_cursor" {
		t.Errorf("a wrong cursor: %d %v", status, body)
	}
	for _, path := range []string{"", "/pages"} {
		if status, body := ask(t, "GET", s.URL+"/v1/crawls/none"+path, ""); status != 404 || why(body)["code"] != "unknown_crawl" {
			t.Errorf("a crawl that is not there: %d %v", status, body)
		}
	}
}

func TestACrawlThatRuns(t *testing.T) {
	at, s := origin(t), server(t, "")
	_, started := ask(t, "POST", s.URL+"/v1/crawls", fmt.Sprintf(`{"url":%q,"page":{"headers":{"X-Key":"secret"}}}`, at+"/slow"))
	crawl := s.URL + "/v1/crawls/" + started["id"].(string)
	_, body := ask(t, "GET", s.URL+"/v1/crawls", "")
	text, _ := json.Marshal(body)
	if held := body["crawls"].([]any); len(held) != 1 || held[0].(object)["id"] != started["id"] || strings.Contains(string(text), "secret") {
		t.Errorf("%s", text)
	}
	if status, body := ask(t, "GET", crawl+"/pages", ""); status != 200 || len(body["pages"].([]any)) != 0 || body["next_cursor"] == nil {
		t.Errorf("before a page was read: %d %v", status, body)
	}
	if status, body := ask(t, "POST", crawl+"/cancel", ""); status != 200 || body["state"] != "cancelled" {
		t.Errorf("%d %v", status, body)
	}
	if _, body := ask(t, "GET", crawl+"/pages", ""); body["next_cursor"] != nil {
		t.Errorf("a crawl that was cancelled has more: %v", body)
	}
}

func TestACrawlOfListedPages(t *testing.T) {
	at, s := origin(t), server(t, "")
	status, started := ask(t, "POST", s.URL+"/v1/crawls", fmt.Sprintf(`{"urls":["%[1]s/a","%[1]s/none","x y"],"page":{"formats":["html"]}}`, at))
	if status != 201 {
		t.Fatalf("%d %v", status, started)
	}
	pages, _ := follow(t, s.URL+"/v1/crawls/"+started["id"].(string))
	codes := map[any]any{}
	for _, p := range pages {
		codes[p["url"]] = why(p)["code"]
	}
	if len(pages) != 3 || codes[at+"/a"] != nil || codes[at+"/none"] != "not_found" || codes["x y"] != "invalid_request" {
		t.Errorf("%v", codes)
	}
	for request, says := range map[string]string{
		`{"urls":[]}`:                                     "urls",
		`{"urls":"https://example.com"}`:                  "urls",
		`{"urls":["a.example"],"limit":1}`:                "limit: this is for a site",
		`{"urls":["a.example"],"url":"a"}`:                "name one of the two",
		`{"urls":["a.example"],"page":{"formats":["x"]}}`: "formats",
		`{"limit":1}`:                                     "give one of the two",
		`{"url":"a.example","limit":0}`:                   "limit",
	} {
		if status, body := ask(t, "POST", s.URL+"/v1/crawls", request); status != 400 || !strings.Contains(why(body)["message"].(string), says) {
			t.Errorf("%s: %d %v, want an error that says %s", request, status, body, says)
		}
	}
}

func TestLoopback(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST:80": true, "a.localhost": true, "127.0.0.1:1": true, "127.8.8.8": true, "[::1]:80": true, "::1": true, "[::ffff:127.0.0.1]:80": true,
		"": false, ":80": false, "0.0.0.0:80": false, "[::]:80": false, "10.0.0.1": false, "localhost.example": false, "127.0.0.1.example:80": false,
	} {
		if Loopback(host) != want {
			t.Errorf("%q: %v", host, !want)
		}
	}
}

// A program that takes a crawl's pages while it runs waits for the next one, and asks no
// more often than there are any.
func TestWaitingForTheNextPageOfACrawl(t *testing.T) {
	s, at, p := server(t, ""), origin(t), newPage(t, "one")
	_, c := ask(t, "POST", s.URL+"/v1/crawls", `{"urls": ["`+p.URL+`", "`+at+`/slow"]}`)
	crawl := s.URL + "/v1/crawls/" + c["id"].(string)
	_, first := ask(t, "GET", crawl+"/pages?wait=1m", "")
	if pages := list(first, "pages"); len(pages) != 1 || pages[0].(object)["url"] != p.URL || first["next_cursor"] == nil {
		t.Fatalf("the first page: %v", first)
	}
	next := fmt.Sprintf("%s/pages?cursor=%s&wait=", crawl, first["next_cursor"])
	if _, none := ask(t, "GET", next+"5ms", ""); len(list(none, "pages")) != 0 || none["next_cursor"] != first["next_cursor"] {
		t.Errorf("when the wait is over: %v", none)
	}
	go func() {
		time.Sleep(10 * time.Millisecond)
		http.Post(crawl+"/cancel", "", nil)
	}()
	if _, end := ask(t, "GET", next+"1m", ""); len(list(end, "pages")) != 0 || end["next_cursor"] != nil {
		t.Errorf("when the crawl has ended: %v", end)
	}
	if status, body := ask(t, "GET", next+"2m", ""); status != 400 || why(body)["code"] != "invalid_request" {
		t.Errorf("a wait that is too long: %d %v", status, body)
	}
}

func TestTheEndOfACrawl(t *testing.T) {
	s, at, p := server(t, ""), origin(t), newPage(t, "one")
	start := func(request string) string {
		t.Helper()
		status, c := ask(t, "POST", s.URL+"/v1/crawls", request)
		if status != http.StatusCreated {
			t.Fatalf("%d %v", status, c)
		}
		return s.URL + "/v1/crawls/" + c["id"].(string)
	}
	slow := start(`{"urls": ["` + at + `/slow"]}`)
	if status, c := ask(t, "GET", slow+"?wait=5ms", ""); status != 200 || c["state"] != "running" {
		t.Errorf("when the wait is over: %d %v", status, c)
	}
	go func() {
		time.Sleep(10 * time.Millisecond)
		http.Post(slow+"/cancel", "", nil)
	}()
	if status, c := ask(t, "GET", slow+"?wait=1m", ""); status != 200 || c["state"] != "cancelled" {
		t.Errorf("one that is cancelled: %d %v", status, c)
	}
	for query, status := range map[string]int{"wait=2m": 400, "wait=-1s": 400, "wait=a": 400, "last=1": 400} {
		if got, body := ask(t, "GET", slow+"?"+query, ""); got != status || why(body)["code"] != "invalid_request" {
			t.Errorf("%s: %d %v", query, got, body)
		}
	}
	if status, body := ask(t, "GET", s.URL+"/v1/crawls/none?wait=1m", ""); status != 404 {
		t.Errorf("one that is not there: %d %v", status, body)
	}

	hook := p.URL + "/hook#" + secret
	crawl := start(`{"url": "` + p.URL + `", "notify": ["` + hook + `"]}`)
	_, c := ask(t, "GET", crawl+"?wait=1m", "")
	if c["state"] != "completed" || c["read"] != 1.0 {
		t.Errorf("%v", c)
	}
	p.sent(t, c)
	if e := p.hooks[0]; e["type"] != "crawl.ended" || e["timestamp"] != c["ended_at"] {
		t.Errorf("a program is sent %v", e)
	}

	hook = strings.Replace(hook, p.URL, at, 1) // where nothing takes messages
	crawl = start(`{"url": "` + p.URL + `", "notify": ["` + hook + `"]}`)
	c = until(t, crawl, func(c object) bool { return c["undelivered"] != nil })
	if to := list(c, "undelivered")[0].(object); to["to"] != at+"/…" || why(to)["code"] != "undelivered" || why(to)["message"] != "127.0.0.1 answered with status 404" || to["next_try_at"] == nil {
		t.Errorf("%v", to)
	}
	if status, body := ask(t, "POST", s.URL+"/v1/crawls", `{"url": "`+p.URL+`", "notify": ["phone"]}`); status != 400 || !strings.Contains(why(body)["message"].(string), "notify") {
		t.Errorf("no such destination: %d %v", status, body)
	}
}
