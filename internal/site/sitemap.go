package site

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html/charset"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/fetch"
)

// The limits of a site's sitemaps.
const (
	maxSitemaps   = 50
	maxSitemapped = 100_000
)

// sitemapped are the addresses the sitemaps list, and those of the sitemaps they name.
// A sitemap that cannot be read is passed over: links lead on without it.
func sitemapped(ctx context.Context, c *fetch.Client, from []string) ([]*url.URL, error) {
	var pages []*url.URL
	seen := map[string]bool{}
	for i := 0; i < len(from) && len(seen) < maxSitemaps && len(pages) < maxSitemapped; i++ {
		u, err := address.Parse(from[i])
		if err != nil || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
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

// parseSitemap reads one sitemap: the pages it lists, or the sitemaps an index names. A
// file of plain addresses is one too.
func parseSitemap(body []byte) (pages, sitemaps []string) {
	if bytes.HasPrefix(body, []byte("\x1f\x8b")) {
		if z, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			// What is cut short is read as far as it goes, as a long sitemap is.
			body, _ = io.ReadAll(io.LimitReader(z, 2*fetch.MaxBody))
		}
	}
	if text := bytes.TrimSpace(body); bytes.HasPrefix(text, []byte("http")) {
		return strings.Fields(string(text)), nil
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = false
	d.CharsetReader = charset.NewReaderLabel
	inside := ""
	for len(pages) < maxSitemapped {
		token, err := d.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "url", "sitemap":
			inside = start.Name.Local
		case "loc":
			// Images and videos of a page have a loc of their own, in another namespace.
			if start.Name.Space != "" && !strings.Contains(start.Name.Space, "sitemaps.org") && !strings.Contains(start.Name.Space, "google.com/schemas/sitemap/0.") {
				continue
			}
			var loc string
			if d.DecodeElement(&loc, &start) != nil {
				continue
			}
			if loc = strings.TrimSpace(loc); inside == "sitemap" {
				sitemaps = append(sitemaps, loc)
			} else if loc != "" {
				pages = append(pages, loc)
			}
		}
	}
	return pages, sitemaps
}
