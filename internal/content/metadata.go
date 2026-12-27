package content

import (
	"cmp"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/chars"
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

// metadataOf reads a page's head. The first of each field counts. isArticle says whether the
// page calls itself an article and says when it was published.
func metadataOf(doc *html.Node, base *url.URL) (m Metadata, isArticle bool) {
	var shared Metadata // shared is what the page says to those that link to it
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
			isArticle = isArticle || name == "og:type" && strings.EqualFold(attribute(n, "content"), "article")
			if to := fields[name]; to != nil {
				set(to, attribute(n, "content"))
			} else if dates[name] == "" {
				dates[name] = attribute(n, "content")
			}
		case atom.Script:
			if attribute(n, "type") == "application/ld+json" && n.FirstChild != nil {
				said, article := described(n.FirstChild.Data)
				for name, date := range said {
					dates[name] = cmp.Or(dates[name], date)
				}
				isArticle = isArticle || article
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
	return m, isArticle && m.Published != ""
}

// The names under which pages say when they were published and changed, the most
// specific first.
var (
	published = []string{"article:published_time", "og:article:published_time", "og:published_time", "datepublished", "citation_publication_date",
		"dc.date.issued", "dcterms.issued", "parsely-pub-date", "sailthru.date", "pubdate", "publishdate", "dc.date", "date"}
	modified = []string{"article:modified_time", "og:article:modified_time", "og:updated_time", "datemodified", "dcterms.modified", "last-modified"}
)

// articleType finds the types that schema.org has for articles and posts: NewsArticle,
// BlogPosting and others.
var articleType = regexp.MustCompile(`(Article|BlogPosting)"`)

// described are the dates of what a page describes to search engines in JSON-LD, and whether
// it is an article. What it says of its parts, such as a comment, is not said of the page.
func described(text string) (dates map[string]string, isArticle bool) {
	type thing struct {
		Type      json.RawMessage `json:"@type"`
		Published json.RawMessage `json:"datePublished"`
		Modified  json.RawMessage `json:"dateModified"`
	}
	dates = map[string]string{}
	add := func(t thing) {
		isArticle = isArticle || articleType.Match(t.Type)
		for name, value := range map[string]json.RawMessage{"datepublished": t.Published, "datemodified": t.Modified} {
			var date string
			if dates[name] == "" && json.Unmarshal(value, &date) == nil {
				dates[name] = chars.Clean(date) // JSON has a way to write any character
			}
		}
	}
	// each goes through a list one by one: a page can hold millions of them.
	each := func(list string) error {
		d := json.NewDecoder(strings.NewReader(list))
		if _, err := d.Token(); err != nil {
			return err
		}
		for d.More() {
			var t thing
			if err := d.Decode(&t); err != nil {
				return err
			}
			add(t)
		}
		return nil
	}
	var one struct {
		thing
		Graph json.RawMessage `json:"@graph"`
	}
	if text = strings.TrimSpace(text); !json.Valid([]byte(text)) {
		return nil, false
	}
	if strings.HasPrefix(text, "[") {
		if each(text) != nil {
			return nil, false
		}
		return dates, isArticle
	}
	if json.Unmarshal([]byte(text), &one) != nil {
		return nil, false
	}
	if one.Graph != nil && string(one.Graph) != "null" && each(string(one.Graph)) != nil {
		return nil, false
	}
	add(one.thing)
	return dates, isArticle
}
