// Package site reads a site (docs/design/crawling.md): it finds the pages in sitemaps
// and links, and reads each once, politely.
package site

import (
	"net/url"
	"regexp"
	"time"

	"github.com/gotry-io/webb/internal/failure"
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
	maxPatterns        = 1000
	maxPattern         = 2000 // characters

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

// MapOptions say which addresses of a site are listed.
type MapOptions struct {
	Choice
	Search  string        `json:"search"`
	Limit   int           `json:"limit"`
	Timeout time.Duration `json:"timeout"`
}

func choice() Choice { return Choice{Scope: ScopePath, Sitemap: Include} }

// ListDefaults say how the pages of a list are read when nothing is said.
func ListDefaults() Reading {
	return Reading{Concurrency: defaultConcurrency, Page: scrape.Defaults()}
}

// Defaults are the options of a crawl that names none.
func Defaults() Options {
	return Options{Choice: choice(), Limit: defaultLimit, MaxDepth: -1, Reading: ListDefaults()}
}

// MapDefaults are the options of a map that names none.
func MapDefaults() MapOptions {
	return MapOptions{Choice: choice(), Limit: defaultListed, Timeout: defaultTimeout}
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
	for _, list := range []struct {
		name string
		from []string
		to   *[]*regexp.Regexp
	}{{"include_paths", c.IncludePaths, &c.include}, {"exclude_paths", c.ExcludePaths, &c.exclude}} {
		*list.to = nil
		for _, text := range list.from {
			re, err := regexp.Compile(text)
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
