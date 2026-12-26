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

// MapOptions say which addresses of a site are listed.
type MapOptions struct {
	Search      string
	Limit       int
	Sitemap     string
	Subdomains  bool
	IgnoreQuery bool
}

// MapDefaults are the options of a map that names none.
func MapDefaults() MapOptions {
	return MapOptions{Limit: 5000, Sitemap: Include, Subdomains: true, IgnoreQuery: true}
}

// Check checks the options whole.
func (o MapOptions) Check() error {
	switch {
	case o.Limit < 1 || o.Limit > maxSitemapped:
		return failure.New(failure.InvalidRequest, "limit: %d is not between 1 and %d", o.Limit, maxSitemapped)
	case o.Sitemap != Include && o.Sitemap != Only && o.Sitemap != Skip:
		return failure.New(failure.InvalidRequest, "sitemap: %q is not include, only or skip", o.Sitemap)
	}
	return nil
}

// A Link is one address of a site.
type Link struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// Map lists a site's addresses from its sitemaps and its start page.
func (c Crawler) Map(ctx context.Context, start *url.URL, o MapOptions) ([]Link, error) {
	r := &crawl{Crawler: c, Options: Options{Subdomains: o.Subdomains, EntireDomain: true, IgnoreQuery: o.IgnoreQuery},
		start: start, hosts: []string{bare(start.Host)}, robots: map[string]*Robots{}}
	var page *scrape.Page
	var err error
	links := []Link{{URL: start.String()}}
	if o.Sitemap != Only {
		read := scrape.Defaults()
		read.Formats, read.OnlyMainContent = []string{scrape.RawHTML}, false
		if err := read.Compile(); err != nil {
			return nil, err
		}
		if page, err = c.Reader.Read(ctx, start, read); page != nil {
			links[0].Title = page.Metadata.Title
			if to, err := address.Parse(page.Metadata.URL); err == nil && r.external(to) {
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
		pages, err := sitemapped(ctx, c.Client, r.sitemaps())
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
	return search(r.unique(links), o), nil
}

// unique are the links that belong to the site, each page once, with a title if any of
// its links has one.
func (r *crawl) unique(links []Link) []Link {
	var out []Link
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
func search(links []Link, o MapOptions) []Link {
	if words := strings.Fields(strings.ToLower(o.Search)); len(words) > 0 {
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
	return links[:min(len(links), o.Limit)]
}
