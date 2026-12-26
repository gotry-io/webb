package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/job"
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
			fmt.Fprintf(w, "<p>%s</p>", strings.Repeat("x", 6<<20))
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

// server is a webb whose pages may come from this machine.
func server(t *testing.T, token string) *httptest.Server {
	t.Helper()
	kept, err := store.Open(t.TempDir(), clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	client := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Hosts: []string{"127.0.0.1"}}, Spacing: time.Microsecond})
	crawler := site.Crawler{Client: client, Reader: scrape.NewReader(client, nil)}
	jobs := job.Start(kept, crawler, log)
	s := httptest.NewServer((&Server{Crawler: crawler, Jobs: jobs, Store: kept, Token: token, Log: log}).Handler())
	t.Cleanup(func() {
		s.Close()
		jobs.Close()
		kept.Close()
	})
	return s
}

type object = map[string]any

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
	}{
		"this machine, without a token":         {open.URL, nil, 404},
		"by its name":                           {open.URL, []string{"Host", "localhost:9322"}, 404},
		"by a name that was led here":           {open.URL, []string{"Host", "evil.example"}, 403},
		"by a name that looks like it":          {open.URL, []string{"Host", "localhost.evil.example"}, 403},
		"another site's page":                   {open.URL, []string{"Origin", "https://evil.example"}, 403},
		"another site's page, by its own claim": {open.URL, []string{"Sec-Fetch-Site", "cross-site"}, 403},
		"no token":                              {closed.URL, nil, 401},
		"a wrong token":                         {closed.URL, []string{"Authorization", "Bearer secre"}, 401},
		"another scheme":                        {closed.URL, []string{"Authorization", "Basic secret"}, 401},
		"the token":                             {closed.URL, []string{"Authorization", "Bearer secret", "Host", "webb.example"}, 404},
	} {
		if status, body := ask(t, "POST", test.at+"/v2/none", "{}", test.headers...); status != test.status || body["success"] != false || body["error"] == "" {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
	if status, body := ask(t, "GET", closed.URL+"/health", ""); status != 200 || body["status"] != "ok" || len(body) != 1 {
		t.Errorf("health: %d %v", status, body)
	}
}

func TestScrape(t *testing.T) {
	at, s := origin(t), server(t, "")
	status, body := ask(t, "POST", s.URL+"/v2/scrape", fmt.Sprintf(`{"url":%q,"headers":{"X-Key":"k"},"formats":["markdown",{"type":"links"}],"maxAge":0,"origin":"sdk"}`, at+"/a"))
	data, _ := body["data"].(object)
	metadata, _ := data["metadata"].(object)
	if status != 200 || body["success"] != true || data["markdown"] != "# A\n\nk" || metadata["statusCode"] != 200.0 || metadata["sourceURL"] != at+"/a" {
		t.Errorf("%d %v", status, body)
	}
	for request, want := range map[string]object{
		`{"url":"` + at + `/denied"}`:                    {"status": 422, "code": "refused", "statusCode": 403.0},
		`{"url":"` + at + `/none"}`:                      {"status": 422, "code": "not_found", "statusCode": 404.0},
		`{"url":"` + at + `/slow","timeout":1000}`:       {"status": 408, "code": "timeout"},
		`{"url":"http://localhost:1/"}`:                  {"status": 400, "code": "address_not_allowed"},
		`{"url":"` + at + `","formats":["summary"]}`:     {"status": 400, "code": "invalid_request"},
		`{"url":"` + at + `","actions":[]}`:              {"status": 400, "code": "invalid_request"},
		`{}`:                                             {"status": 400, "code": "invalid_request"},
		`[]`:                                             {"status": 400, "code": "invalid_request"},
		`{"url":"` + strings.Repeat("x", maxBody) + `"}`: {"status": 400, "code": "invalid_request"},
	} {
		status, body := ask(t, "POST", s.URL+"/v2/scrape", request)
		if status != want["status"] || body["success"] != false || body["code"] != want["code"] || body["statusCode"] != want["statusCode"] || body["error"] == "" {
			t.Errorf("%.80s: %d %v", request, status, body)
		}
	}
}

func TestMap(t *testing.T) {
	at, s := origin(t), server(t, "")
	status, body := ask(t, "POST", s.URL+"/v2/map", fmt.Sprintf(`{"url":%q,"search":"a","limit":2,"includeSubdomains":false}`, at))
	links, _ := body["links"].([]any)
	if status != 200 || len(links) != 2 || links[0].(object)["url"] != at+"/a" || links[0].(object)["title"] != "A" {
		t.Errorf("%d %v", status, body)
	}
	if status, body := ask(t, "POST", s.URL+"/v2/map", fmt.Sprintf(`{"url":%q,"timeout":1}`, at)); status != 400 {
		t.Errorf("%d %v", status, body)
	}
}

// ended waits for a job to end.
func ended(t *testing.T, url string) object {
	t.Helper()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); {
		status, body := ask(t, "GET", url, "")
		if status != 200 {
			t.Fatalf("%d %v", status, body)
		}
		if body["status"] != "scraping" {
			return body
		}
		if body["next"] == nil {
			t.Errorf("a job that runs has no next: %v", body)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the job does not end")
	return nil
}

func TestCrawl(t *testing.T) {
	at, s := origin(t), server(t, "")
	status, body := ask(t, "POST", s.URL+"/v2/crawl", fmt.Sprintf(`{"url":%q,"scrapeOptions":{"headers":{"X-Key":"k"}},"maxConcurrency":1}`, at))
	job, _ := body["url"].(string)
	if status != 200 || !strings.HasPrefix(job, s.URL+"/v2/crawl/") || !strings.HasSuffix(job, body["id"].(string)) {
		t.Fatalf("%d %v", status, body)
	}
	got := ended(t, job)
	if got["status"] != "completed" || got["completed"] != 4.0 || got["total"] != 5.0 || got["creditsUsed"] != 0.0 || got["completedAt"] == nil || got["expiresAt"] == nil {
		t.Errorf("%v", object{"status": got["status"], "completed": got["completed"], "total": got["total"]})
	}
	// The two large pages do not fit in one answer.
	pieces, documents := 0, 0
	for next := any(job); next != nil; pieces++ {
		_, piece := ask(t, "GET", next.(string), "")
		documents += len(piece["data"].([]any))
		next = piece["next"]
	}
	if pieces != 2 || documents != 4 {
		t.Errorf("%d documents in %d answers", documents, pieces)
	}
	_, unread := ask(t, "GET", job+"/errors", "")
	failures, blocked := unread["errors"].([]any), unread["robotsBlocked"].([]any)
	if len(failures) != 1 || failures[0].(object)["code"] != "refused" || failures[0].(object)["statusCode"] != 403.0 || len(blocked) != 1 || blocked[0] != at+"/private" {
		t.Errorf("%v", unread)
	}
	if status, body := ask(t, "DELETE", job, ""); status != 409 {
		t.Errorf("cancelling a job that ended: %d %v", status, body)
	}
	if status, _ := ask(t, "GET", strings.Replace(job, "/crawl/", "/batch/scrape/", 1), ""); status != 404 {
		t.Errorf("a crawl as a batch: %d", status)
	}
	if status, _ := ask(t, "GET", job+"?skip=-1", ""); status != 400 {
		t.Errorf("a wrong skip: %d", status)
	}
}

func TestAJobThatRuns(t *testing.T) {
	at, s := origin(t), server(t, "")
	_, body := ask(t, "POST", s.URL+"/v2/crawl", fmt.Sprintf(`{"url":%q,"scrapeOptions":{"headers":{"X-Key":"secret"}}}`, at+"/slow"))
	job := body["url"].(string)
	_, active := ask(t, "GET", s.URL+"/v2/crawl/active", "")
	text, _ := json.Marshal(active)
	if crawls := active["crawls"].([]any); len(crawls) != 1 || crawls[0].(object)["id"] != body["id"] || strings.Contains(string(text), "secret") || !strings.Contains(string(text), "X-Key") {
		t.Errorf("%s", text)
	}
	if status, body := ask(t, "DELETE", job, ""); status != 200 || body["status"] != "cancelled" {
		t.Errorf("%d %v", status, body)
	}
	if _, body := ask(t, "GET", job, ""); body["status"] != "cancelled" || body["next"] != nil {
		t.Errorf("%v", body)
	}
}

func TestBatch(t *testing.T) {
	at, s := origin(t), server(t, "")
	_, body := ask(t, "POST", s.URL+"/v2/batch/scrape", fmt.Sprintf(`{"urls":["%[1]s/a","%[1]s/none","x y"],"ignoreInvalidURLs":true,"formats":["html"]}`, at))
	if invalid := body["invalidURLs"].([]any); len(invalid) != 1 || invalid[0] != "x y" {
		t.Errorf("%v", body)
	}
	got := ended(t, body["url"].(string))
	data := got["data"].([]any)
	if got["status"] != "completed" || got["total"] != 2.0 || len(data) != 1 || data[0].(object)["html"] == nil {
		t.Errorf("%v", got)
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
