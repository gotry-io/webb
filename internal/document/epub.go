package document

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/gotry-io/webb/internal/failure"
)

// epub reads an e-book: its chapters in the order they are read in, each a section
// (docs/design/documents.md, Books).
func epub(ctx context.Context, body []byte, p *page) error {
	a, err := unpack(ctx, body)
	if err != nil {
		return err
	}
	container, err := a.part(epubContainer)
	if err != nil {
		return err
	}
	main := ""
	for r := range container.at("rootfiles").all("rootfile") {
		if main == "" {
			main = strings.TrimPrefix(r.get("full-path"), "/")
		}
	}
	book, err := a.keep(main)
	if err != nil {
		return err
	}
	if book == nil {
		return errors.New("it does not say what is in it")
	}
	locked, err := a.locked()
	if err != nil {
		return err
	}
	p.epubAbout(book.at("metadata"))
	items := map[string]*node{}
	for i := range book.at("manifest").all("item") {
		items[i.get("id")] = i
	}
	// What the pages of a book call their main content is that of a chapter, and what they
	// call a header, a footer or an aside is no frame of the book.
	p.tag("<main>\n")
	for ref := range book.at("spine").all("itemref") {
		if !p.Goes() {
			break
		}
		// A chapter has one place, and is read there however often it is named.
		id := ref.get("idref")
		item := items[id]
		if delete(items, id); item == nil || strings.HasPrefix(item.get("media-type"), "image/") {
			continue
		}
		name := inside(main, item.get("href"))
		if locked[name] {
			return failure.New(failure.Refused, "the EPUB document is protected against being copied")
		}
		chapter, err := a.part(name)
		if err != nil {
			return err
		}
		if chapter == nil {
			return fmt.Errorf("it has no %q, which is one of its chapters", name)
		}
		text, element := chapter.at("body"), "section"
		if text.navigates() {
			element = "nav"
		}
		p.tag("<", element)
		p.attributes(text)
		p.tag(">")
		p.markup(text)
		p.tag("</", element, ">\n")
	}
	p.tag("</main>")
	return nil
}

// epubContainer is the part that says where a book's list of its parts is. Only a book has it.
const epubContainer = "META-INF/container.xml"

// inside is the name of the part that an address in the one named leads to.
func inside(name, address string) string {
	address, _, _ = strings.Cut(address, "#")
	if plain, err := url.PathUnescape(address); err == nil {
		address = plain
	}
	return relation{target: address}.from(name)
}

// locked are the parts of a book that are encrypted. Its fonts are in many that anybody
// may read, by one of two ways that are no protection.
func (a *archive) locked() (map[string]bool, error) {
	n, err := a.part("META-INF/encryption.xml")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for d := range n.all("EncryptedData") {
		switch d.at("EncryptionMethod").get("Algorithm") {
		case "http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC":
		default:
			// These are addresses from the root of the book.
			out[inside("", d.at("CipherData", "CipherReference").get("URI"))] = true
		}
	}
	return out, nil
}

// navigates reports whether an element holds navigation, and beside it nothing but headings.
func (n *node) navigates() bool {
	if len(n.within("nav")) == 0 {
		return false
	}
	var beside func(*node) bool
	beside = func(n *node) bool {
		if n.name == "nav" || len(n.name) == 2 && n.name[0] == 'h' && n.name != "hr" {
			return false
		}
		return strings.TrimSpace(n.text) != "" || slices.ContainsFunc(n.kids, beside)
	}
	return !beside(n)
}

// epubAbout takes what a book says about itself.
func (p *page) epubAbout(n *node) {
	p.title = oneLine(n.at("title").content())
	p.language = strings.TrimSpace(n.at("language").content())
	var authors []string
	for c := range n.all("creator") {
		authors = append(authors, oneLine(c.content()))
	}
	p.say("author", strings.Join(authors, ", "))
	p.say("description", plain(n.at("description").content()))
	for d := range n.all("date") {
		// Older books have several, each with what happened then.
		if event := d.get("event"); event == "" || event == "publication" {
			p.say("dcterms.issued", d.content())
			break
		}
	}
	for m := range n.all("meta") {
		if m.get("property") == "dcterms:modified" {
			p.say("dcterms.modified", m.content())
			break
		}
	}
}

