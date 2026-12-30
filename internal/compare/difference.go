package compare

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A Difference is what changed on a page. Its JSON is for programs, and Text for people.
type Difference struct {
	Parts   []Part  `json:"parts,omitzero"`   // of the Markdown
	Fields  []Field `json:"fields,omitzero"`  // by name
	Entries []Entry `json:"entries,omitzero"` // of which something is told, those held back last
	Areas   []Area  `json:"areas,omitzero"`   // of the page's picture, from the top down
	// Proxy is there when the page was read through another of several than before, nil else.
	Proxy *Proxies `json:"proxy,omitzero"`

	Added    int `json:"added,omitzero"`     // lines of the Markdown that came
	Removed  int `json:"removed,omitzero"`   // and that went
	CutCount int `json:"cut_count,omitzero"` // lines, fields, entries and areas that changed and are left out here

	size int  // in bytes
	lost bool // a line or a value is shortened in what changed, and not only around it
	// before are size and CutCount without the entries, nil until these are listed.
	before *[2]int
}

// Proxies are those that two readings came through. A site may show each country a page of
// its own.
type Proxies struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// A Part is a stretch of a page in which lines changed, with some that did not around
// them.
type Part struct {
	Under []string `json:"under,omitzero"` // the headings it stands under, the page's own first
	Lines []Line   `json:"lines"`
}

// An Op says what became of a line.
type Op string

const (
	Kept    Op = "same"
	Added   Op = "added"
	Removed Op = "removed"
	Moved   Op = "moved" // only among what is set aside
)

// A Line is a line of a page's Markdown.
type Line struct {
	Op   Op     `json:"op"`
	Text string `json:"text"`
	// Words are the text in pieces, where the line took the place of one much like it.
	Words []Words `json:"words,omitzero"`
	Cut   bool    `json:"cut,omitzero"` // the text is shortened, where it holds "…"
}

// An Edit is a line of the Markdown that came or went, as it stands there.
type Edit struct {
	Op   Op // Added or Removed
	Text string
	Code bool // it stands in a block of code

	at    int    // among the lines that are held from now on, and of one that went where it stood
	other string // the line it took the place of, or that took its, "" for none
}

// Words are a piece of a line, and whether the other line lacks it.
type Words struct {
	Text    string `json:"text"`
	Changed bool   `json:"changed,omitzero"`
}

// A Field is a value that changed.
type Field struct {
	Name   string         `json:"name"`
	Before jsontext.Value `json:"before"`
	After  jsontext.Value `json:"after"`
	Cut    bool           `json:"cut,omitzero"` // a long text is shortened, where it holds "…"
	// Currency is the one that a product's price is in.
	Currency string `json:"currency,omitzero"`
}

// What a difference holds at most. Whoever wants more has both contents.
const (
	around     = 2      // lines that did not change, on either side
	mostLines  = 300    // with those around
	mostBeside = 20     // lines that change again and again, in the same stretch as something new
	mostText   = 60_000 // bytes of all lines, fields and entries, about as JSON has them
	mostWords  = 100    // pieces of a line; one that changed in more places is shown whole
	bytesEach  = 30     // of JSON around each of them, and around each piece of a line
	longLine   = 2_000  // bytes of a line or a value
	longAround = 300    // bytes of a line that did not change
	longSame   = 120    // bytes of what did not change within a line that did
)

// A shown line is one of the page as a difference goes through it.
type shown struct {
	op    Op
	line  *line
	other *line // the one it took the place of, or that took its
	news  bool
}

