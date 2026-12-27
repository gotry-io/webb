package document

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"html"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// isFeed reports whether an XML document is an RSS, Atom or RDF feed.
func isFeed(body []byte) bool {
	d := xml.NewDecoder(io.LimitReader(bytes.NewReader(body), 64<<10))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset.NewReaderLabel
	for {
		token, err := d.Token()
		if err != nil {
			return false
		}
		if e, ok := token.(xml.StartElement); ok {
			switch e.Name.Local {
			case "rss", "RDF":
				return true
			case "feed":
				return e.Name.Space == "http://www.w3.org/2005/Atom" || e.Name.Space == "http://purl.org/atom/ns#"
			}
			return false
		}
	}
}

// An Entry is one of a feed's, as the feed writes it. What it does not say is empty.
type Entry struct {
	ID, Link            string
	Title, Author       string
	Tags                []string // each once
	Published, Modified string
	Summary, Content    string // HTML
}

// A feed is what an RSS, Atom, RDF or JSON feed holds.
type feed struct {
	title, link, about string
	entries            []Entry
}

// EntriesOf are the entries of a document that is a feed, in its order.
func EntriesOf(ctx context.Context, body []byte, kind Kind) ([]Entry, error) {
	f, err := feedOf(ctx, body, kind)
	if err != nil {
		return nil, failed(ctx, kind, err)
	}
	return f.entries, nil
}

func feedOf(ctx context.Context, body []byte, kind Kind) (*feed, error) {
	if kind == JSONFeed {
		return jsonFeed(body)
	}
	return xmlFeed(ctx, body)
}

// tooMany says that a feed has more entries than are taken of a list.
func tooMany() error { return tooLarge("has more than %d entries", maxPlaces) }

func (p *page) feed(f *feed) {
	p.title = f.title
	heading := func(level, title, link string) {
		if title == "" {
			title = link
		}
		if title == "" {
			return
		}
		p.tag("<", level, ">")
		if link != "" {
			p.link(link)
		}
		p.text(title)
		if link != "" {
			p.tag("</a>")
		}
		p.tag("</", level, ">\n")
	}
	heading("h1", f.title, f.link)
	p.element("p", f.about)
	for _, e := range f.entries {
		if !p.Goes() {
			break
		}
		p.tag("<section>")
		heading("h2", e.Title, e.Link)
		var by []string
		for _, s := range []string{day(cmp.Or(e.Published, e.Modified)), e.Author} {
			if s != "" {
				by = append(by, s)
			}
		}
		p.element("p", strings.Join(by, " · "))
		p.tag("<div>", cmp.Or(e.Content, e.Summary), "</div></section>\n")
	}
}

var markups = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)

// plain is a text that a feed may have written as HTML, on one line.
func plain(s string) string {
	return oneLine(html.UnescapeString(markups.ReplaceAllString(s, "")))
}

// oneLine is a text with one space wherever it has white space.
func oneLine(text string) string {
	var b strings.Builder
	for word := range strings.FieldsSeq(text) {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(word)
	}
	return b.String()
}

// day is a feed's date in one form, or as it is written when it is in none known.
func day(s string) string {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", "2 Jan 2006 15:04:05 -0700", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Hour() == 0 && t.Minute() == 0 && !strings.Contains(s, ":") {
				return t.Format(time.DateOnly)
			}
			return t.Format("2006-01-02 15:04 MST")
		}
	}
	return s
}

func xmlFeed(ctx context.Context, body []byte) (*feed, error) {
	root, _, err := parse(ctx, bytes.NewReader(body), maxNodes)
	if err != nil {
		return nil, err
	}
	if root.name == "feed" {
		f := &feed{title: plain(atomText(root.at("title"))), link: atomLink(root), about: plain(atomText(root.at("subtitle")))}
		for e := range root.all("entry") {
			if len(f.entries) == maxPlaces {
				return nil, tooMany()
			}
			f.entries = append(f.entries, Entry{
				ID: line(e.at("id")), Link: atomLink(e),
				Title: plain(atomText(e.at("title"))), Author: plain(e.at("author", "name").content()),
				Tags: atomTags(e), Published: line(e.at("published")), Modified: line(e.at("updated")),
				Summary: markup(e.at("summary")), Content: markup(e.at("content")),
			})
		}
		return f, nil
	}
	channel, items := root.at("channel"), root
	if root.name == "rss" {
		items = channel
	}
	f := &feed{title: plain(channel.at("title").content()), link: rssLink(channel), about: plain(channel.at("description").content())}
	for e := range items.all("item") {
		if len(f.entries) == maxPlaces {
			return nil, tooMany()
		}
		// "encoded" is content:encoded, the entry in full; description is often its start.
		f.entries = append(f.entries, Entry{
			ID: cmp.Or(line(e.at("guid")), e.get("about")), Link: rssLink(e),
			Title: plain(e.at("title").content()), Author: plain(cmp.Or(line(e.at("creator")), line(e.at("author")))),
			Tags: rssTags(e), Published: cmp.Or(line(e.at("pubDate")), line(e.at("date"))),
			Summary: e.at("description").content(), Content: e.at("encoded").content(),
		})
	}
	return f, nil
}

