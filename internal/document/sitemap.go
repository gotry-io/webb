package document

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"github.com/gotry-io/webb/internal/failure"
)

// The limits of one sitemap. The protocol's own are 50 MB and 50,000 addresses.
const (
	maxSitemap = 64 << 20
	maxPlaces  = 100_000
)

// A Place is an address that a sitemap lists.
type Place struct {
	URL      string
	Modified string // when its page changed, as the sitemap writes it, if it does
	Sitemap  bool   // it is another sitemap's
}

// ErrNoSitemap says that a text is no sitemap.
var ErrNoSitemap = errors.New("it is no sitemap")

// SitemapOf are the places a sitemap lists, in its order: a sitemap of pages, an index
// of sitemaps, or a file of plain addresses, each packed with gzip or not. One that
// cannot be read to its end is given as far as it goes, beside the failure.
func SitemapOf(body []byte) ([]Place, error) {
	var failed error
	if bytes.HasPrefix(body, []byte("\x1f\x8b")) {
		z, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, brokenSitemap(err)
		}
		if body, err = io.ReadAll(io.LimitReader(z, maxSitemap+1)); err != nil {
			failed = brokenSitemap(err)
		} else if len(body) > maxSitemap {
			failed = failure.New(failure.TooLarge, "the sitemap unpacks to more than %d MB", maxSitemap>>20)
		}
	}
	body = bytes.TrimSpace(body)
	list := urlSet
	if bytes.HasPrefix(body, []byte("http")) {
		list = addressList
	}
	places, err := list(body)
	if failed != nil {
		err = failed
	}
	return places, err
}

func brokenSitemap(err error) error {
	if f := failure.Of(err); f != nil {
		return f // it is too large
	}
	return failure.New(failure.UnsupportedType, "the sitemap cannot be read: %w", err)
}

func tooManyPlaces() error {
	return failure.New(failure.TooLarge, "the sitemap lists more than %d addresses", maxPlaces)
}

// addressList reads a file of addresses with white space between them.
func addressList(body []byte) ([]Place, error) {
	var places []Place
	for text := range strings.FieldsSeq(string(body)) {
		if !strings.HasPrefix(text, "http://") && !strings.HasPrefix(text, "https://") {
			return places, ErrNoSitemap
		}
		if len(places) == maxPlaces {
			return places, tooManyPlaces()
		}
		places = append(places, Place{URL: text})
	}
	return places, nil
}

func urlSet(body []byte) ([]Place, error) {
	d := decoder(bytes.NewReader(body))
	d.Strict = false
	var (
		places []Place
		at     Place // the one being read
		root   bool
		open   int // elements within the root
	)
	for {
		token, err := d.Token()
		switch {
		case errors.Is(err, io.EOF) && root:
			return places, nil
		case err != nil && !root:
			return nil, ErrNoSitemap
		case err != nil:
			if at.URL != "" {
				places = append(places, at)
			}
			return places, brokenSitemap(err)
		}
		switch e := token.(type) {
		case xml.StartElement:
			if !root {
				if e.Name.Local != "urlset" && e.Name.Local != "sitemapindex" {
					return nil, ErrNoSitemap
				}
				root = true
				continue
			}
			if open++; open > maxDepth {
				return places, tooDeep()
			}
			// Images and videos of a page have a loc of their own, in another namespace.
			if !ofSitemaps(e.Name.Space) {
				continue
			}
			var into *string
			switch e.Name.Local {
			case "url", "sitemap":
				at = Place{Sitemap: e.Name.Local == "sitemap"}
			case "loc":
				into = &at.URL
			case "lastmod":
				into = &at.Modified
			}
			if into == nil {
				continue
			}
			if err := d.DecodeElement(into, &e); err != nil {
				return places, brokenSitemap(err)
			}
			open-- // it is read to its end
			*into = strings.TrimSpace(*into)
		case xml.EndElement:
			open--
			if (e.Name.Local == "url" || e.Name.Local == "sitemap") && at.URL != "" {
				if len(places) == maxPlaces {
					return places, tooManyPlaces()
				}
				places = append(places, at)
				at = Place{}
			}
		}
	}
}

// ofSitemaps reports whether a namespace is that of sitemaps, or none, as some write
// them.
func ofSitemaps(space string) bool {
	return space == "" || strings.Contains(space, "sitemaps.org") || strings.Contains(space, "google.com/schemas/sitemap/0.")
}
