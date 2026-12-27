// Package chars says which characters a text may hold that comes from outside
// (docs/design/reading.md, Characters).
package chars

import (
	"strings"
	"unicode/utf8"
)

// What an unwanted character gives way to.
const (
	kept    = -1
	dropped = 0
)

// instead is what stands in place of a character, or kept.
func instead(r rune) rune {
	switch {
	case r == '\t' || r == '\n':
		return kept
	case r == '\r':
		return '\n'
	case r == '\v' || r == '\f' || r == '\u0085':
		return ' '
	case r < ' ' || r >= '\u007f' && r < '\u00a0' || r == '\u202d' || r == '\u202e':
		return dropped
	}
	return kept
}

// Clean is a text without the characters that no text needs, and that do something to who
// shows it: control characters, with which a terminal is told to change its title or what
// it holds, and the two that turn letters around against their own direction, so that what
// is read is not what is there. Tabs and line breaks stay, a carriage return is a line
// break, and what is no UTF-8 becomes U+FFFD.
func Clean(s string) string {
	return rewrite(s, func(b *strings.Builder, r rune, rest string) {
		switch to := instead(r); {
		case r == '\r' && strings.HasPrefix(rest, "\n"):
		case to != dropped:
			b.WriteRune(to)
		}
	})
}

// CleanName is the name of an element or an attribute without them. U+FFFD stands in place of
// each, so that a name with one becomes no other: neither "script" nor two with a space
// between them.
func CleanName(s string) string {
	return rewrite(s, func(b *strings.Builder, _ rune, _ string) { b.WriteRune(utf8.RuneError) })
}

// CleanAddress is an address without them: they are written as an address writes a byte that
// means nothing in it, and what it leads to stays the same.
func CleanAddress(s string) string {
	const digits = "0123456789ABCDEF"
	return rewrite(s, func(b *strings.Builder, r rune, _ string) {
		for _, c := range []byte(string(r)) {
			b.Write([]byte{'%', digits[c>>4], digits[c&15]})
		}
	})
}

// rewrite has instead write what stands in place of each character that is not kept.
func rewrite(s string, write func(b *strings.Builder, r rune, rest string)) string {
	var b strings.Builder
	from := 0 // what was not written yet
	for at := 0; at < len(s); {
		if c := s[at]; c >= ' ' && c < 0x7f || c == '\n' || c == '\t' {
			at++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[at:])
		wrong := r == utf8.RuneError && size == 1
		if !wrong && instead(r) == kept {
			at += size
			continue
		}
		b.WriteString(s[from:at])
		if at += size; wrong {
			b.WriteRune(utf8.RuneError)
		} else {
			write(&b, r, s[at:])
		}
		from = at
	}
	if from == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}
