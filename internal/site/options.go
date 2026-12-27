// Package site reads a site (docs/design/crawling.md): it finds the pages in sitemaps
// and links, and reads each once, politely.
package site

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/pattern"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/wire"
)

// How far a site goes from its start address.
const (
	ScopePath   = "path"   // the address and what is below it
	ScopeHost   = "host"   // everything on its host
	ScopeDomain = "domain" // and on the other hosts of its domain
)

// How the sitemap is used.
const (
	Include = "include"
	Only    = "only"
	Skip    = "skip"
)

const (
	defaultLimit       = 100
	defaultConcurrency = 4
	maxConcurrency     = 50
	maxDelay           = time.Hour
	maxURLs            = 10_000
	maxPatterns        = 1000
	maxPattern         = 2000    // characters
	maxSteps           = 100_000 // of all patterns together

	defaultListed  = 5000
	defaultTimeout = time.Minute
	minTimeout     = time.Second
	maxTimeout     = 5 * time.Minute
)

func invalid(format string, args ...any) error {
	return failure.New(failure.InvalidRequest, format, args...)
}

// A Choice says which addresses belong to a site. Its JSON is the API's, as that of the
// other options here (docs/design/api.md).
type Choice struct {
	Scope         string   `json:"scope"`
	ExternalLinks bool     `json:"external_links"`
	IncludePaths  []string `json:"include_paths"`
	ExcludePaths  []string `json:"exclude_paths"`
	MatchFullURL  bool     `json:"match_full_url"`
	Sitemap       string   `json:"sitemap"`
	IgnoreQuery   bool     `json:"ignore_query"`

	include, exclude []*regexp.Regexp
}

// Reading says how the pages of a crawl are read.
type Reading struct {
	Delay       time.Duration  `json:"delay"`
	Concurrency int            `json:"concurrency"`
	Page        scrape.Options `json:"page"`
}

// Options say which pages of a site are read, and how.
type Options struct {
	Choice
	IgnoreRobots bool `json:"ignore_robots"`
	Limit        int  `json:"limit"`
	MaxDepth     int  `json:"max_depth"` // -1 for any
	Reading
}

// Pages say which pages are read, a site's or those listed, and how.
type Pages struct {
	URLs []string `json:"urls,omitempty"`
	Options

	Start *url.URL `json:"-"` // of the site, nil for a list; set by Compile
}

// A Request asks for a crawl: of the pages of the site at an address, or of those it lists.
type Request struct {
	URL string `json:"url,omitempty"`
	Pages
}

// MapOptions say which addresses of a site are listed.
type MapOptions struct {
	Choice
	Search  string        `json:"search"`
	Limit   int           `json:"limit"`
	Timeout time.Duration `json:"timeout"`
}

func choice() Choice { return Choice{Scope: ScopePath, Sitemap: Include} }

// Defaults are the options of a crawl that names none.
func Defaults() Options {
	return Options{Choice: choice(), Limit: defaultLimit, MaxDepth: -1, Reading: Reading{Concurrency: defaultConcurrency, Page: scrape.Defaults()}}
}

// MapDefaults are the options of a map that names none.
func MapDefaults() MapOptions {
	return MapOptions{Choice: choice(), Limit: defaultListed, Timeout: defaultTimeout}
}

// NewRequest returns a request with the options of one that names none.
func NewRequest() Request { return Request{Pages: Pages{Options: Defaults()}} }

// Compile checks the request whole and readies it for use.
func (q *Request) Compile() error { return q.Pages.Compile("url", q.URL) }

// Compile checks which pages are read and how, and readies it for use. option is the name of
// the one that says where a site is, and at what it says, empty for a list.
func (q *Pages) Compile(option, at string) error {
	if q.URLs == nil {
		if at == "" {
			return invalid("%s: this names a site, and urls name pages; give one of the two", option)
		}
		if err := q.Options.Compile(); err != nil {
			return err
		}
		var err error
		q.Start, err = address.Parse(at)
		return err
	}
	if at != "" {
		return invalid("%s: this is a site's and urls are pages by themselves; name one of the two", option)
	}
	if len(q.URLs) == 0 || len(q.URLs) > maxURLs {
		return invalid("urls: 1 to %d addresses can be listed, not %d", maxURLs, len(q.URLs))
	}
	for name, given := range map[string]bool{
		"scope": q.Scope != ScopePath, "external_links": q.ExternalLinks, "include_paths": len(q.IncludePaths) > 0, "exclude_paths": len(q.ExcludePaths) > 0,
		"match_full_url": q.MatchFullURL, "sitemap": q.Sitemap != Include, "ignore_query": q.IgnoreQuery, "ignore_robots": q.IgnoreRobots,
		"limit": q.Limit != defaultLimit, "max_depth": q.MaxDepth != -1,
	} {
		if given {
			return invalid("%s: this is for a site, and does not work with urls", name)
		}
	}
	return q.Reading.Compile()
}

