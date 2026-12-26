package notify

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"html"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
)

// A Message is what a monitor has to tell: one change to a program, and those of a check,
// at least one, to a person.
type Message struct {
	Store   string // the data directory whose numbers the changes have
	Monitor string // its name
	Changes []Change
}

// A Change is what happened to a page. A program gets it as GET /v1/changes gives it.
type Change struct {
	ID         int64 // its number, by which a receiver knows a delivery that comes twice
	URL        string
	Title      string         // the page's, "" when it has none
	Kind       string         // new, changed, removed, failed, recovered or unclear
	At         time.Time      // shown to a person in its own time zone
	Conditions jsontext.Value // for a program: what became of the monitor's; nil when it has none
	Why        []string       // the same for a person: those that are met or cannot be judged, a line each
	Difference jsontext.Value // for a program; nil when there is none
	Text       string         // the same for a person: lines that begin with +, - or a space
	Failure    *failure.Error // why the page cannot be read, nil when it can
}

// id tells a message from every other, and is the same at each attempt.
func (m Message) id() string {
	id := "change-" + m.Store + "-" + strconv.FormatInt(m.Changes[0].ID, 10)
	if last := m.Changes[len(m.Changes)-1]; len(m.Changes) > 1 {
		id += "-" + strconv.FormatInt(last.ID, 10)
	}
	return id
}

// words say what happened, of one page and of several.
var words = []struct{ kind, one, several string }{
	{"changed", "changed", "changed"},
	{"new", "is new", "new"},
	{"removed", "is gone", "gone"},
	{"failed", "cannot be read", "cannot be read"},
	{"recovered", "can be read again", "can be read again"},
	{"unclear", "cannot be judged", "cannot be judged"},
}

func (c Change) says() string {
	for _, w := range words {
		if w.kind == c.Kind {
			return w.one
		}
	}
	return c.Kind
}

// title is the message on one line, as text.
func (m Message) title() string {
	if len(m.Changes) == 1 {
		c := m.Changes[0]
		return line(m.Monitor+": "+line(cmp.Or(c.Title, c.URL), 120)+" "+c.says(), maxTitle)
	}
	var counts []string
	for _, w := range words {
		n := 0
		for _, c := range m.Changes {
			if c.Kind == w.kind {
				n++
			}
		}
		if n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", n, w.several))
		}
	}
	return line(m.Monitor+": "+strings.Join(counts, ", "), maxTitle)
}

const (
	maxTitle = 200
	maxWhy   = 1000 // of a condition with its values
)

// A piece is a part of a message that has one form. Whatever its text holds is only text:
// every destination's form is made of pieces, and escapes each.
type piece struct {
	text  string
	bold  bool
	block bool   // lines of a difference, shown as they are
	href  string // where it leads, "" for nowhere
}

// pieces are what a message says of one change, alone if it is the only one.
func (c Change) pieces(alone bool) []piece {
	when := " · " + c.At.Format("2 Jan 2006, 15:04 MST")
	var out []piece
	if alone {
		out = []piece{{text: tidy(c.URL), href: href(c.URL)}, {text: when}}
	} else {
		out = []piece{{text: line(cmp.Or(c.Title, c.URL), maxTitle), bold: true, href: href(c.URL)}, {text: " " + c.says() + when}}
	}
	if c.Failure != nil {
		out = append(out, piece{text: "\n" + tidy(c.Failure.Message)})
	}
	for _, why := range c.Why {
		out = append(out, piece{text: "\n" + line(why, maxWhy)})
	}
	if text := strings.Trim(tidy(c.Text), "\n"); text != "" {
		out = append(out, piece{text: "\n"}, piece{text: text, block: true})
	}
	return out
}

// body is what a message says of its changes, within a limit of what size measures. A
// change that says much leaves room for the others.
func (m Message) body(size func(piece) int, limit int) []piece {
	changes, sizes := make([][]piece, len(m.Changes)), make([]int, len(m.Changes))
	between := piece{text: "\n\n"}
	left := limit - (len(m.Changes)-1)*size(between)
	for i, c := range m.Changes {
		changes[i] = c.pieces(len(m.Changes) == 1)
		for _, p := range changes[i] {
			sizes[i] += size(p)
		}
	}
	share := limit
	for i, n := range slices.Sorted(slices.Values(sizes)) {
		if fair := left / (len(sizes) - i); n > fair {
			share = max(fair, minShare)
			break
		}
		left -= n
	}
	var out []piece
	for i, pieces := range changes {
		if i > 0 {
			out = append(out, between)
		}
		out = append(out, fit(pieces, size, share)...)
	}
	return fit(out, size, limit)
}

// minShare is the least a change gets of a message. When there are too many, the last ones
// are left out instead.
const minShare = 300

var shortened = piece{text: "\n… (shortened)"}

// fit shortens pieces to a limit, and says so at their end.
func fit(pieces []piece, size func(piece) int, limit int) []piece {
	total := 0
	for _, p := range pieces {
		total += size(p)
	}
	if total <= limit {
		return pieces
	}
	room := limit - size(shortened)
	var out []piece
	for _, p := range pieces {
		if n := size(p); n <= room {
			out, room = append(out, p), room-n
			continue
		}
		if p.text = cut(p, size, room); p.text != "" {
			out = append(out, p)
		}
		break
	}
	return append(out, shortened)
}

