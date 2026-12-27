package content

import (
	"bytes"
	"mime"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

// Decode is a text response other than HTML in UTF-8. A type that is no text's by its name
// is in it already, unless it says otherwise: what is not UTF-8 there is no text.
func Decode(body []byte, contentType string) []byte {
	if kind, params, _ := mime.ParseMediaType(contentType); params["charset"] != "" || strings.HasPrefix(kind, "text/") {
		return inUTF8(body, contentType)
	}
	return bytes.TrimPrefix(body, []byte("\ufeff"))
}

// UTF8 is a text response in UTF-8, whatever encoding it is in.
func UTF8(body []byte, contentType string) string { return string(inUTF8(body, contentType)) }

func inUTF8(body []byte, contentType string) []byte {
	encoding, _ := charset.Lookup(encodingOf(body, contentType))
	out, err := encoding.NewDecoder().Bytes(body)
	if err != nil {
		return body
	}
	return bytes.TrimPrefix(out, []byte("\ufeff"))
}

// encodingOf is the encoding a response names, by its byte order mark, its header or the head
// of its page, or the one it shows.
func encodingOf(body []byte, contentType string) string {
	switch {
	case bytes.HasPrefix(body, []byte("\ufeff")):
		return "utf-8"
	case bytes.HasPrefix(body, []byte{0xfe, 0xff}):
		return "utf-16be"
	case bytes.HasPrefix(body, []byte{0xff, 0xfe}):
		return "utf-16le"
	}
	_, params, _ := mime.ParseMediaType(contentType)
	if _, name := charset.Lookup(params["charset"]); name != "" {
		return name
	}
	if isHTML(TypeOf(body, contentType)) {
		if name := namedInHead(body); name != "" {
			return name
		}
	}
	if showsUTF8(body) {
		return "utf-8"
	}
	return "windows-1252"
}

// inHead are the elements that a head holds, and those that hold it.
var inHead = map[atom.Atom]bool{
	atom.Html: true, atom.Head: true, atom.Title: true, atom.Meta: true, atom.Link: true, atom.Base: true,
	atom.Script: true, atom.Noscript: true, atom.Style: true, atom.Template: true,
}

// prescanned is how far browsers look for an encoding in a page whose head is shorter.
const prescanned = 1024

// charsetIn finds the encoding in the content of a meta element that stands for a header.
var charsetIn = regexp.MustCompile(`(?i)charset\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s;"']+))`)

// namedInHead is the encoding that a page names in a meta element, or "". As in browsers,
// a page in UTF-16 would not have come this far, and one that says so is in UTF-8.
func namedInHead(body []byte) string {
	z := html.NewTokenizer(bytes.NewReader(body))
	for at := 0; ; at += len(z.Raw()) {
		kind := z.Next()
		if kind == html.ErrorToken {
			return ""
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := z.Token()
		if at >= prescanned && !inHead[tag.DataAtom] {
			return ""
		}
		if tag.DataAtom != atom.Meta {
			continue
		}
		said, content, header := "", "", false
		for _, a := range tag.Attr {
			switch a.Key {
			case "charset":
				said = a.Val
			case "content":
				content = a.Val
			case "http-equiv":
				header = strings.EqualFold(a.Val, "content-type")
			}
		}
		if m := charsetIn.FindStringSubmatch(content); said == "" && header && m != nil {
			said = m[1] + m[2] + m[3]
		}
		if _, name := charset.Lookup(said); strings.HasPrefix(name, "utf-16") {
			return "utf-8"
		} else if name != "" {
			return name
		}
	}
}

// showsUTF8 says whether most of a text beyond ASCII is well-formed UTF-8. Hardly anything in
// another encoding is, while a page in UTF-8 may hold a letter that was cut in two.
func showsUTF8(body []byte) bool {
	letters, broken := 0, 0
	for i := 0; i < len(body); {
		if body[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, size := utf8.DecodeRune(body[i:])
		if r == utf8.RuneError && size == 1 {
			broken++
		} else {
			letters++
		}
		i += size
	}
	return letters >= broken
}
