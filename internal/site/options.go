// Package site reads a site (docs/design/crawling.md): it finds the pages in sitemaps
// and links, and reads each once, politely.
package site

import (
	"net/url"
	"regexp"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// How the sitemap is used.
const (
	Include = "include"
	Only    = "only"
	Skip    = "skip"
)

const (
	defaultLimit       = 10_000
	defaultConcurrency = 4
	maxConcurrency     = 50
	maxPatterns        = 1000
	maxPattern         = 2000 // characters
)

// Options say which pages of a site are read, and how. Their JSON is the API's
// (docs/design/api.md, Options of a crawl and a map).
type Options struct {
	Limit         int
	MaxDepth      int // -1 for no limit
	IncludePaths  []string
	ExcludePaths  []string
	RegexOnURL    bool
	EntireDomain  bool
	Subdomains    bool
	ExternalLinks bool
	Sitemap       string
	IgnoreQuery   bool
	IgnoreRobots  bool
	Delay         time.Duration
	Concurrency   int
	Page          scrape.Options

	include, exclude []*regexp.Regexp
}

// Defaults are the options of a crawl that names none.
func Defaults() Options {
	return Options{Limit: defaultLimit, MaxDepth: -1, Sitemap: Include, Concurrency: defaultConcurrency, Page: scrape.Defaults()}
}

// TakeOptions reads a crawl's options out of the fields and leaves the others.
func TakeOptions(f scrape.Fields) (Options, error) {
	o := Defaults()
	var page map[string]any
	raw := f["scrapeOptions"]
	if err := f.Take("scrapeOptions", &page); err != nil {
		return o, err
	}
	if page != nil {
		fields, err := scrape.ParseFields(raw)
		if err == nil {
			o.Page, err = fields.TakeOptions()
		}
		if err == nil {
			err = fields.Rest(nil)
		}
		if err != nil {
			return o, err
		}
	}
	delay, concurrency := 0.0, 0
	for name, into := range map[string]any{
		"limit": &o.Limit, "maxDiscoveryDepth": &o.MaxDepth, "includePaths": &o.IncludePaths, "excludePaths": &o.ExcludePaths,
		"regexOnFullURL": &o.RegexOnURL, "crawlEntireDomain": &o.EntireDomain, "allowSubdomains": &o.Subdomains,
		"allowExternalLinks": &o.ExternalLinks, "sitemap": &o.Sitemap, "ignoreQueryParameters": &o.IgnoreQuery,
		"ignoreRobotsTxt": &o.IgnoreRobots, "delay": &delay, "maxConcurrency": &concurrency,
	} {
		if err := f.Take(name, into); err != nil {
			return o, err
		}
	}
	if delay < 0 || delay > 3600 {
		return o, failure.New(failure.InvalidRequest, "delay: %v is not between 0 and 3600 seconds", delay)
	}
	o.Delay = time.Duration(delay * float64(time.Second))
	if concurrency != 0 {
		o.Concurrency = concurrency
	}
	return o, nil
}

// Compile checks the options whole and readies them for use.
func (o *Options) Compile() error {
	invalid := func(format string, args ...any) error {
		return failure.New(failure.InvalidRequest, format, args...)
	}
	switch {
	case o.Limit < 1 || o.Limit > maxSitemapped:
		return invalid("limit: %d is not between 1 and %d", o.Limit, maxSitemapped)
	case o.MaxDepth < -1:
		return invalid("maxDiscoveryDepth: %d is less than 0", o.MaxDepth)
	case o.Sitemap != Include && o.Sitemap != Only && o.Sitemap != Skip:
		return invalid("sitemap: %q is not include, only or skip", o.Sitemap)
	case o.Concurrency < 1 || o.Concurrency > maxConcurrency:
		return invalid("maxConcurrency: %d is not between 1 and %d", o.Concurrency, maxConcurrency)
	case len(o.IncludePaths)+len(o.ExcludePaths) > maxPatterns:
		return invalid("includePaths and excludePaths: at most %d patterns", maxPatterns)
	}
	if o.Delay > 0 {
		o.Concurrency = 1
	}
	for _, list := range []struct {
		name string
		from []string
		to   *[]*regexp.Regexp
	}{{"includePaths", o.IncludePaths, &o.include}, {"excludePaths", o.ExcludePaths, &o.exclude}} {
		*list.to = nil
		for _, text := range list.from {
			re, err := regexp.Compile(text)
			if err != nil || len(text) > maxPattern {
				return invalid("%s: %q is not a pattern webb can use", list.name, text[:min(len(text), 100)])
			}
			*list.to = append(*list.to, re)
		}
	}
	return o.Page.Compile()
}

// chosen reports whether the path rules take an address.
func (o *Options) chosen(u *url.URL) bool {
	text := u.EscapedPath()
	if text == "" {
		text = "/"
	}
	if o.RegexOnURL {
		text = u.String()
	}
	for _, re := range o.exclude {
		if re.MatchString(text) {
			return false
		}
	}
	for _, re := range o.include {
		if re.MatchString(text) {
			return true
		}
	}
	return len(o.include) == 0
}
