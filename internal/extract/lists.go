package extract

import (
	"cmp"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/document"
	"github.com/gotry-io/webb/internal/failure"
)

// Listed are the fields that lists without a rule have.
var Listed = []string{"id", "url", "title", "author", "published", "modified", "description", "section"}

// An item is an entry of such a list: its fields by name, those it does not have empty.
type item map[string]string

// listed takes the entries of a response that is a list itself: a feed, a sitemap or an
// llms.txt.
func (r *reading) listed(e *entries) error {
	items, err := r.items()
	if err != nil {
		return err
	}
	for _, i := range items {
		if err := r.late(); err != nil {
			return err
		}
		values := Values{}
		for name, text := range i {
			if v := quoted(text); v != nil {
				if err := r.count(name, v); err != nil {
					return err
				}
				values[name] = v
			}
		}
		key, every := e.key, true
		if key == nil {
			switch {
			case i["id"] != "":
				key = []string{"id"}
			case i["url"] != "":
				key = []string{"url"}
			default:
				key, every = []string{"title", "published"}, false
			}
		}
		if err := r.add(values, key, every); err != nil {
			return err
		}
	}
	return nil
}

func (r *reading) items() ([]item, error) {
	base, err := url.Parse(r.address)
	if err != nil {
		base = &url.URL{}
	}
	var out []item
	body := r.sent.Body
	if kind := document.KindOf(body, r.sent.Type); kind == document.Feed || kind == document.JSONFeed {
		entries, err := document.EntriesOf(r.ctx, body, kind)
		for _, e := range entries {
			out = append(out, item{"id": e.ID, "url": full(base, e.Link), "title": e.Title, "author": e.Author,
				"published": e.Published, "modified": e.Modified, "description": textOf(cmp.Or(e.Summary, e.Content))})
		}
		return out, err
	}
	places, err := document.SitemapOf(body)
	if !errors.Is(err, document.ErrNoSitemap) {
		for _, p := range places {
			out = append(out, item{"url": full(base, p.URL), "modified": p.Modified})
		}
		return out, err
	}
	switch content.TypeOf(body, r.sent.Type) {
	case "text/plain", "text/markdown", "text/x-markdown":
		if out, ok := llms(string(content.Decode(body, r.sent.Type)), base); ok {
			return out, nil
		}
	}
	return nil, failure.New(failure.UnsupportedType, "the response is not a feed, a sitemap or an llms.txt; say with a selector or a path what its entries are")
}

// full is an address with what its base gives it.
func full(base *url.URL, text string) string {
	if text == "" {
		return ""
	}
	to, err := base.Parse(text)
	if err != nil {
		return text
	}
	return to.String()
}

// textOf is the text of what a feed writes as HTML.
func textOf(markup string) string {
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil { // it is nested too deep
		return strings.Join(strings.Fields(markup), " ")
	}
	return content.TextOf(doc)
}

// The lines of an llms.txt that say something of its links (https://llmstxt.org).
var (
	heading = regexp.MustCompile(`^#{1,6}\s+\S`)
	section = regexp.MustCompile(`^##\s+(.*?)(?:\s+#+)?\s*$`)
	baseURL = regexp.MustCompile(`(?i)^\s*base url:\s*<?(https?://[^\s<>]+)>?\s*$`)
	fence   = regexp.MustCompile("^\\s*(?:```|~~~)")
	// link is a list item that begins with one: its name, its address in one of two
	// forms, and the notes after it. A name may hold brackets, and an address parentheses.
	link = regexp.MustCompile(`^\s*(?:[-*+]|\d{1,9}[.)])\s+(?:\*\*|__)?` +
		`\[((?:[^\[\]\\]|\\.|\[[^\[\]]*\])*)\]` +
		`\(\s*(?:<([^<>]*)>|([^\s()<]*(?:\([^\s()]*\)[^\s()]*)*))(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)` +
		`(?:\*\*|__)?\s*(?:[:–—-]\s*)?(.*)$`)
)

// llms are the links an llms.txt lists. It reports whether the text has the form of one.
func llms(text string, base *url.URL) ([]item, bool) {
	text = strings.TrimSpace(text)
	if !heading.MatchString(text) {
		return nil, false
	}
	var out []item
	under, code := "", false
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\r\n")
		if fence.MatchString(l) {
			code = !code
		}
		if code {
			continue
		}
		if m := section.FindStringSubmatch(l); m != nil {
			under = m[1]
		} else if m := baseURL.FindStringSubmatch(l); m != nil && under == "" {
			if to, err := url.Parse(strings.TrimSuffix(m[1], "/") + "/"); err == nil {
				base = to
			}
		} else if m := link.FindStringSubmatch(l); m != nil {
			to, err := base.Parse(m[2] + m[3])
			if err == nil && (to.Scheme == "http" || to.Scheme == "https") {
				out = append(out, item{"url": to.String(), "title": strings.TrimSpace(m[1]), "description": strings.TrimSpace(m[4]), "section": under})
			}
		}
	}
	return out, true
}
