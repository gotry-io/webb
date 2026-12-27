package content

import (
	"bytes"
	"regexp"

	"golang.org/x/net/html"
)

// A Scout looks for a script in a page that is still arriving, as far as one can be told
// before the page is taken apart.
type Scout struct {
	rest []byte // of what came: the beginning of a tag, perhaps
}

var scriptTag = regexp.MustCompile(`(?i)<script[\s/>]`)

const longestTag = 64 << 10

// Sees takes the next part of the page, and reports whether a script begins in it.
func (s *Scout) Sees(part []byte) bool {
	s.rest = append(s.rest, part...)
	for {
		at := scriptTag.FindIndex(s.rest)
		if at == nil {
			s.rest = bytes.Clone(s.rest[max(0, len(s.rest)-len("<script")):])
			return false
		}
		s.rest = s.rest[at[0]:]
		end := bytes.IndexByte(s.rest, '>')
		if end < 0 {
			if len(s.rest) > longestTag {
				s.rest = nil
			}
			return false
		}
		z := html.NewTokenizer(bytes.NewReader(s.rest[:end+1]))
		z.Next()
		if isScript(attribute(&html.Node{Attr: z.Token().Attr}, "type")) {
			return true
		}
		s.rest = s.rest[end+1:]
	}
}
