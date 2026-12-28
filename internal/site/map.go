package site

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// A Listing is what a map found. Its JSON is the API's.
type Listing struct {
	Links []content.Link `json:"links"` // each with what a link to it says, and the start page with its title
	Left  int            `json:"left"`  // how many more there are than the limit allows

	// Outside is how many other pages of the host the start page links to that only the
	// scope leaves out.
	Outside int `json:"-"`
}

// Map lists a site's addresses from its sitemaps and its start page, with options that
// were compiled.
func (c Crawler) Map(ctx context.Context, start *url.URL, o MapOptions) (*Listing, error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	r := &crawl{Crawler: c, Options: Options{Choice: o.Choice}, start: start, hosts: []string{bare(start.Host)}, robots: map[string]*Robots{}}
	var page *scrape.Page
	var err error
	links := []content.Link{{URL: start.String()}}
	if o.Sitemap != Only {
		read := scrape.Defaults()
		read.Formats, read.Content = []string{scrape.Raw}, scrape.All
		if err := read.Compile(); err != nil {
			return nil, err
		}
		if page, err = c.Reader.Read(ctx, start.String(), read); page != nil {
			links[0].Text = page.Title
			if to, err := address.Parse(page.FinalURL); err == nil && r.external(to) {
				r.hosts = append(r.hosts, bare(to.Host))
			}
		}
		if ctx.Err() != nil {
			return nil, err
		}
	}
	if o.Sitemap != Skip {
		if robots, err := robotsOf(ctx, start, r.get); err == nil {
			r.robots[start.Host] = robots
		}
		pages, err := sitemapped(ctx, r.sitemaps(), r.get)
		if err != nil {
			return nil, failure.New(failure.Timeout, "the sitemaps of %s took longer than allowed", start.Host)
		}
		for _, u := range pages {
			links = append(links, content.Link{URL: u.String()})
		}
	}
	if err != nil && len(r.unique(links[1:])) == 0 {
		return nil, err
	}
	if failure.Is(err, failure.NotFound) {
		links = links[1:] // which a mistyped address is none of
	}
	outside := 0
	if page != nil {
		links = append(links, page.Anchors...)
		for _, a := range page.Anchors {
			outside += r.outside([]Target{{URL: a.URL}})
		}
	}
	links = search(r.unique(links), o.Search)
	shown := min(len(links), o.Limit)
	return &Listing{Links: links[:shown:shown], Left: len(links) - shown, Outside: outside}, nil
}

// unique are the links that belong to the site, each page once, with what the first of
// its links that says anything says.
func (r *crawl) unique(links []content.Link) []content.Link {
	out := []content.Link{}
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
			out[i].Text = cmp.Or(out[i].Text, l.Text)
			continue
		}
		at[key] = len(out)
		out = append(out, content.Link{URL: u.String(), Text: l.Text})
	}
	return out
}

// search keeps the links that hold a word asked for, those that hold the most first.
func search(links []content.Link, what string) []content.Link {
	if words := strings.Fields(strings.ToLower(what)); len(words) > 0 {
		held := map[string]int{}
		for _, l := range links {
			text := strings.ToLower(l.URL + " " + l.Text)
			for _, w := range words {
				if strings.Contains(text, w) {
					held[l.URL]++
				}
			}
		}
		links = slices.DeleteFunc(links, func(l content.Link) bool { return held[l.URL] == 0 })
		slices.SortStableFunc(links, func(a, b content.Link) int { return held[b.URL] - held[a.URL] })
	}
	return links
}
