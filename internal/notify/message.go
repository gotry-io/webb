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
	"github.com/gotry-io/webb/internal/chars"
	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/failure"
)

// A Message is what a monitor has to tell: one change to a program, and those of a check,
// at least one, to a person. Or it tells that a crawl has ended.
type Message struct {
	Monitor string // its name
	Changes []Change
	Picture *Picture // for a person, nil when there is none
	Crawl   *Crawl   // nil for what a monitor has to tell

	tested time.Time // when a test was asked for, zero for any other message
}

// Test is a message that tells nothing, for a person or a program to see that it arrives.
func Test(at time.Time) Message { return Message{tested: at} }

func (m Message) test() bool { return !m.tested.IsZero() }

// aTest is what a test says.
const aTest = "This is a test. What the monitors of this server find is sent here."

// A Picture shows one of the changes: what the page looked like and what it looks like, or
// where on the page what changed stands.
type Picture struct {
	Change int64 // its number
	Data   []byte
	Type   string // "image/png" or "image/jpeg"
	Says   string // what it shows, for who does not see it
}

// file is a name for it.
func (p *Picture) file() string { return "screenshot." + strings.TrimPrefix(p.Type, "image/") }

// A Change is what happened to a page. A program gets it as GET /v1/changes gives it.
type Change struct {
	ID         int64  // its number
	Name       string // its id for a program, which no other server's change has
	URL        string
	Final      string         // for a program: where it was read from after redirects, "" when it was not read
	Type       string         // for a program: the type of what was read, "" when nothing was
	Title      string         // the page's, "" when it has none
	Kind       string         // as in GET /v1/changes, but for initial, of which nobody is told
	At         time.Time      // shown to a person in its own time zone
	Conditions jsontext.Value // for a program: what became of the monitor's; nil when it has none
	Model      jsontext.Value // for a program: what a language model said of it, nil when none was asked
	Why        []string       // both for a person, a line each: the conditions that are met or cannot be judged, and the model's words
	Difference jsontext.Value // for a program; nil when there is none
	Screenshot jsontext.Value // for a program: where on a picture that stands, or why there is none; nil when none was asked for
	Expired    bool           // what the change held is gone
	Entries    []compare.News // the same for a person: the entries of a list,
	Others     string         // what is said of those that meet no condition, "" for none,
	Text       string         // and the rest, in lines that begin with +, - or a space
	Failure    *failure.Error // why the page cannot be read, nil when it can
}

// A Crawl is one that has ended.
type Crawl struct {
	ID         string
	URL        string // where it started, "" when it read a list of pages
	State      string // completed, failed or cancelled
	Read       int    // pages, and those that
	Failed     int    // could not be read,
	Disallowed int    // a robots.txt asks not to read,
	Left       int    // and were found and not read
	Ended      time.Time
	Expires    time.Time      // when its pages are deleted
	Failure    *failure.Error // why it failed
	Standing   jsontext.Value // for a program: the crawl as GET /v1/crawls/{id} gives it
}

// pieces are what a message says of a crawl.
func (c *Crawl) pieces() []piece {
	const minute = "2 Jan 2006, 15:04 MST"
	start := piece{text: "A list of pages"}
	if c.URL != "" {
		start = piece{text: chars.Clean(c.URL), href: href(c.URL)}
	}
	pages := func(n int) string {
		if n == 1 {
			return "1 page"
		}
		return strconv.Itoa(n) + " pages"
	}
	came := "\n" + pages(c.Read) + " read"
	for _, of := range []struct {
		n    int
		what string
	}{{c.Failed, "could not be read"}, {c.Disallowed, "left out by robots.txt"}, {c.Left, "found and not read"}} {
		if of.n > 0 {
			came += fmt.Sprintf(", %d %s", of.n, of.what)
		}
	}
	out := []piece{start, {text: " · " + c.Ended.Format(minute) + came}}
	if c.Failure != nil {
		out = append(out, piece{text: "\n" + chars.Clean(c.Failure.Message)})
	}
	if c.Read+c.Failed > 0 {
		out = append(out, piece{text: "\nGET /v1/crawls/" + c.ID + "/pages gives them until " + c.Expires.Format(minute)})
	}
	return out
}

