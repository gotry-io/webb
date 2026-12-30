package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/apitest"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

func connect(t *testing.T, server, token string) *Client {
	t.Helper()
	c, err := New(Options{Server: server, Token: token, Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// A server is asked in the same words from outside and from within.
func TestAMonitor(t *testing.T) {
	t.Run("from outside", func(t *testing.T) { aMonitor(t, connect(t, apitest.Server(t, apitest.Token), apitest.Token)) })
	t.Run("from within", func(t *testing.T) { aMonitor(t, Within(apitest.Operations(t), clock.System{})) })
}

func aMonitor(t *testing.T, c *Client) {
	p, ctx := apitest.NewSite(t, "one"), t.Context()
	definition := []byte(fmt.Sprintf(`{"urls": ["%s/", "%[1]s/missing"], "schedule": "every 720h", "notify": ["team"], "notify_when": ["page has 'three'"]}`, p.URL))
	if m, err := c.Try(ctx, "plans", definition, false); err != nil || m.Outcome != Created || m.Name != "plans" {
		t.Fatalf("%+v, %v", m, err)
	}
	if m, err := c.Try(ctx, "plans", definition, true); err != nil || m.Reading == nil || m.Reading.Title != "Plans" || !strings.Contains(m.Reading.Content.Markdown, "one") || len(m.Reading.Conditions) != 1 {
		t.Fatalf("%+v, %v", m, err)
	}
	if all, err := c.Monitors(ctx); err != nil || len(all) != 0 {
		t.Fatalf("a trial wrote a monitor: %v, %v", all, err)
	}
	m, err := c.Write(ctx, "plans", definition)
	if err != nil || m.Outcome != Created || !strings.Contains(string(m.Definition), `"schedule":"every 720h"`) || strings.Contains(string(m.Definition), "state") {
		t.Fatalf("%+v, %v", m, err)
	}
	first, found, err := c.Wait(ctx, "plans", time.Time{}, "")
	if err != nil || len(found) != 1 || found[0].Kind != "initial" || first.PageCounts["new"] != 1 || first.PageCounts["failed"] != 1 || !strings.Contains(string(first.Raw), `"started_at"`) {
		t.Fatalf("%+v, %v", first, err)
	}
	if m, err := c.Monitor(ctx, "plans"); err != nil || !c.Due(m, time.Time{}) || c.Due(m, m.CheckedAt) {
		t.Errorf("a check that has ended by now followed too, and none does after it: %+v, %v", m, err)
	}
	if one, err := c.Change(ctx, found[0].ID); err != nil || one.URL != p.URL+"/" || one.After == nil || !strings.Contains(one.After.Markdown, "one") {
		t.Fatalf("%+v, %v", one, err)
	}
	if one, err := c.Change(ctx, "0"); !failure.Is(err, "unknown_change") {
		t.Errorf("a change that is none: %+v, %v", one, err)
	}
	p.Write("two")
	if k, found, err := c.Check(ctx, "plans"); err != nil || len(found) != 1 || found[0].Kind != "changed" || k.PageCounts["changed"] != 1 || !k.StartedAt.After(first.StartedAt) {
		t.Fatalf("%+v, %v", k, err)
	}
	pages, err := c.Pages(ctx, "plans")
	if err != nil || len(pages) != 2 {
		t.Fatalf("%+v, %v", pages, err)
	}
	for _, page := range pages {
		if missing := strings.HasSuffix(page.URL, "/missing"); missing != failure.Is(page.Error, failure.NotFound) || missing != (page.Title == "") {
			t.Errorf("%+v", page)
		}
	}

	changes, next, err := c.Changes(ctx, Query{Last: 1})
	if err != nil || len(changes) != 1 || changes[0].Kind != "changed" || changes[0].Difference == nil || changes[0].ID != next || !changes[0].HeldBack || len(changes[0].Conditions) != 1 || changes[0].Title != "Plans" {
		t.Fatalf("%+v, %q, %v", changes, next, err)
	}
	if none, again, err := c.Changes(ctx, Query{Monitor: "plans", Cursor: next}); err != nil || len(none) != 0 || again != next {
		t.Errorf("%v, %q, %v", none, again, err)
	}
	if all, _, err := c.Changes(ctx, Query{}); err != nil || len(all) != 2 || all[0].Kind != "initial" {
		t.Errorf("%v, %v", all, err)
	}

	if m, err := c.Pause(ctx, "plans"); err != nil || m.State != Paused {
		t.Errorf("%+v, %v", m, err)
	}
	if _, _, err := c.Check(ctx, "plans"); !failure.Is(err, Paused) {
		t.Errorf("checking a monitor that is paused: %v", err)
	}
	if _, _, err := c.Wait(ctx, "plans", time.Now().Add(time.Hour), ""); !failure.Is(err, Paused) {
		t.Errorf("waiting for one that is paused: %v", err)
	}
	if m, err := c.Resume(ctx, "plans"); err != nil || m.State == Paused {
		t.Errorf("%+v, %v", m, err)
	}
	if err := c.Delete(ctx, "plans"); err != nil {
		t.Error(err)
	}
	if _, err := c.Monitor(ctx, "plans"); !failure.Is(err, "unknown_monitor") {
		t.Errorf("a monitor that is none: %v", err)
	}
}

func TestAllPartsOfAListAreRead(t *testing.T) {
	c := connect(t, apitest.Server(t, ""), "")
	for i := range 101 {
		if _, err := c.Write(t.Context(), fmt.Sprintf("m%03d", i), []byte(`{"urls": ["http://127.0.0.1:1/"], "schedule": "every 720h"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if all, err := c.Monitors(t.Context()); err != nil || len(all) != 101 || all[100].Name != "m100" {
		t.Errorf("%d monitors, %v", len(all), err)
	}
}

func TestFailuresAreTheServers(t *testing.T) {
	at := apitest.Server(t, apitest.Token)
	c := connect(t, at, apitest.Token)
	if _, err := c.Write(t.Context(), "a", []byte(`{"urls": ["https://example.com/"], "schedule": "sometimes"}`)); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "schedule") {
		t.Errorf("%v", err)
	}
	for _, name := range []string{"a/b", "a?b", "..", "ä", ""} {
		if _, err := c.Monitor(t.Context(), name); failure.Of(err) == nil {
			t.Errorf("a monitor named %q: %v", name, err)
		}
	}
	if _, err := connect(t, at, "another").Monitors(t.Context()); !failure.Is(err, "unauthorized") {
		t.Errorf("a wrong token: %v", err)
	}
}

func TestTheAddressOfAServer(t *testing.T) {
	for _, at := range []string{"", "localhost:9322", "webb.example.com", "ftp://example.com", "http://", "http://user:password@example.com", "http://example.com/?a=1"} {
		if _, err := New(Options{Server: at}); !failure.Is(err, failure.InvalidRequest) || strings.Contains(err.Error(), "password") {
			t.Errorf("%q: %v", at, err)
		}
	}
	if _, err := New(Options{Server: Default}); err != nil {
		t.Error(err)
	}
}

// A token is sent with each request, and goes to no place where others can read it.
func TestATokenThatOthersCanRead(t *testing.T) {
	const token = "0123456789abcdef"
	for at, sent := range map[string]bool{
		"http://webb.example.com":       false,
		"http://203.0.113.7:9322":       false,
		"https://webb.example.com":      true,
		"http://localhost:9322":         true,
		"http://10.0.0.5:9322":          true,
		"http://[fd12:3456::1]:9322":    true,
		"http://webb:9322":              true, // a container beside it
		"http://webb.home.arpa/behind/": true,
	} {
		_, err := New(Options{Server: at, Token: token})
		if (err == nil) != sent {
			t.Errorf("%s: %v", at, err)
		}
		if !sent && (!failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "https") || !strings.Contains(err.Error(), "ssh -L") || strings.Contains(err.Error(), token)) {
			t.Errorf("%s: it does not say what to do: %v", at, err)
		}
		if _, err := New(Options{Server: at}); err != nil {
			t.Errorf("%s without a token: %v", at, err)
		}
	}
}

func TestAServerThatIsNone(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a redirect was followed, with %q", r.Header.Get("Authorization"))
	}))
	defer elsewhere.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/moved/"):
			http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
		case strings.HasPrefix(r.URL.Path, "/page/"):
			io.WriteString(w, "<h1>Welcome</h1>")
		case strings.HasPrefix(r.URL.Path, "/other/"):
			io.WriteString(w, `{"monitors": 3, "name": 4}`)
		case strings.HasPrefix(r.URL.Path, "/behind/a/proxy/"):
			io.WriteString(w, `{"monitors": [{"name": "a", "news": 1}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	for _, path := range []string{"", "/moved", "/page", "/other"} {
		c := connect(t, s.URL+path, "secret")
		_, err := c.Monitors(t.Context())
		if u, ok := errors.AsType[*Unreachable](err); !ok || !strings.Contains(u.Error(), s.URL+path) || strings.Contains(u.Error(), "secret") {
			t.Errorf("%s: %v", path, err)
		}
		if _, err := c.Monitor(t.Context(), "a"); err == nil {
			t.Errorf("%s: a monitor was found", path)
		}
	}
	if all, err := connect(t, s.URL+"/behind/a/proxy/", "").Monitors(t.Context()); err != nil || len(all) != 1 || !strings.Contains(string(all[0].Raw), `"news"`) {
		t.Errorf("below a path: %+v, %v", all, err)
	}
	c := connect(t, "http://127.0.0.1:1", "")
	_, err := c.Monitors(t.Context())
	if u, ok := errors.AsType[*Unreachable](err); !ok || !strings.HasPrefix(u.Error(), "no webb server answers at http://127.0.0.1:1: ") {
		t.Errorf("nothing listens: %v", err)
	}
	ended, stop := context.WithCancel(t.Context())
	stop()
	if _, err := c.Monitors(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("nobody waits: %v", err)
	}
}

// Half a picture is none.
func TestAPictureThatIsCutShort(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", "100")
		fmt.Fprint(w, "half")
	}))
	t.Cleanup(s.Close)
	var gone *Unreachable
	if data, _, err := connect(t, s.URL, "").Picture(t.Context(), "1"); !errors.As(err, &gone) || data != nil {
		t.Errorf("%q, %v, want that the server is not to be reached", data, err)
	}
}