// show puts the changes of a page's lines into the difference, as far as there is room, and
// returns all of them.
func (d *Difference) show(held, now []line, changes []change) (edits []Edit) {
	var all []shown
	keep := func(lines []line) {
		for i := range lines {
			all = append(all, shown{op: Kept, line: &lines[i]})
		}
	}
	at := 0
	for i := range changes {
		c := &changes[i]
		keep(now[at:c.b0])
		at = c.b1
		switch c.fate {
		case waits:
			keep(held[c.a0:c.a1])
		case dropped:
			keep(now[c.b0:c.b1])
		case told:
			all = append(all, shownOf(held, now, c)...)
		}
	}
	keep(now[at:])

	// Lines around a change are of its own section, whose headings are told with it.
	near := make([]bool, len(all))
	var in, was outline
	section := make([]int, len(all)) // the place of its heading
	last, stands := -1, 0
	for i, s := range all {
		var f form
		if s.op != Added {
			f = was.next(s.line.said)
		}
		if s.op != Removed {
			if f = in.next(s.line.said); f == heading {
				last = i
			}
		}
		section[i] = last
		if s.op != Kept {
			e := Edit{Op: s.op, Text: s.line.text, Code: f == code, at: stands}
			if s.other != nil {
				e.other = s.other.text
			}
			edits = append(edits, e)
		}
		if s.op != Removed {
			stands++
		}
	}
	for i := range all {
		if !all[i].news {
			continue
		}
		near[i] = true
		for n := i - 1; n >= max(0, i-around) && section[n] == section[i] && section[n] != n; n-- {
			near[n] = true
		}
		for n := i + 1; n <= min(len(all)-1, i+around) && section[n] == section[i]; n++ {
			near[n] = true
		}
	}
	// What changes again and again is not told of later once the stretch it stands in is told.
	// So it is told here, but for a page in another edition, in which it would bury the news.
	var beside []int
	for i, s := range all {
		if s.op != Kept && !near[i] {
			beside = append(beside, i)
		}
	}
	if len(beside) <= mostBeside {
		for _, i := range beside {
			near[i] = true
		}
	}
	var under under
	lines, open := 0, false
	for i, s := range all {
		if s.op != Kept {
			if s.op == Added {
				d.Added++
			} else {
				d.Removed++
			}
		}
		above := under // before this line, which may be a heading itself
		if s.op != Removed {
			under.next(s.line.said)
		}
		if !near[i] || lines == mostLines || d.size > mostText {
			if s.op != Kept {
				d.CutCount++
			}
			open = false
			continue
		}
		if !open {
			p := Part{Under: above.headings(s.line.said)}
			for _, h := range p.Under {
				d.size += len(h) + bytesEach
			}
			d.Parts = append(d.Parts, p)
			open = true
		}
		l, lost := s.shorten()
		d.lost = d.lost || lost
		p := &d.Parts[len(d.Parts)-1]
		p.Lines = append(p.Lines, l)
		d.size += len(l.Text) + bytesEach
		for _, w := range l.Words {
			d.size += len(w.Text) + bytesEach
		}
		lines++
	}
	return edits
}

// shownOf are the lines of a change, each that came right behind the one it took the
// place of.
func shownOf(held, now []line, c *change) (out []shown) {
	next := 0
	came := func(until int) {
		for ; next < until; next++ {
			s := shown{op: Added, line: &now[c.b0+next], news: c.came[next] == news}
			if c.came[next] == moved {
				s.op = Kept
			}
			out = append(out, s)
		}
	}
	for i, m := range c.gone {
		if m == moved {
			continue
		}
		s := shown{op: Removed, line: &held[c.a0+i], news: m == news}
		if to := c.pairs[i]; to >= 0 {
			came(to)
			next++
			s.other = &now[c.b0+to]
			// One says little without the other.
			s.news = s.news || c.came[to] == news
			out = append(out, s, shown{Added, s.other, s.line, s.news})
			continue
		}
		out = append(out, s)
	}
	came(len(c.came))
	return out
}

// shorten makes a line of the difference, and reports whether something that changed is not
// in it.
func (s shown) shorten() (l Line, lost bool) {
	l.Op = s.op
	switch {
	case s.op == Kept:
		l.Text, l.Cut = head(s.line.text, longAround)
	case s.other == nil:
		l.Text, l.Cut = head(s.line.text, longLine)
		lost = l.Cut
	default:
		l.Words, l.Cut, lost = shortened(changedWords(s.line.text, s.other.text))
		for _, w := range l.Words {
			l.Text += w.Text
		}
		if len(l.Words) > mostWords {
			l.Words = nil
		}
	}
	return l, lost
}

// changedWords takes a line apart into what the other has too and what it has not.
func changedWords(text, other string) []Words {
	names := table{}
	mine, theirs := words(text), words(other)
	var out []Words
	add := func(said []string, changed bool) {
		piece := strings.Join(said, "")
		if piece == "" {
			return
		}
		last := len(out) - 1
		// White space between two changed words belongs to them.
		if last > 0 && changed && !out[last].Changed && strings.TrimSpace(out[last].Text) == "" {
			out[last-1].Text += out[last].Text + piece
			out = out[:last]
			return
		}
		out = append(out, Words{piece, changed})
	}
	at := 0
	for _, h := range diff(names.words(mine), names.words(theirs)) {
		add(mine[at:h.a0], false)
		add(mine[h.a0:h.a1], true)
		at = h.a1
	}
	add(mine[at:], false)
	return out
}

