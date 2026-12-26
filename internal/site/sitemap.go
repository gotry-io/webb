package site

import (
	"context"
	"net/url"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/document"
	"github.com/gotry-io/webb/internal/fetch"
)

// The limits of a site's sitemaps.
const (
	maxSitemaps   = 50
	maxSitemapped = 100_000
)

// sitemapped are the addresses the sitemaps list, and those of the sitemaps they name.
// A sitemap that cannot be read is passed over: links lead on without it. delay is what the
// site asks for before each.
func sitemapped(ctx context.Context, c *fetch.Client, from []string, delay time.Duration) ([]*url.URL, error) {
	var pages []*url.URL
	seen := map[string]bool{}
	for i := 0; i < len(from) && len(seen) < maxSitemaps && len(pages) < maxSitemapped; i++ {
		u, err := address.Parse(from[i])
		if err != nil || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		if err := c.Clock().Sleep(ctx, delay); err != nil {
			return nil, err
		}
		resp, err := c.Get(ctx, fetch.Request{URL: u})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			continue
		}
		listed, more := parseSitemap(resp.Body)
		from = append(from, more...)
		for _, text := range listed {
			if to, err := address.Parse(text); err == nil && len(pages) < maxSitemapped {
				pages = append(pages, to)
			}
		}
	}
	return pages, nil
}

// parseSitemap reads one sitemap, as far as it goes: the pages it lists, or the sitemaps
// an index names.
func parseSitemap(body []byte) (pages, sitemaps []string) {
	places, _ := document.SitemapOf(body)
	for _, p := range places {
		if p.Sitemap {
			sitemaps = append(sitemaps, p.URL)
		} else {
			pages = append(pages, p.URL)
		}
	}
	return pages, sitemaps
}
