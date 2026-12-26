package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// A record is what a server writes while it is read.
type record struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (r *record) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.Write(p)
}

func (r *record) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.String()
}

var listens = regexp.MustCompile(`address=(http://\S+)`)

// serving runs a server until stop, which returns its exit status.
func serving(t *testing.T, token string, options ...string) (at string, log *record, stop func() int) {
	t.Helper()
	return servingWith(t, []string{"WEBB_TOKEN=" + token, "WEBB_NOTIFY_TEAM=ntfy://ntfy.example/topic"}, options...)
}

// servingWith runs a server in an environment.
func servingWith(t *testing.T, environ []string, options ...string) (at string, log *record, stop func() int) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	log, ended := &record{}, make(chan int, 1)
	environ = append(environ, "XDG_DATA_HOME="+t.TempDir())
	go func() {
		ended <- run(ctx, append([]string{"serve", "--listen", "127.0.0.1:0"}, options...), io.Discard, log, environ)
	}()
	for range 1000 {
		if found := listens.FindStringSubmatch(log.String()); found != nil {
			return found[1], log, func() int {
				cancel()
				return <-ended
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the server does not listen: %s", log)
	return "", nil, nil
}

func TestServe(t *testing.T) {
	at, log, stop := serving(t, "a secret of 16 c", "--allow-host", "allowed.example")
	ask := func(token string) (int, string) {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, at+"/v1/scrape", strings.NewReader(`{"url":"`+at+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if status, body := ask("guess"); status != http.StatusUnauthorized {
		t.Errorf("a wrong token: %d %s", status, body)
	}
	// Its own address is one of this machine.
	if status, body := ask("a secret of 16 c"); status != http.StatusBadRequest || !strings.Contains(body, "address_not_allowed") {
		t.Errorf("%d %s", status, body)
	}
	if status := stop(); status != done || !strings.Contains(log.String(), "webb stops") || strings.Contains(log.String(), "secret") {
		t.Errorf("%d, %s", status, log)
	}
}

// A page's values are the same text in the answer to a request and among a crawl's pages.
func TestServeValues(t *testing.T) {
	at, _, stop := serving(t, "", "--allow-private")
	ask := func(method, path, body string) string {
		r, err := http.NewRequestWithContext(t.Context(), method, at+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		return string(text)
	}
	const rules = `"fields": {"title": "h1", "none": "h2", "at": "main a@href"}, "entries": {"selector": "a", "key": "to", "fields": {"to": "@href", "a": {}}}`
	site := origin(t)
	want := strings.ReplaceAll(`"fields":{"at":"@/docs/a","none":null,"title":"Home"},"entries":[{"a":"A","to":"@/docs/a"},{"a":"Docs","to":"@/docs/"},{"a":"M","to":"@/missing"},{"a":"L","to":"@/list?page=2"}]}`, "@", site)
	if got := ask("POST", "/v1/scrape", `{"url": "`+site+`", `+rules+`}`); !strings.Contains(got, want) || strings.Contains(got, "markdown") {
		t.Errorf("a page: %s, want %s and no Markdown", got, want)
	}
	var crawl struct{ ID, State string }
	started := ask("POST", "/v1/crawls", `{"url": "`+site+`", "limit": 1, "page": {`+rules+`}}`)
	for i := 0; crawl.State != "completed"; i++ {
		if err := json.Unmarshal([]byte(started), &crawl); err != nil || i == 1000 {
			t.Fatalf("%s, %v", started, err)
		}
		time.Sleep(5 * time.Millisecond)
		started = ask("GET", "/v1/crawls/"+crawl.ID, "")
	}
	if got := ask("GET", "/v1/crawls/"+crawl.ID+"/pages", ""); !strings.Contains(got, want) || strings.Contains(got, "markdown") {
		t.Errorf("a crawl's page: %s, want %s and no Markdown", got, want)
	}
	stop()
}
