// Package apitest runs a webb server, and a page for it to watch, for the tests of what
// talks to one.
package apitest

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/api"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/crawls"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

// Token is what a server that is started with one takes.
const Token = "a-token-of-a-test"

// Server starts a server that knows the destination "team" and may read pages of this
// machine, and returns its address. Its language model is a model.Fake. It asks for a token
// if there is one. environ adds other destinations.
func Server(t testing.TB, token string, environ ...string) string {
	t.Helper()
	s := httptest.NewServer(start(t, token, environ).Handler())
	t.Cleanup(s.Close)
	return s.URL
}

// Operations are those of such a server's API, for what runs in the server itself.
func Operations(t testing.TB) http.Handler {
	t.Helper()
	s := start(t, "", nil)
	s.Handler()
	return s.Operations()
}

func start(t testing.TB, token string, environ []string) *api.Server {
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
	crawler := site.Crawler{Client: client, Reader: scrape.NewReader(client, &scrape.Fake{Client: client}), Model: &model.Fake{}}
	sender := notify.New(client, named)
	runner := crawls.Start(kept, crawler, named, sender, log)
	watcher := monitors.Start(kept, crawler, named, sender, log)
	t.Cleanup(func() {
		runner.Close()
		watcher.Close()
		kept.Close()
	})
	return &api.Server{Crawler: crawler, Crawls: runner, Monitors: watcher, Store: kept, Token: token, Log: log}
}

// A Site has one page, at every path but /missing.
type Site struct {
	URL string

	mu   sync.Mutex
	text string
}

// NewSite starts a site whose page is entitled Plans and says a text.
func NewSite(t testing.TB, text string) *Site {
	p := &Site{text: text}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>Plans</title><main><h1>Plans</h1><p>%s</p></main>", p.text)
	}))
	t.Cleanup(s.Close)
	p.URL = s.URL
	return p
}

// Write has the page say something else.
func (p *Site) Write(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text = text
}
