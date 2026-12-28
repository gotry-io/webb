package site

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A page can name any number of other hosts. Their robots.txt are asked for as their
// pages' turn comes, so the limit holds for them too, and beside the crawl's other pages.
func TestACrawlAsksNoMoreHostsThanItReadsPages(t *testing.T) {
	var asked atomic.Int64
	release := make(chan struct{})
	var others []string
	for range 12 {
		s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(s.Close)
		others = append(others, s.URL+"/a", s.URL+"/b")
	}
	f := newFake(t, map[string]string{"/robots.txt": "404", "/": links(append(others, "/last")...), "/last": links()})
	time.AfterFunc(200*time.Millisecond, func() { close(release) })
	read, _, err := run(t, f, "/", func(o *Options) { o.ExternalLinks, o.Limit, o.Concurrency = true, 4, 4 })
	if err != nil || len(read) != 1 || asked.Load() != 3*2 {
		t.Errorf("read %v, asked other hosts %d times, %v; want robots.txt and a page of each of 3", read, asked.Load(), err)
	}
}

// Each host can have as many rules as fit into what is read of its robots.txt, and a crawl can
// come to thousands of hosts.
func TestACrawlRemembersOnlySoManyRules(t *testing.T) {
	r := &crawl{start: parse(t, "https://example.com/"), robots: map[string]*Robots{}}
	r.learn("example.com", &Robots{rules: make([]rule, 10)})
	r.robots["asked.example"] = nil
	most := 0
	for i := range 100 {
		r.learn(fmt.Sprintf("%d.example", i), &Robots{rules: make([]rule, maxRules/20)})
		n := 0
		for _, robots := range r.robots {
			if robots != nil {
				n += len(robots.rules)
			}
		}
		most = max(most, n)
	}
	_, asked := r.robots["asked.example"]
	if most > maxRules+10 || most < maxRules/2 || r.robots["example.com"] == nil || r.robots["99.example"] == nil || !asked {
		t.Errorf("%d rules were kept at most, and of the hosts %d", most, len(r.robots))
	}
}

// A long robots.txt takes a while to be held against many addresses, and a crawl that is
// ended does not finish that first.
func TestACrawlEndsAmongTheRulesOfASite(t *testing.T) {
	f := newFake(t, map[string]string{
		"/robots.txt": "User-agent: *\nDisallow: /private", "/": links(),
		"/sitemap.xml": "<urlset><url><loc>@/private/a</loc></url><url><loc>@/private/b</loc></url></urlset>",
	})
	o := Defaults()
	if err := o.Compile(); err != nil {
		t.Fatal(err)
	}
	c, _ := crawler()
	ctx, cancel := context.WithCancel(t.Context())
	m := &memory{stop: func(Result) error { cancel(); return nil }}
	if err := c.Crawl(ctx, parse(t, f.URL), o, nil, m); !errors.Is(err, context.Canceled) || len(m.results) != 1 {
		t.Errorf("%v after %d pages, want canceled after the first", err, len(m.results))
	}
}

// The addresses that a crawl knows have a size together, however long a page or a sitemap
// makes each.
func TestACrawlTakesSoManyAddresses(t *testing.T) {
	var links []Target
	sitemaps := map[string]string{"/1.xml": "<urlset>", "/2.xml": "<urlset>"} // each no longer than an answer may be
	for i := range 40 {
		at := fmt.Sprintf("https://a.example/%s/%d", strings.Repeat("a", 1<<20), i)
		links = append(links, Target{URL: at})
		sitemaps[fmt.Sprintf("/%d.xml", 1+i%2)] += "<url><loc>" + at + "</loc></url>"
	}
	f := newFake(t, sitemaps)
	c, _ := crawler()
	asks := &crawl{Crawler: c}
	listed, err := sitemapped(t.Context(), []string{f.URL + "/1.xml", f.URL + "/2.xml"}, asks.get)
	if err != nil || len(listed) != 31 {
		t.Errorf("%d addresses of 1 MB were taken of a sitemap, %v; want 31", len(listed), err)
	}
	r := &crawl{Options: Defaults(), start: parse(t, "https://a.example/"), hosts: []string{"a.example"}, seen: map[string]bool{}}
	if fresh := r.fresh(links); len(fresh) != 31 {
		t.Errorf("%d of a page's links were taken, want 31", len(fresh))
	}
	if fresh := r.fresh([]Target{{URL: "https://a.example/short"}}); len(fresh) != 1 {
		t.Error("a short address has no room beside them")
	}
}