// Targets are the pages listed, each address once.
func (q *Pages) Targets() []Target {
	var pages []Target
	seen := map[string]bool{}
	for _, at := range q.URLs {
		if at = strings.TrimSpace(at); !seen[at] {
			seen[at] = true
			pages = append(pages, Target{URL: at})
		}
	}
	return pages
}

// Compile checks the options whole and readies them for use.
func (o *Options) Compile() error {
	if err := limited(o.Limit); err != nil {
		return err
	}
	if o.MaxDepth < -1 {
		return invalid("max_depth: %d is less than 0", o.MaxDepth)
	}
	if err := o.Choice.compile(); err != nil {
		return err
	}
	for i, a := range o.Page.Actions {
		if a.Fill != "" {
			return invalid("actions.%d.fill: a crawl goes where links lead, and what is typed may be secret; it is for pages that are named", i)
		}
	}
	if name := o.Page.Posted(); name != "" {
		return invalid("%s: a site is read by its links, which are followed with GET; name in urls the pages that this is sent to", name)
	}
	return o.Reading.Compile()
}

// Compile checks the options whole and readies them for use.
func (o *MapOptions) Compile() error {
	if err := limited(o.Limit); err != nil {
		return err
	}
	if o.Timeout < minTimeout || o.Timeout > maxTimeout {
		return invalid("timeout: %s is not between %s and %s", wire.Duration(o.Timeout), wire.Duration(minTimeout), wire.Duration(maxTimeout))
	}
	return o.Choice.compile()
}

// Compile checks how pages are read and readies it for use.
func (o *Reading) Compile() error {
	if o.Delay < 0 || o.Delay > maxDelay {
		return invalid("delay: %s is not between 0s and %s", wire.Duration(o.Delay), wire.Duration(maxDelay))
	}
	if o.Concurrency < 1 || o.Concurrency > maxConcurrency {
		return invalid("concurrency: %d is not between 1 and %d", o.Concurrency, maxConcurrency)
	}
	if o.Delay > 0 {
		o.Concurrency = 1
	}
	o.Page.Batch = true
	return o.Page.Compile()
}

func limited(limit int) error {
	if limit < 1 || limit > maxSitemapped {
		return invalid("limit: %d is not between 1 and %d", limit, maxSitemapped)
	}
	return nil
}

func (c *Choice) compile() error {
	switch {
	case c.Scope != ScopePath && c.Scope != ScopeHost && c.Scope != ScopeDomain:
		return invalid("scope: %q is not path, host or domain", c.Scope)
	case c.Sitemap != Include && c.Sitemap != Only && c.Sitemap != Skip:
		return invalid("sitemap: %q is not include, only or skip", c.Sitemap)
	case len(c.IncludePaths)+len(c.ExcludePaths) > maxPatterns:
		return invalid("include_paths and exclude_paths: at most %d patterns", maxPatterns)
	}
	left := maxSteps
	for _, list := range []struct {
		name string
		from []string
		to   *[]*regexp.Regexp
	}{{"include_paths", c.IncludePaths, &c.include}, {"exclude_paths", c.ExcludePaths, &c.exclude}} {
		*list.to = nil
		for _, text := range list.from {
			re, err := pattern.Compile(text[:min(len(text), maxPattern+1)], &left)
			if errors.Is(err, pattern.ErrSteps) {
				return invalid("%s: %q takes the patterns over the 100,000 steps they may have together, with all that is repeated in them written out", list.name, text[:min(len(text), 100)])
			}
			if err != nil || len(text) > maxPattern {
				return invalid("%s: %q is not a pattern webb can use", list.name, text[:min(len(text), 100)])
			}
			*list.to = append(*list.to, re)
		}
	}
	return nil
}

// chosen reports whether the path rules take an address.
func (c *Choice) chosen(u *url.URL) bool {
	text := u.EscapedPath()
	if text == "" {
		text = "/"
	}
	if c.MatchFullURL {
		text = u.String()
	}
	for _, re := range c.exclude {
		if re.MatchString(text) {
			return false
		}
	}
	for _, re := range c.include {
		if re.MatchString(text) {
			return true
		}
	}
	return len(c.include) == 0
}