// shortened leaves out of a long line most of what did not change, and reports whether it
// had to leave out some of what did.
func shortened(said []Words) (out []Words, cut, lost bool) {
	size := 0
	for _, w := range said {
		size += len(w.Text)
	}
	if size <= longLine/4 {
		return said, false, false
	}
	size = 0
	for i, w := range said {
		if size > longLine {
			return append(out, Words{Text: "…"}), true, true
		}
		if w.Changed {
			var short bool
			w.Text, short = head(w.Text, longLine)
			cut, lost = cut || short, lost || short
		} else if len(w.Text) > longSame {
			begin, end := "", ""
			if i > 0 {
				begin, _ = head(w.Text, longSame/2)
				begin = strings.TrimSuffix(begin, "…")
			}
			if i < len(said)-1 {
				end = tail(w.Text, longSame/2)
			}
			w.Text, cut = begin+"…"+end, true
		}
		size += len(w.Text)
		out = append(out, w)
	}
	return out, cut, lost
}

// head is the beginning of a text, of so many bytes at most, and whether that is less
// than the whole. "…" stands for the rest.
func head(text string, most int) (string, bool) {
	if len(text) <= most {
		return text, false
	}
	for most > 0 && !utf8.RuneStart(text[most]) {
		most--
	}
	return text[:most] + "…", true
}

func tail(text string, most int) string {
	from := max(0, len(text)-most)
	for from < len(text) && !utf8.RuneStart(text[from]) {
		from++
	}
	return text[from:]
}

// under follows the headings a line stands under.
type under struct {
	outline
	open []string
}

func (u *under) next(said string) {
	if u.outline.next(said) == heading {
		u.open = append(u.above(levelOf(said)), said)
	}
}

// above are the open headings over one of a level.
func (u *under) above(level int) []string {
	n := len(u.open)
	for n > 0 && levelOf(u.open[n-1]) >= level {
		n--
	}
	return u.open[:n:n]
}

// headings are what the headings over the next line say.
func (u under) headings(said string) (out []string) {
	over := u.open
	if u.outline.next(said) == heading {
		over = u.above(levelOf(said))
	}
	for _, h := range over {
		if text := headingText(h); text != "" {
			out = append(out, text)
		}
	}
	return out
}

var links = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)

// headingText is what a heading says without its marks.
func headingText(said string) string {
	text := links.ReplaceAllString(strings.TrimLeft(said, "#"), "$1")
	text = strings.Trim(strings.NewReplacer("**", "", "`", "", "\\", "").Replace(text), " *_")
	text, _ = head(text, longAround)
	return text
}

func (d *Difference) field(name string, was, is jsontext.Value) {
	if d.size > mostText {
		d.CutCount++
		return
	}
	f := Field{Name: name, Before: was, After: is}
	if len(was)+len(is) > longLine {
		var lost bool
		f.Before, f.After, f.Cut, lost = shortValues(was, is)
		d.lost = d.lost || lost
	}
	if d.fits(len(name) + len(f.Before) + len(f.After)) {
		d.Fields = append(d.Fields, f)
	}
}

// fits says whether there is room for a value or an entry of so many bytes. Where there is
// none, it and all that follow are left out.
func (d *Difference) fits(size int) bool {
	if d.size += size + bytesEach; d.size > mostText {
		d.CutCount++
		return false
	}
	return true
}

// shortValues shortens two long values around what differs in them, and reports whether
// some of that is lost.
func shortValues(was, is jsontext.Value) (old, now jsontext.Value, cut, lost bool) {
	var a, b string
	if json.Unmarshal(was, &a) != nil || json.Unmarshal(is, &b) != nil {
		a, b = string(was), string(is)
	}
	short := func(text, other string) jsontext.Value {
		pieces, less, gone := shortened(changedWords(text, other))
		cut, lost = cut || less, lost || gone
		var out strings.Builder
		for _, w := range pieces {
			out.WriteString(w.Text)
		}
		value, _ := json.Marshal(out.String())
		return value
	}
	old, now = short(a, b), short(b, a)
	return old, now, cut, lost
}

// list puts entries into the difference, in place of any it has.
func (d *Difference) list(entries []Entry) {
	if d.before == nil {
		d.before = &[2]int{d.size, d.CutCount}
	}
	d.Entries, d.size, d.CutCount = nil, d.before[0], d.before[1]
	for _, e := range entries {
		d.entry(e)
	}
}

