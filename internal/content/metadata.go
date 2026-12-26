package content

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Metadata is what a page says about itself, under the names the API gives it.
type Metadata struct {
	Title         string `json:"title,omitempty"`
	Description   string `json:"description,omitempty"`
	Language      string `json:"language,omitempty"`
	Keywords      string `json:"keywords,omitempty"`
	Author        string `json:"author,omitempty"`
	Robots        string `json:"robots,omitempty"`
	CanonicalURL  string `json:"canonicalUrl,omitempty"`
	OGTitle       string `json:"ogTitle,omitempty"`
	OGDescription string `json:"ogDescription,omitempty"`
	OGURL         string `json:"ogUrl,omitempty"`
	OGImage       string `json:"ogImage,omitempty"`
	OGSiteName    string `json:"ogSiteName,omitempty"`
	PublishedTime string `json:"publishedTime,omitempty"`
	ModifiedTime  string `json:"modifiedTime,omitempty"`
}

// metadataOf reads a page's head. The first of each field counts.
func metadataOf(doc *html.Node, base *url.URL) Metadata {
	var m Metadata
	fields := map[string]*string{
		"description": &m.Description, "keywords": &m.Keywords, "author": &m.Author, "robots": &m.Robots,
		"og:title": &m.OGTitle, "og:description": &m.OGDescription, "og:url": &m.OGURL, "og:image": &m.OGImage, "og:site_name": &m.OGSiteName,
		"article:published_time": &m.PublishedTime, "article:modified_time": &m.ModifiedTime,
	}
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
				set(&m.Title, textOf(n))
			}
		case atom.Meta:
			name := attribute(n, "name")
			if name == "" {
				name = attribute(n, "property")
			}
			if to := fields[strings.ToLower(name)]; to != nil {
				set(to, attribute(n, "content"))
			}
		case atom.Link:
			if strings.EqualFold(attribute(n, "rel"), "canonical") {
				if to, err := base.Parse(attribute(n, "href")); err == nil {
					set(&m.CanonicalURL, to.String())
				}
			}
		}
	}
	if m.Title == "" {
		m.Title = m.OGTitle
	}
	if m.Description == "" {
		m.Description = m.OGDescription
	}
	return m
}
