package document

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/xml"
	"html"
	"io"
	"regexp"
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

// An entry is one of a feed's.
type entry struct {
	title, link, date, author string
	content                   string // HTML
}

func (p *page) entries(title, link, about string, entries []entry) {
	p.title = title
	heading := func(level, title, link string) {
		if title = strings.TrimSpace(plain(title)); title == "" {
			title = strings.TrimSpace(link)
		}
		if title == "" {
			return
		}
		p.tag("<", level, ">")
		if link = strings.TrimSpace(link); link != "" {
			p.tag(`<a href="`)
			p.text(link)
			p.tag(`">`)
		}
		p.text(title)
		if link != "" {
			p.tag("</a>")
		}
		p.tag("</", level, ">\n")
	}
	heading("h1", title, link)
	p.element("p", plain(about))
	for _, e := range entries {
		if p.full() {
			break
		}
		p.tag("<section>")
		heading("h2", e.title, e.link)
		var by []string
		for _, s := range []string{day(e.date), strings.Join(strings.Fields(plain(e.author)), " ")} {
			if s != "" {
				by = append(by, s)
			}
		}
		p.element("p", strings.Join(by, " · "))
		p.tag("<div>", e.content, "</div></section>\n")
	}
}

var tags = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)

// plain is a text that a feed may have written as HTML.
func plain(s string) string { return html.UnescapeString(tags.ReplaceAllString(s, "")) }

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

func feed(body []byte, p *page) error {
	root, err := parse(bytes.NewReader(body))
	if err != nil {
		return err
	}
	var entries []entry
	if root.name == "feed" {
		for e := range root.all("entry") {
			content := e.at("content")
			if content == nil {
				content = e.at("summary")
			}
			date := e.at("published")
			if date == nil {
				date = e.at("updated")
			}
			entries = append(entries, entry{title: atomText(e.at("title")), link: atomLink(e), date: date.content(), author: e.at("author", "name").content(), content: markup(content)})
		}
		p.entries(atomText(root.at("title")), atomLink(root), atomText(root.at("subtitle")), entries)
		return nil
	}
	channel, items := root.at("channel"), root
	if root.name == "rss" {
		items = channel
	}
	for e := range items.all("item") {
		// "encoded" is content:encoded, the entry in full; description is often its start.
		content := e.at("encoded")
		if content == nil {
			content = e.at("description")
		}
		date := e.at("pubDate")
		if date == nil {
			date = e.at("date")
		}
		author := e.at("creator")
		if author == nil {
			author = e.at("author")
		}
		entries = append(entries, entry{title: e.at("title").content(), link: rssLink(e), date: date.content(), author: author.content(), content: content.content()})
	}
	p.entries(channel.at("title").content(), rssLink(channel), channel.at("description").content(), entries)
	return nil
}

// rssLink is where an item leads: its link, or its guid when that is one.
func rssLink(n *node) string {
	if n == nil {
		return ""
	}
	for l := range n.all("link") {
		// Atom's link stands in many RSS feeds for the feed itself.
		if s := strings.TrimSpace(l.content()); s != "" {
			return s
		}
	}
	if id := n.at("guid"); id != nil && id.get("isPermaLink") != "false" && strings.HasPrefix(strings.TrimSpace(id.content()), "http") {
		return strings.TrimSpace(id.content())
	}
	return ""
}

func atomLink(n *node) string {
	for l := range n.all("link") {
		if rel := l.get("rel"); rel == "" || rel == "alternate" {
			return l.get("href")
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

func jsonFeed(body []byte, p *page) error {
	var f struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Home        string `json:"home_page_url"`
		Items       []struct {
			URL       string `json:"url"`
			Title     string `json:"title"`
			HTML      string `json:"content_html"`
			Text      string `json:"content_text"`
			Summary   string `json:"summary"`
			Published string `json:"date_published"`
			Modified  string `json:"date_modified"`
			Authors   []struct {
				Name string `json:"name"`
			} `json:"authors"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &f); err != nil {
		return err
	}
	var entries []entry
	for _, i := range f.Items {
		e := entry{title: html.EscapeString(i.Title), link: i.URL, date: i.Published, content: i.HTML}
		if e.date == "" {
			e.date = i.Modified
		}
		if e.content == "" {
			for line := range strings.SplitSeq(cmp.Or(i.Text, i.Summary), "\n\n") {
				e.content += "<p>" + html.EscapeString(line) + "</p>"
			}
		}
		var names []string
		for _, a := range i.Authors {
			names = append(names, a.Name)
		}
		e.author = html.EscapeString(strings.Join(names, ", "))
		entries = append(entries, e)
	}
	p.entries(html.EscapeString(f.Title), f.Home, html.EscapeString(f.Description), entries)
	return nil
}