func (d *Difference) entry(e Entry) {
	if d.size > mostText {
		d.CutCount++
		return
	}
	short := e
	short.Fields = make(Values, len(e.Fields))
	size := len(e.Key)
	for name, value := range e.Fields {
		if len(value) > longLine {
			text, cut := head(ValueText(value), longLine)
			value, _ = json.Marshal(text)
			d.lost = d.lost || cut
		}
		short.Fields[name] = value
		size += len(name) + len(value)
	}
	if e.Before != nil {
		short.Before = make(Values, len(e.Before))
	}
	for name, was := range e.Before {
		if is := e.Fields[name]; len(was)+len(is) > longLine {
			var lost bool
			was, short.Fields[name], _, lost = shortValues(was, is)
			d.lost = d.lost || lost
		}
		short.Before[name] = was
		size += len(name) + len(was)
	}
	if d.fits(size) {
		d.Entries = append(d.Entries, short)
	}
}

// name is what a person knows an entry by.
func (e Entry) name() string {
	for _, field := range []string{"title", "name"} {
		if v, ok := e.Fields[field]; ok {
			if text := ValueText(v); text != nothing {
				return text
			}
		}
	}
	return e.Key
}

// News is an entry as a person reads of it: one that came, that is another or that is gone.
type News struct {
	Op   Fate
	Name string
	URL  string // where it is, "" when it does not say
	// About are its other values with their names, but for those that say one of these again.
	// Of one that is another they are those that changed, before and after, and of one that is
	// gone there are none.
	About []string
}

// Mark is what stands before what became of the entry.
func (n News) Mark() string {
	switch n.Op {
	case Turned:
		return "~"
	case Gone:
		return "-"
	}
	return "+"
}

func (e Entry) news() News {
	n := News{Op: e.Op, Name: e.name()}
	if url := ValueText(e.Fields["url"]); strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		n.URL = url
	}
	if e.Op == Gone {
		return n
	}
	about := e.Fields
	if e.Op == Turned {
		about = e.Before
	}
	for _, field := range slices.Sorted(maps.Keys(about)) {
		value := ValueText(e.Fields[field])
		if was, ok := e.Before[field]; ok {
			n.About = append(n.About, field+": "+ValueText(was)+" → "+value)
		} else if value != nothing && value != n.Name && value != n.URL {
			n.About = append(n.About, field+": "+value)
		}
	}
	return n
}

// News are the entries of which something is told, but for those that meet no condition.
func (d *Difference) News() (out []News) {
	for _, e := range d.Entries {
		if !e.HeldBack {
			out = append(out, e.news())
		}
	}
	return out
}

// Others says how many entries meet no condition, "" when each does.
func (d *Difference) Others() string {
	n := 0
	for _, e := range d.Entries {
		if e.HeldBack {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "and 1 other entry that meets no condition"
	}
	return "and " + strconv.Itoa(n) + " other entries that meet no condition"
}

const nothing = "nothing"

// ValueText is a value for a person to read, on one line.
func ValueText(v jsontext.Value) string {
	var text string
	if len(v) == 0 || v.Kind() == 'n' {
		return nothing
	}
	if json.Unmarshal(v, &text) != nil {
		text = string(v)
	}
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return nothing
	}
	return text
}

// Priced is ValueText of a price, with its currency when that is known.
func Priced(v jsontext.Value, currency string) string {
	text := ValueText(v)
	if currency == "" || v.Kind() != '0' {
		return text
	}
	if at := strings.IndexByte(text, '.'); at > 0 && at == len(text)-2 {
		text += "0" // 49.50, as prices are written
	}
	return text + " " + currency
}

// maxTaken is how much of a value is shown to who looks whether the rules are right.
const maxTaken = 200

// Taken is what rules took from a page, on lines for a person: each value, how large its
// screenshot is, and of a list how many entries it has, with the values of the first.
func (c *Content) Taken() (lines []string) {
	values := func(before string, all Values) {
		for _, name := range slices.Sorted(maps.Keys(all)) {
			value := []rune(ValueText(all[name]))
			if len(value) > maxTaken {
				value = append(value[:maxTaken-1], '…')
			}
			lines = append(lines, before+name+": "+string(value))
		}
	}
	values("", c.Fields)
	if s := c.Screenshot; s != nil {
		lines = append(lines, "a screenshot of "+strconv.Itoa(s.Width)+" × "+strconv.Itoa(s.Height)+" pixels")
	}
	switch n := len(c.Entries); {
	case c.Entries == nil:
		return lines
	case n == 0:
		return append(lines, "no entries")
	case n == 1:
		lines = append(lines, "1 entry:")
	default:
		lines = append(lines, strconv.Itoa(n)+" entries, the first:")
	}
	values("  ", c.Entries[0].Fields)
	return lines
}

