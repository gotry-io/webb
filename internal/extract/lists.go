package extract

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/gotry-io/webb/internal/chars"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/document"
	"github.com/gotry-io/webb/internal/failure"
)

// Listed are the fields that lists without a rule have.
var Listed = []string{"id", "url", "title", "author", "tags", "published", "modified", "description", "section"}

// listed takes the entries of a response that is a list itself: a feed, a sitemap or an
// llms.txt.
func (r *reading) listed(e *entries) error {
	return r.items(func(values Values) error {
		for name, v := range values {
			if err := r.count(name, v); err != nil {
				return err
			}
		}
		key, every := e.key, true
		if key == nil {
			switch {
			case values["id"] != nil:
				key = []string{"id"}
			case values["url"] != nil:
				key = []string{"url"}
			default:
				key, every = []string{"title", "published"}, false
			}
		}
		return r.add(values, key, every)
	})
}

// texts are the fields that hold something.
func texts(fields map[string]string) Values {
	out := Values{}
	for name, text := range fields {
		if v := quoted(text); v != nil {
			out[name] = v
		}
	}
	return out
}

// items has the entries taken one by one, until one is refused. They have the fields that
// their list says.
func (r *reading) items(take func(Values) error) error {
	base, err := url.Parse(r.address)
	if err != nil {
		base = &url.URL{}
	}
	body := r.sent.Body
	if kind := document.KindOf(body, r.sent.Type); kind == document.Feed || kind == document.JSONFeed {
		entries, err := document.EntriesOf(r.ctx, body, kind)
		if err != nil {
			return err
		}
		for _, e := range entries {
			said, err := r.textOf(cmp.Or(e.Summary, e.Content))
			if err != nil {
				return err
			}
			values := texts(map[string]string{"id": e.ID, "url": full(base, e.Link), "title": e.Title, "author": e.Author,
				"published": e.Published, "modified": e.Modified, "description": said})
			var tags []jsontext.Value
			for _, tag := range e.Tags {
				if v := quoted(tag); v != nil {
					tags = append(tags, v)
				}
			}
			if tags != nil {
				if values["tags"], err = json.Marshal(tags); err != nil {
					return err
				}
			}
			if err := take(values); err != nil {
				return err
			}
		}
		return nil
	}
	places, err := document.SitemapOf(body)
	if !errors.Is(err, document.ErrNoSitemap) {
		if err != nil {
			return err
		}
		for _, p := range places {
			if err := r.late(); err != nil {
				return err
			}
			if err := take(texts(map[string]string{"url": full(base, p.URL), "modified": p.Modified})); err != nil {
				return err
			}
		}
		return nil
	}
	switch content.TypeOf(body, r.sent.Type) {
	case "text/plain", "text/markdown", "text/x-markdown":
		if text := strings.TrimSpace(string(content.Decode(body, r.sent.Type))); heading.MatchString(text) {
			return r.llms(text, base, take)
		}
	}
	return failure.New(failure.UnsupportedType, "the response is not a feed, a sitemap or an llms.txt; say with a selector or a path what its entries are")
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
	return chars.CleanAddress(to.String())
}

// textOf is the text of what a feed writes as HTML.
func (r *reading) textOf(markup string) (string, error) {
	doc, err := content.ParseHTML(r.ctx, []byte(markup))
	if err != nil {
		return "", err
	}
	return content.TextOf(doc), nil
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

// llms has the links taken that an llms.txt lists, until one is refused.
func (r *reading) llms(text string, base *url.URL, take func(Values) error) error {
	under, code := "", false
	for l := range strings.Lines(text) {
		if err := r.late(); err != nil {
			return err
		}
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
				if err := take(texts(map[string]string{"url": to.String(), "title": strings.TrimSpace(m[1]), "description": strings.TrimSpace(m[4]), "section": under})); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
