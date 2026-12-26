package site

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// A Link is one address of a site.
type Link struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// A Listing is what a map found. Its JSON is the API's.
type Listing struct {
	Links []Link `json:"links"`
	Left  int    `json:"left"` // how many more there are than the limit allows
}

// Map lists a site's addresses from its sitemaps and its start page, with options that
// were compiled.
func (c Crawler) Map(ctx context.Context, start *url.URL, o MapOptions) (*Listing, error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	r := &crawl{Crawler: c, Options: Options{Choice: o.Choice}, start: start, hosts: []string{bare(start.Host)}, robots: map[string]*Robots{}}
	var page *scrape.Page
	var err error
	links := []Link{{URL: start.String()}}
	if o.Sitemap != Only {
		read := scrape.Defaults()
		read.Formats, read.Content = []string{scrape.Raw}, scrape.All
		if err := read.Compile(); err != nil {
			return nil, err
		}
		if page, err = c.Reader.Read(ctx, start.String(), read); page != nil {
			links[0].Title = page.Title
			if to, err := address.Parse(page.FinalURL); err == nil && r.external(to) {
				r.hosts = append(r.hosts, bare(to.Host))
			}
		}
		if ctx.Err() != nil {
			return nil, err
		}
	}
	if o.Sitemap != Skip {
		if robots, err := c.robotsOf(ctx, start); err == nil {
			r.robots[start.Host] = robots
		}
		pages, err := sitemapped(ctx, c.Client, r.sitemaps(), 0)
		if err != nil {
			return nil, failure.New(failure.Timeout, "the sitemaps of %s took longer than allowed", start.Host)
		}
		for _, u := range pages {
			links = append(links, Link{URL: u.String()})
		}
	}
	if err != nil && len(links) == 1 {
		return nil, err
	}
	if page != nil {
		for _, a := range page.Anchors {
			links = append(links, Link{URL: a.URL, Title: a.Text})
		}
	}
	links = search(r.unique(links), o.Search)
	shown := min(len(links), o.Limit)
	return &Listing{Links: links[:shown:shown], Left: len(links) - shown}, nil
}

// unique are the links that belong to the site, each page once, with a title if any of
// its links has one.
func (r *crawl) unique(links []Link) []Link {
	out := []Link{}
	at := map[string]int{}
	for _, l := range links {
		u, err := address.Parse(l.URL)
		if err != nil || !r.belongs(u) {
			continue
		}
		u.Fragment = ""
		if r.IgnoreQuery {
			u.RawQuery = ""
		}
		key := Key(u, r.IgnoreQuery)
		if i, known := at[key]; known {
			out[i].Title = cmp.Or(out[i].Title, l.Title)
			continue
		}
		at[key] = len(out)
		out = append(out, Link{URL: u.String(), Title: l.Title})
	}
	return out
}

// search keeps the links that hold a word asked for, those that hold the most first.
func search(links []Link, what string) []Link {
	if words := strings.Fields(strings.ToLower(what)); len(words) > 0 {
		held := map[string]int{}
		for _, l := range links {
			text := strings.ToLower(l.URL + " " + l.Title)
			for _, w := range words {
				if strings.Contains(text, w) {
					held[l.URL]++
				}
			}
		}
		links = slices.DeleteFunc(links, func(l Link) bool { return held[l.URL] == 0 })
		slices.SortStableFunc(links, func(a, b Link) int { return held[b.URL] - held[a.URL] })
	}
	return links
}