func fieldLine(op Op, name, value string) Line {
	return Line{Op: op, Text: name + ": " + ValueText(jsontext.Value(value))}
}

// Whole reports whether the difference holds all that changed.
func (d *Difference) Whole() bool { return d.CutCount == 0 && !d.lost }

// Text shows the difference in at most so many characters, line by line as "diff" does:
// "- " before what went, "+ " before what came, and "~ " before an entry or a place that is
// another. A value that changed is on one line, as "price: $20 → $25". It says how much it
// leaves out.
func (d *Difference) Text(limit int) string { return d.text(limit, "  ") }

// Unchanged is what stands before the lines around a change in Marked.
const Unchanged = "unchanged: "

// Marked is all of Text for a language model. Small ones take a line without a mark for
// something new.
func (d *Difference) Marked() string { return d.text(math.MaxInt, Unchanged) }

// text has kept before the lines that stand around what changed.
func (d *Difference) text(limit int, kept string) string {
	var t text
	if p := d.Proxy; p != nil {
		t.add(0, "Read through "+p.After+", and through "+p.Before+" before: the site may show each something else.")
	}
	for _, f := range d.Fields {
		t.add(1, f.Name+": "+ValueText(f.Before)+" → "+Priced(f.After, f.Currency))
	}
	for _, n := range d.News() {
		t.add(1, n.Mark()+" "+n.Name)
		for _, about := range n.About {
			t.add(0, n.Mark()+"   "+about)
		}
		if n.URL != "" && n.URL != n.Name {
			t.add(0, n.Mark()+"   url: "+n.URL)
		}
	}
	if others := d.Others(); others != "" {
		t.add(0, "  "+others)
	}
	if n := len(d.Areas); n > 0 {
		if len(t) > 0 {
			t.add(0, "")
		}
		if n == 1 {
			t.add(0, "The page looks different in one place:")
		} else {
			t.add(0, "The page looks different in "+strconv.Itoa(n)+" places:")
		}
		for _, a := range d.Areas {
			t.add(1, a.text())
		}
	}
	for _, p := range d.Parts {
		if len(t) > 0 {
			t.add(0, "")
		}
		if len(p.Under) > 0 {
			t.add(0, strings.Join(p.Under, " > "))
		}
		for _, l := range p.Lines {
			switch l.Op {
			case Added:
				t.add(1, "+ "+l.Text)
			case Removed:
				t.add(1, "- "+l.Text)
			default:
				t.add(0, kept+l.Text)
			}
		}
	}
	return t.within(limit, d.CutCount)
}

// A text is made of lines, each with how many changes it tells.
type text []struct {
	line    string
	changes int
}

func (t *text) add(changes int, line string) {
	*t = append(*t, struct {
		line    string
		changes int
	}{line, changes})
}

// within writes as many lines as there is room for, and how many changes are left out,
// cut among them.
func (t text) within(limit, cut int) string {
	var out []string
	size, changes := -1, cut
	for _, l := range t {
		out = append(out, l.line)
		size += 1 + utf8.RuneCountInString(l.line)
		changes += l.changes
	}
	if cut == 0 && size <= limit {
		return strings.Join(out, "\n")
	}
	more := func(n int) string {
		if n == 1 {
			return "… and 1 more change"
		}
		return "… and " + strconv.Itoa(n) + " more changes"
	}
	room := limit - utf8.RuneCountInString(more(changes))
	out = nil
	for _, l := range t {
		size := utf8.RuneCountInString(l.line) + 1
		if size > room {
			// A line that is begun tells its change.
			if l.changes > 0 && room > 20 {
				out = append(out, string([]rune(l.line)[:room-2])+"…")
				changes -= l.changes
			}
			break
		}
		room -= size
		changes -= l.changes
		out = append(out, l.line)
	}
	if changes > 0 {
		out = append(out, more(changes))
	}
	return strings.Join(out, "\n")
}