var (
	aName      = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]*$`)
	aAttribute = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]*$`)
)

// Elements of XHTML that hold no text for a reader, or whose text a reader of HTML would
// not take for elements, and those that have no end.
var (
	mute = map[string]bool{"script": true, "style": true, "title": true, "template": true, "noscript": true, "svg": true,
		"iframe": true, "noembed": true, "noframes": true, "xmp": true, "plaintext": true, "textarea": true, "select": true,
		"audio": true, "video": true}
	endless = map[string]bool{"br": true, "hr": true, "wbr": true, "col": true}
)

// markup writes what is in an element of XHTML or MathML as HTML. XML is taken apart
// before it is written: "<a/>" is an element with nothing in it there, and in HTML one
// that goes on.
func (p *page) markup(n *node) {
	if n == nil {
		return
	}
	for _, k := range n.kids {
		if !p.Goes() {
			return
		}
		name := strings.ToLower(k.name)
		switch {
		case k.name == "":
			p.text(k.text)
		case mute[name] || k.is("pagebreak"):
		case name == "img":
			// The picture is in the book, and has no address.
			p.text(oneLine(k.get("alt")))
		case name == "a":
			p.reference(k, n.name == "sup")
		case !aName.MatchString(k.name):
			p.markup(k)
		default:
			p.tag("<", name)
			p.attributes(k)
			if p.tag(">"); !endless[name] {
				p.markup(k)
				p.tag("</", name, ">")
			}
		}
	}
}

// reference writes a link. One to a place in the book leads nowhere from outside: what it
// says stays, and goes too when that is only a sign, as where a note leads back.
func (p *page) reference(n *node, raised bool) {
	to := strings.TrimSpace(n.get("href"))
	if outside(to) {
		p.link(to)
		p.markup(n)
		p.tag("</a>")
		return
	}
	text := strings.TrimSpace(n.content())
	if to != "" && text != "" && !strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '*' || r == '†' || r == '‡'
	}) {
		return
	}
	// The number of a note stands higher than the text by its style alone.
	raise := n.is("noteref") && !raised && len(n.within("sup")) == 0
	if raise {
		p.tag("<sup>")
	}
	p.markup(n)
	if raise {
		p.tag("</sup>")
	}
}

// is reports whether an element says that it is something in a book, such as a noteref.
func (n *node) is(what string) bool {
	for _, a := range n.attr {
		if a.Name.Local == "type" && strings.HasSuffix(a.Name.Space, "/ops") || a.Name.Local == "role" {
			for word := range strings.FieldsSeq(a.Value) {
				if strings.TrimPrefix(word, "doc-") == what {
					return true
				}
			}
		}
	}
	return false
}

// leading are the attributes that hold addresses, which are those of parts of the book.
var leading = map[string]bool{"href": true, "src": true, "srcset": true, "data": true, "poster": true, "cite": true, "action": true,
	"formaction": true, "background": true, "longdesc": true, "altimg": true}

// attributes writes those of an element, as long as they say something outside of the book.
func (p *page) attributes(n *node) {
	if n == nil {
		return
	}
	for _, a := range n.attr {
		name := strings.ToLower(a.Name.Local)
		if a.Name.Space != "" && a.Name.Space != "xml" && a.Name.Space != xmlNamespace || !aAttribute.MatchString(name) ||
			name == "xmlns" || name == "style" || strings.HasPrefix(name, "on") || leading[name] {
			continue
		}
		p.tag(" ", name, `="`)
		p.text(a.Value)
		p.tag(`"`)
	}
}

// xmlNamespace is that of the prefix xml, as in xml:lang.
const xmlNamespace = "http://www.w3.org/XML/1998/namespace"
