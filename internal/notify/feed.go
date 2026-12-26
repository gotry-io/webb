package notify

import (
	"crypto/sha256"
	"encoding/xml"
	"strconv"
	"strings"
	"time"
	"uuid"
)

// feedLimit is how many characters an entry of a feed has at most.
const feedLimit = 20_000

// A Feed is what people are told of for a feed reader, the newest at the front.
type Feed struct {
	Store   string    // the data directory whose numbers the changes have
	Monitor string    // whose they are, "" for those of all
	Entries []Message // each of one change
	More    bool      // there are older ones
}

// Atom writes the feed. It has no link to itself, since a server does not know by what
// name it is reached.
func (f Feed) Atom() ([]byte, error) {
	type (
		text struct {
			Type string `xml:"type,attr"`
			Text string `xml:",chardata"`
		}
		link struct {
			To string `xml:"href,attr"`
		}
		category struct {
			Term string `xml:"term,attr"`
		}
		entry struct {
			ID       string    `xml:"id"`
			Title    string    `xml:"title"`
			Updated  time.Time `xml:"updated"`
			Link     *link     `xml:"link"`
			Category category  `xml:"category"`
			Content  text      `xml:"content"`
		}
	)
	feed := struct {
		XMLName xml.Name  `xml:"http://www.w3.org/2005/Atom feed"`
		ID      string    `xml:"id"`
		Title   string    `xml:"title"`
		Note    string    `xml:"subtitle,omitempty"`
		Updated time.Time `xml:"updated"`
		Author  string    `xml:"author>name"`
		Entries []entry   `xml:"entry"`
	}{ID: f.id("feed " + f.Monitor), Title: "webb", Updated: time.Unix(0, 0).UTC(), Author: "webb"}
	if f.Monitor != "" {
		feed.Title += ": " + f.Monitor
	}
	if f.More {
		feed.Note = "The newest " + strconv.Itoa(len(f.Entries)) + " changes. webb changes lists the older ones, too."
	}
	for i, m := range f.Entries {
		c := m.Changes[0]
		at := c.At.UTC()
		if i == 0 {
			feed.Updated = at
		}
		e := entry{ID: f.id("change " + strconv.FormatInt(c.ID, 10) + " " + strconv.FormatInt(at.UnixMilli(), 10)), Title: m.title(), Updated: at, Category: category{m.Monitor}, Content: text{"html", m.inFeed()}}
		if to := m.leads(); to != "" {
			e.Link = &link{to}
		}
		feed.Entries = append(feed.Entries, e)
	}
	out, err := xml.Marshal(feed)
	return append([]byte(xml.Header), out...), err
}

// id makes a name that something of this data directory has wherever it is served.
func (f Feed) id(of string) string {
	sum := sha256.Sum256([]byte("webb " + f.Store + " " + of))
	id := uuid.UUID(sum[:16])
	id[6], id[8] = id[6]&0x0f|0x80, id[8]&0x3f|0x80 // version 8, whose bits are the maker's
	return "urn:uuid:" + id.String()
}

// inFeed is the message's body as HTML for readers, which leave out the styles that keep a
// line's end and the spaces a line begins with.
func (m Message) inFeed() string {
	spaces := strings.NewReplacer("\n  ", "<br>\n&nbsp;&nbsp;", "\n", "<br>\n")
	as := func(p piece) string {
		if p.block {
			return asHTML(p)
		}
		return spaces.Replace(asHTML(p))
	}
	// A block breaks the line itself. Of a page's own text no tag is left here.
	return strings.ReplaceAll(write(m.body(characters(as), feedLimit), as), "<br>\n<pre>", "\n<pre>")
}
