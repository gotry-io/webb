package monitors

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
)

// A monitor with several ways out reads a page for the second time as for the first, and says
// so when a page came another way than what it is compared with.
func TestAPageThatComesAnotherWay(t *testing.T) {
	b := newBench(t, map[string]string{"/": "<p>Lamp: $20"})
	price, asked, most := "18 €", 0, 1000
	berlin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked++; asked > most {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>/</title><main><p>Lamp: %s</main>", price)
	}))
	defer berlin.Close()
	at, _ := url.Parse(berlin.URL)
	client := fetch.New(fetch.Options{Version: "1", Guard: &address.Guard{Hosts: []string{"127.0.0.1"}}, Clock: b.now, Proxies: fetch.Proxies{"berlin": at}})
	defer client.Close()
	b.crawler = site.Crawler{Client: client, Reader: scrape.NewReader(client, nil)}
	b.put("m", `{"urls": ["@/"], "schedule": "every 30m", "page": {"proxy": ["direct", "berlin"]}}`)
	b.want("the first check", b.comes("m"), "initial /")

	difference := func() (d compare.Difference, before, after compare.Content) {
		c, err := b.store.Change(t.Context(), b.seen)
		if err != nil {
			t.Fatal(err)
		}
		for text, into := range map[string]any{string(c.Difference): &d, string(c.Before): &before, string(c.After): &after} {
			if err := json.Unmarshal([]byte(text), into); err != nil {
				t.Fatal(err)
			}
		}
		return d, before, after
	}
	b.show(map[string]string{"/": "<p>Lamp: $22"})
	b.want("another price", b.comes("m"), "changed /")
	if d, before, after := difference(); d.Proxy != nil || before.Proxy != "direct" || after.Proxy != "direct" {
		t.Errorf("by the same way: %+v, from %+v to %+v", d.Proxy, before, after)
	}

	b.show(map[string]string{"/": "403"})
	b.want("another price by another way", b.comes("m"), "changed /")
	d, before, after := difference()
	if d.Proxy == nil || *d.Proxy != (compare.Proxies{Before: "direct", After: "berlin"}) || before.Proxy != "direct" || after.Proxy != "berlin" {
		t.Errorf("by another way: %+v, from %+v to %+v", d.Proxy, before, after)
	}
	if text := d.Text(1000); !strings.HasPrefix(text, "Read through berlin, and through direct before") {
		t.Errorf("a person is told %q", text)
	}
	if asked != 2 {
		t.Errorf("the page was asked for %d times by the second way, want a second read by it", asked)
	}
	price = "17 €"
	b.want("another price there", b.comes("m"), "changed /")
	if d, _, _ := difference(); d.Proxy != nil {
		t.Errorf("by the same way again: %+v", d.Proxy)
	}

	// When the way of the first read closes, no other makes the second one.
	b.show(map[string]string{"/": "<p>Lamp: $30"})
	price, most = "16 €", asked+1
	b.want("the way is closed to the second read", b.comes("m"), "")
	b.want("the page after that", b.stands("m"), "/ failed")
}
