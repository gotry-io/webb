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

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/store"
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
	environ = append(environ, "XDG_DATA_HOME="+t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	log, ended := &record{}, make(chan struct{})
	var status int
	go func() {
		defer close(ended)
		status = run(ctx, append([]string{"serve", "--listen", "127.0.0.1:0"}, options...), io.Discard, log, environ)
	}()
	stop = func() int {
		cancel()
		<-ended
		return status
	}
	t.Cleanup(func() { stop() }) // before its directory is removed, in which it writes until then
	for range 1000 {
		if found := listens.FindStringSubmatch(log.String()); found != nil {
			return found[1], log, stop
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

// An assistant that knows the server's address and its token has all the tools, and the
// monitors are the server's own.
func TestServeAssistants(t *testing.T) {
	const token = "a secret of 16 c"
	at, log, stop := serving(t, token, "--allow-host", "127.0.0.1")
	ask := func(token, message string) (int, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, at+"/mcp", strings.NewReader(message))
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
	call := func(tool, arguments string) string {
		t.Helper()
		status, text := ask(token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+arguments+`}}`)
		if status != http.StatusOK {
			t.Errorf("%s: %d %s", tool, status, text)
		}
		return text
	}
	if status, body := ask("guess", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); status != http.StatusUnauthorized {
		t.Errorf("a wrong token: %d %s", status, body)
	}
	if _, body := ask(token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); strings.Count(body, `"inputSchema"`) != 8 {
		t.Errorf("the tools: %s", body)
	}
	site := origin(t)
	if text := call("scrape", `{"url":"`+site+`/docs/a"}`); !strings.Contains(text, "# /docs/a") {
		t.Errorf("a page: %s", text)
	}
	if text := call("crawl", `{"url":"`+site+`","limit":2}`); !strings.Contains(text, "The crawl has ended") {
		t.Errorf("a crawl: %s", text)
	}
	if text := call("scrape", `{"url":"http://10.0.0.1/"}`); !strings.Contains(text, "address_not_allowed") {
		t.Errorf("an address the server may not read: %s", text)
	}
	if text := call("write_monitor", `{"name":"a","urls":["`+site+`/docs/a"],"schedule":"every 720h","notify":["team"]}`); !strings.Contains(text, "a: created. The check found 1 page: 1 new.") {
		t.Errorf("a monitor: %s", text)
	}
	if text := call("list_monitors", `{}`); !strings.Contains(text, "1 monitor. Destinations that notify can name: team (ntfy).") {
		t.Errorf("the monitors: %s", text)
	}
	if status := stop(); status != done || strings.Contains(log.String(), "secret") || strings.Contains(log.String(), "level=ERROR") {
		t.Errorf("%d, %s", status, log)
	}
}

// What keeps a server from starting is said with what helps.
func TestServeTwice(t *testing.T) {
	at, _, _ := servingWith(t, nil)
	address, directory := strings.TrimPrefix(at, "http://"), t.TempDir()
	starting := func(options ...string) string {
		var errs bytes.Buffer
		run(t.Context(), append([]string{"serve"}, options...), io.Discard, &errs, nil)
		return errs.String()
	}
	if got := starting("--listen", address, "--data", directory); got != "webb: another program answers at "+address+" already; --listen names another address\n" {
		t.Errorf("an address that is taken: %q", got)
	}
	s, err := store.Open(directory, clock.System{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := starting("--listen", "127.0.0.1:0", "--data", directory); !strings.HasSuffix(got, "another webb is using it; stop that one, or give this one a directory of its own with --data\n") {
		t.Errorf("a data directory that is in use: %q", got)
	}
}

func TestAWrongToken(t *testing.T) {
	at, _, _ := serving(t, "a secret of 16 c")
	for token, want := range map[string]string{
		"":                 "The server's token is read from WEBB_TOKEN, which is not set here.\n",
		"another of 16 ch": "The token in WEBB_TOKEN is not the one this server was started with.\n",
	} {
		var errs bytes.Buffer
		if status := run(t.Context(), []string{"monitor", "list", "--server", at}, io.Discard, &errs, []string{"WEBB_TOKEN=" + token}); status != failed || !strings.HasSuffix(errs.String(), "\n"+want) || strings.Contains(errs.String(), "of 16") {
			t.Errorf("%q: %q, %d", token, errs.String(), status)
		}
	}
}