// id tells a message from every other, and is the same at each attempt.
func (m Message) id() string {
	if m.test() {
		return "test-" + strconv.FormatInt(m.tested.UnixNano(), 10)
	}
	if m.Crawl != nil {
		return "crawl-" + m.Crawl.ID
	}
	id := "change-" + m.Changes[0].Name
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

// ofEntries reports whether all that changed is the entries of a list.
func (c Change) ofEntries() bool { return c.Kind == "changed" && len(c.Entries) > 0 && c.Text == "" }

func (c Change) says() string {
	if c.ofEntries() {
		return "has " + counted(c.Entries)
	}
	for _, w := range words {
		if w.kind == c.Kind {
			return w.one
		}
	}
	return c.Kind
}

// counted says how many entries came, changed and left, as in "2 new entries, 1 changed".
func counted(entries []compare.News) string {
	var out []string
	for _, w := range []struct {
		op   compare.Fate
		what string
	}{{compare.Came, "new"}, {compare.Turned, "changed"}, {compare.Gone, "gone"}} {
		n := 0
		for _, e := range entries {
			if e.Op == w.op {
				n++
			}
		}
		if n == 0 {
			continue
		}
		noun := "entries"
		if n == 1 {
			noun = "entry"
		}
		switch {
		case out != nil:
			out = append(out, fmt.Sprintf("%d %s", n, w.what))
		case w.op == compare.Gone:
			out = append(out, fmt.Sprintf("%d %s %s", n, noun, w.what))
		default:
			out = append(out, fmt.Sprintf("%d %s %s", n, w.what, noun))
		}
	}
	return strings.Join(out, ", ")
}

// title is the message on one line, as text.
func (m Message) title() string {
	if m.test() {
		return "webb: a test message"
	}
	if m.Crawl != nil {
		return "crawl of " + line(cmp.Or(m.Crawl.URL, "a list"), maxTitle-30) + ": " + m.Crawl.State
	}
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

// leads is where one leads who wants to see what happened, "" when that is in several
// places.
func (m Message) leads() string {
	if m.Crawl != nil {
		return href(m.Crawl.URL)
	}
	if len(m.Changes) != 1 {
		return ""
	}
	switch c := m.Changes[0]; {
	case c.ofEntries() && len(c.Entries) == 1 && c.Entries[0].Op != compare.Gone:
		return cmp.Or(href(c.Entries[0].URL), href(c.URL))
	default:
		return href(c.URL)
	}
}

// mood is what sign or color an Apprise server gives a message.
func (m Message) mood() string {
	all := func(kind string) bool {
		return len(m.Changes) > 0 && !slices.ContainsFunc(m.Changes, func(c Change) bool { return c.Kind != kind })
	}
	switch {
	case all("failed"), m.Crawl != nil && m.Crawl.State == "failed":
		return "failure"
	case all("recovered"), m.Crawl != nil && m.Crawl.State == "completed":
		return "success"
	}
	return "info"
}

const (
	maxTitle = 200
	maxLine  = 1000 // of a condition with its values, or of what an entry says
)

// A piece is a part of a message that has one form. Whatever its text holds is only text:
// every destination's form is made of pieces, and escapes each.
type piece struct {
	text  string
	bold  bool
	block bool   // lines of a difference, shown as they are
	href  string // where it leads, "" for nowhere
}

// pieces are what a message says of one change, alone if it is the only one, and shown if
// the message's picture is of it.
func (c Change) pieces(alone, shown bool) []piece {
	when := " · " + c.At.Format("2 Jan 2006, 15:04 MST")
	var out []piece
	if alone {
		out = []piece{{text: chars.Clean(c.URL), href: href(c.URL)}, {text: when}}
	} else {
		out = []piece{{text: line(cmp.Or(c.Title, c.URL), maxTitle), bold: true, href: href(c.URL)}, {text: " " + c.says() + when}}
	}
	if c.Failure != nil {
		out = append(out, piece{text: "\n" + chars.Clean(c.Failure.Message)})
	}
	for _, why := range c.Why {
		out = append(out, piece{text: "\n" + line(why, maxLine)})
	}
	for _, e := range c.Entries {
		out = append(out, piece{text: "\n" + e.Mark() + " "}, piece{text: line(e.Name, maxLine), href: href(e.URL)})
		for _, about := range e.About {
			out = append(out, piece{text: "\n  " + line(about, maxLine)})
		}
	}
	if c.Others != "" {
		out = append(out, piece{text: "\n  " + c.Others})
	}
	if shown && !alone {
		out = append(out, piece{text: "\nThe picture shows this page."})
	}
	if text := strings.Trim(chars.Clean(c.Text), "\n"); text != "" {
		out = append(out, piece{text: "\n"}, piece{text: text, block: true})
	}
	return out
}

// body is what a message says of its changes, within a limit of what size measures. A
// change that says much leaves room for the others.
func (m Message) body(size func(piece) int, limit int) []piece {
	if m.test() {
		return []piece{{text: aTest}}
	}
	if m.Crawl != nil {
		return fit(m.Crawl.pieces(), size, limit)
	}
	changes, sizes := make([][]piece, len(m.Changes)), make([]int, len(m.Changes))
	between := piece{text: "\n\n"}
	left := limit - (len(m.Changes)-1)*size(between)
	for i, c := range m.Changes {
		changes[i] = c.pieces(len(m.Changes) == 1, m.Picture != nil && m.Picture.Change == c.ID)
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

// line is a text on one line, of so many characters at most.
func line(text string, most int) string {
	text = strings.Join(strings.Fields(chars.Clean(text)), " ")
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most-1]) + "…"
}
