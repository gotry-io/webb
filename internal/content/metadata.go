package content

import (
	"cmp"
	"encoding/json"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Metadata is what a page says about itself. Its JSON is the API's.
type Metadata struct {
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
	Language     string `json:"language,omitempty"`
	Author       string `json:"author,omitempty"`
	SiteName     string `json:"site_name,omitempty"`
	Image        string `json:"image,omitempty"`
	CanonicalURL string `json:"canonical_url,omitempty"`
	Published    string `json:"published,omitempty"`
	Modified     string `json:"modified,omitempty"`
}

// metadataOf reads a page's head. The first of each field counts.
func metadataOf(doc *html.Node, base *url.URL) Metadata {
	var m, shared Metadata // shared is what the page says to those that link to it
	var image string
	fields := map[string]*string{
		"description": &m.Description, "author": &m.Author,
		"og:title": &shared.Title, "og:description": &shared.Description, "og:image": &image, "og:site_name": &m.SiteName,
	}
	dates := map[string]string{}
	set := func(to *string, value string) {
		if value = strings.Join(strings.Fields(value), " "); *to == "" {
			*to = value
		}
	}
	for n := range doc.Descendants() {
		switch n.DataAtom {
		case atom.Html:
			set(&m.Language, attribute(n, "lang"))
		case atom.Title:
			if n.Parent.DataAtom == atom.Head {
				set(&m.Title, TextOf(n))
			}
		case atom.Meta:
			name := strings.ToLower(cmp.Or(attribute(n, "name"), attribute(n, "property"), attribute(n, "itemprop")))
			if to := fields[name]; to != nil {
				set(to, attribute(n, "content"))
			} else if dates[name] == "" {
				dates[name] = attribute(n, "content")
			}
		case atom.Script:
			if attribute(n, "type") == "application/ld+json" && n.FirstChild != nil {
				for name, date := range datesOf(n.FirstChild.Data) {
					dates[name] = cmp.Or(dates[name], date)
				}
			}
		case atom.Link:
			if strings.EqualFold(attribute(n, "rel"), "canonical") {
				if to, err := base.Parse(attribute(n, "href")); err == nil {
					set(&m.CanonicalURL, to.String())
				}
			}
		}
	}
	for _, name := range published {
		set(&m.Published, dates[name])
	}
	for _, name := range modified {
		set(&m.Modified, dates[name])
	}
	if at, err := base.Parse(image); err == nil && image != "" {
		m.Image = at.String()
	}
	m.Title, m.Description = cmp.Or(m.Title, shared.Title), cmp.Or(m.Description, shared.Description)
	return m
}

// The names under which pages say when they were published and changed, the most
// specific first.
var (
	published = []string{"article:published_time", "og:article:published_time", "og:published_time", "datepublished", "citation_publication_date",
		"dc.date.issued", "dcterms.issued", "parsely-pub-date", "sailthru.date", "pubdate", "publishdate", "dc.date", "date"}
	modified = []string{"article:modified_time", "og:article:modified_time", "og:updated_time", "datemodified", "dcterms.modified", "last-modified"}
)

// datesOf are the dates of what a page describes to search engines in JSON-LD. Those of
// its parts, such as a comment, are not the page's.
func datesOf(text string) map[string]string {
	type thing struct {
		Published any `json:"datePublished"`
		Modified  any `json:"dateModified"`
	}
	var all []thing
	var one struct {
		thing
		Graph []thing `json:"@graph"`
	}
	if json.Unmarshal([]byte(text), &one) == nil {
		all = append(one.Graph, one.thing)
	} else if json.Unmarshal([]byte(text), &all) != nil {
		return nil
	}
	dates := map[string]string{}
	for _, t := range all {
		for name, date := range map[string]any{"datepublished": t.Published, "datemodified": t.Modified} {
			if text, ok := date.(string); ok && dates[name] == "" {
				dates[name] = text
			}
		}
	}
	return dates
}