// rssTags are an item's categories, which RDF calls its subjects.
func rssTags(n *node) []string {
	var tags []string
	for _, name := range []string{"category", "subject"} {
		for c := range n.all(name) {
			tags = append(tags, plain(c.content()))
		}
	}
	return each(tags)
}

// atomTags are an entry's categories as people are to read them.
func atomTags(n *node) []string {
	var tags []string
	for c := range n.all("category") {
		tags = append(tags, oneLine(cmp.Or(c.get("label"), c.get("term"))))
	}
	return each(tags)
}

// each are the tags that say something, each once however it is written.
func each(tags []string) []string {
	seen := map[string]bool{"": true}
	return slices.DeleteFunc(tags, func(tag string) bool {
		tag = strings.ToLower(tag)
		had := seen[tag]
		seen[tag] = true
		return had
	})
}

// line is an element's text without the space around it.
func line(n *node) string { return strings.TrimSpace(n.content()) }

// rssLink is where an item leads: its link, or its guid when that is one.
func rssLink(n *node) string {
	if n == nil {
		return ""
	}
	for l := range n.all("link") {
		// Atom's link stands in many RSS feeds for the feed itself.
		if s := line(l); s != "" {
			return s
		}
	}
	if id := n.at("guid"); id != nil && id.get("isPermaLink") != "false" && strings.HasPrefix(line(id), "http") {
		return line(id)
	}
	return ""
}

func atomLink(n *node) string {
	for l := range n.all("link") {
		if rel := l.get("rel"); rel == "" || rel == "alternate" {
			return strings.TrimSpace(l.get("href"))
		}
	}
	return ""
}

func atomText(n *node) string {
	if n.get("type") == "html" {
		return n.content()
	}
	return html.EscapeString(n.content())
}

// markup is the HTML of an Atom element.
func markup(n *node) string {
	switch n.get("type") {
	case "html", "text/html":
		return n.content()
	case "xhtml":
		var b strings.Builder
		var walk func(n *node)
		walk = func(n *node) {
			if n.name == "" {
				b.WriteString(html.EscapeString(n.text))
				return
			}
			b.WriteString("<" + n.name)
			for _, name := range []string{"href", "src", "alt"} {
				if v := n.get(name); v != "" {
					b.WriteString(" " + name + `="` + html.EscapeString(v) + `"`)
				}
			}
			b.WriteString(">")
			for _, k := range n.kids {
				walk(k)
			}
			if n.name != "br" && n.name != "img" && n.name != "hr" {
				b.WriteString("</" + n.name + ">")
			}
		}
		for _, k := range n.kids {
			walk(k)
		}
		return b.String()
	}
	return html.EscapeString(n.content())
}

// A list is one of JSON, that may hold as many as are taken of a list.
type list[T any] []T

// UnmarshalJSON takes the list apart one by one: an entry of three bytes takes hundreds.
func (l *list[T]) UnmarshalJSON(all []byte) error {
	if !bytes.HasPrefix(all, []byte("[")) {
		return json.Unmarshal(all, (*[]T)(l))
	}
	d := json.NewDecoder(bytes.NewReader(all))
	if _, err := d.Token(); err != nil {
		return err
	}
	for d.More() {
		if len(*l) == maxPlaces {
			return tooMany()
		}
		var one T
		if err := d.Decode(&one); err != nil {
			return err
		}
		*l = append(*l, one)
	}
	return nil
}

func jsonFeed(body []byte) (*feed, error) {
	var read struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Home        string `json:"home_page_url"`
		Items       list[struct {
			ID        json.RawMessage `json:"id"` // a text, or a number in some feeds
			URL       string          `json:"url"`
			Title     string          `json:"title"`
			HTML      string          `json:"content_html"`
			Text      string          `json:"content_text"`
			Summary   string          `json:"summary"`
			Published string          `json:"date_published"`
			Modified  string          `json:"date_modified"`
			Authors   list[struct {
				Name string `json:"name"`
			}] `json:"authors"`
			Tags list[string] `json:"tags"`
		}] `json:"items"`
	}
	if err := json.Unmarshal(body, &read); err != nil {
		return nil, err
	}
	f := &feed{title: oneLine(read.Title), link: strings.TrimSpace(read.Home), about: oneLine(read.Description)}
	for _, i := range read.Items {
		e := Entry{
			ID: string(i.ID), Link: strings.TrimSpace(i.URL), Title: oneLine(i.Title),
			Published: strings.TrimSpace(i.Published), Modified: strings.TrimSpace(i.Modified),
			Summary: paragraphs(i.Summary), Content: cmp.Or(i.HTML, paragraphs(i.Text)),
		}
		var id string
		if json.Unmarshal(i.ID, &id) == nil { // null is no text, and leaves it empty
			e.ID = strings.TrimSpace(id)
		}
		var names []string
		for _, a := range i.Authors {
			names = append(names, a.Name)
		}
		e.Author = oneLine(strings.Join(names, ", "))
		for _, tag := range i.Tags {
			e.Tags = append(e.Tags, oneLine(tag))
		}
		e.Tags = each(e.Tags)
		f.entries = append(f.entries, e)
	}
	return f, nil
}

// paragraphs is a text as HTML.
func paragraphs(text string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	for part := range strings.SplitSeq(text, "\n\n") {
		b.WriteString("<p>" + html.EscapeString(part) + "</p>")
	}
	return b.String()
}
