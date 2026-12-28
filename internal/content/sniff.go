package content

import (
	"bytes"
	"slices"
	"unicode/utf8"
)

// htmlTags begin a body a browser takes for HTML when it is served without a type, each
// followed by a space or a ">" (WHATWG MIME Sniffing, identifying an unknown type).
var htmlTags = []string{"<!DOCTYPE HTML", "<HTML", "<HEAD", "<SCRIPT", "<IFRAME", "<H1", "<DIV", "<FONT", "<TABLE", "<A",
	"<STYLE", "<TITLE", "<B", "<BODY", "<BR", "<P", "<!--"}

// sniff is the type a body served without one shows, as a browser identifies it, but for the
// byte order mark that many programs begin a page with when they save it: a browser takes what
// has one for plain text, unless the file's name says otherwise.
func sniff(body []byte) string {
	head := bytes.TrimPrefix(body[:min(len(body), 1445)], []byte("\ufeff"))
	rest := bytes.TrimLeft(head, "\t\n\f\r ")
	for _, tag := range htmlTags {
		if len(rest) > len(tag) && bytes.EqualFold(rest[:len(tag)], []byte(tag)) && (rest[len(tag)] == ' ' || rest[len(tag)] == '>') {
			return "text/html"
		}
	}
	for prefix, kind := range map[string]string{"<?xml": "text/xml", "%PDF-": "application/pdf", "%!PS-Adobe-": "application/postscript"} {
		if bytes.HasPrefix(head, []byte(prefix)) {
			return kind
		}
	}
	if binary(head) {
		return "application/octet-stream"
	}
	return "text/plain"
}

// binary reports whether there are bytes that no text has.
func binary(head []byte) bool {
	return slices.ContainsFunc(head, func(b byte) bool {
		return b <= 0x08 || b == 0x0B || (b >= 0x0E && b <= 0x1A) || (b >= 0x1C && b <= 0x1F)
	})
}

// isText reports whether a body in UTF-8 is a text, whatever its type says: many texts have
// a type that does not begin with text/, and servers give a .ts file one of video.
func isText(body []byte) bool { return len(body) > 0 && utf8.Valid(body) && !binary(body) }
