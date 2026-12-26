package site

import (
	"context"
	"net/url"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/document"
)

// The limits of a site's sitemaps, and of all that a crawl takes note of.
const (
	maxSitemaps   = 50
	maxSitemapped = 100_000
	maxKnown      = 32 << 20 // bytes of the addresses together
)

// sitemapped are the addresses the sitemaps list, and those of the sitemaps they name.
// A sitemap that cannot be read is passed over: links lead on without it.
func sitemapped(ctx context.Context, from []string, get get) ([]*url.URL, error) {
	var pages []*url.URL
	seen, size := map[string]bool{}, 0
	for i := 0; i < len(from) && len(seen) < maxSitemaps && len(pages) < maxSitemapped; i++ {
		u, err := address.Parse(from[i])
		if err != nil || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		resp, err := get(ctx, u)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			continue
		}
		listed, more := parseSitemap(resp.Body)
		from = append(from, more...)
		for _, text := range listed {
			if to, err := address.Parse(text); err == nil && len(pages) < maxSitemapped && size+len(text) <= maxKnown {
				pages, size = append(pages, to), size+len(text)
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