// cut is as much of a piece's text as fits, a difference by its lines.
func cut(p piece, size func(piece) int, room int) string {
	// No form is shorter than its text has characters.
	var ends []int
	for i := range p.text {
		if len(ends) > max(room, 0) {
			break
		}
		ends = append(ends, i)
	}
	whole := p.text
	n := sort.Search(len(ends), func(i int) bool {
		p.text = whole[:ends[i]]
		return size(p) > room
	})
	if n <= 1 {
		return ""
	}
	text := whole[:ends[n-1]]
	if end := strings.LastIndexByte(text, '\n'); p.block && end > 0 && whole[len(text)] != '\n' {
		text = text[:end]
	}
	return strings.TrimRight(text, "\n")
}

// write is a message in one of the forms below.
func write(pieces []piece, form func(piece) string) string {
	var b strings.Builder
	for _, p := range pieces {
		b.WriteString(form(p))
	}
	return b.String()
}

// characters measures a form as chat services count: a character beyond the 65,536 first
// ones is two.
func characters(form func(piece) string) func(piece) int {
	return func(p piece) int { return utf16Len(form(p)) }
}

func bytes(form func(piece) string) func(piece) int {
	return func(p piece) int { return len(form(p)) }
}

func utf16Len(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// asPlain is a piece as plain text.
func asPlain(p piece) string {
	if p.href != "" && p.href != p.text {
		return p.text + " (" + p.href + ")"
	}
	return p.text
}

// asHTML is a piece in the tags that both mail programs and Telegram know.
func asHTML(p piece) string {
	text := html.EscapeString(p.text)
	if p.block {
		return `<pre><code class="language-diff">` + text + "</code></pre>"
	}
	if p.href != "" {
		text = `<a href="` + html.EscapeString(p.href) + `">` + text + "</a>"
	}
	if p.bold {
		text = "<b>" + text + "</b>"
	}
	return text
}

var mention = regexp.MustCompile(`\B@\b`)

// asTelegram is a piece in Telegram's HTML. Telegram takes @name for a mention wherever
// it stands but in code; a word joiner, which is not seen, keeps it from that.
func asTelegram(p piece) string {
	if !p.block {
		p.text = mention.ReplaceAllString(p.text, "@\u2060")
	}
	return asHTML(p)
}

// asDiscord is a piece in Discord's Markdown, in which a backslash before any ASCII
// punctuation makes it that character alone.
func asDiscord(p piece) string {
	if p.block {
		return "```diff\n" + strings.ReplaceAll(p.text, "``", "`\u2060`") + "\n```"
	}
	var b strings.Builder
	for _, r := range p.text {
		if r > ' ' && r < 0x7f && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	text := b.String()
	switch {
	case p.href != "" && p.href == p.text:
		text = "<" + p.href + ">"
	case p.href != "":
		// The angle brackets keep Discord from adding a preview.
		text = "[" + text + "](<" + p.href + ">)"
	}
	if p.bold {
		text = "**" + text + "**"
	}
	return text
}

// asSlack gives pieces as the elements of a rich text block, in which a text is not
// parsed. A difference is an element beside the sections, which breaks the line itself.
func asSlack(pieces []piece) []any {
	type style struct {
		Bold bool `json:"bold,omitzero"`
	}
	type element struct {
		Type     string `json:"type"`
		URL      string `json:"url,omitzero"`
		Text     string `json:"text,omitzero"`
		Style    style  `json:"style,omitzero"`
		Elements []any  `json:"elements,omitzero"`
	}
	var out, section []any
	end := func() {
		if len(section) > 0 {
			out, section = append(out, element{Type: "rich_text_section", Elements: section}), nil
		}
	}
	for i, p := range pieces {
		if p.block {
			end()
			out = append(out, element{Type: "rich_text_preformatted", Elements: []any{element{Type: "text", Text: p.text}}})
			continue
		}
		if i > 0 && pieces[i-1].block {
			p.text = strings.TrimPrefix(p.text, "\n")
		}
		if i+1 < len(pieces) && pieces[i+1].block {
			p.text = strings.TrimSuffix(p.text, "\n")
		}
		if p.text == "" {
			continue
		}
		e := element{Type: "text", Text: p.text, Style: style{p.bold}}
		if p.href != "" {
			e.Type, e.URL = "link", p.href
		}
		section = append(section, e)
	}
	end()
	return out
}

func slackSize(p piece) int { return utf16Len(p.text) + utf16Len(p.href) }

// href is an address a link may lead to, with every character encoded that a form could
// take for its end; "" when it is none.
func href(text string) string {
	u, err := address.Parse(text)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, c := range []byte(u.String()) {
		if c <= ' ' || c >= 0x7f || strings.IndexByte("()<>\"'`|\\", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// tidy is a text without what is not one: control characters and broken UTF-8.
func tidy(text string) string {
	text = strings.ReplaceAll(strings.ToValidUTF8(text, "\ufffd"), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r':
			return '\n'
		case unicode.IsControl(r) && r != '\n' && r != '\t':
			return -1
		}
		return r
	}, text)
}

// line is a text on one line, of so many characters at most.
func line(text string, most int) string {
	text = strings.Join(strings.Fields(tidy(text)), " ")
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most-1]) + "…"
}
