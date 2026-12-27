package document

import (
	"bytes"
	"cmp"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/net/html/charset"
)

// An rtfFile is an RTF document being read: text with commands in it, and groups that end
// what is commanded within them.
type rtfFile struct {
	rest  []byte
	depth int
	usual string         // the encoding of a font that names none
	fonts map[int]string // the encodings of the others, empty for one of signs
	sheet map[int]rtfStyle
	title string
}

// in16 is the number of a font or a style, for which a document has 16 bits.
func in16(value int) int { return int(uint16(value)) }

// An rtfStyle is what the style of a paragraph says of it.
type rtfStyle struct {
	level    int  // as a heading
	contents bool // it is one of a table of contents
}

// An rtfState is what holds in a group until a command changes it, for the groups in it too.
type rtfState struct {
	to     rtfPlace
	look   rtfLook
	hidden bool
	font   int
	stands int // how many characters follow one that is given by its number, for programs that know no Unicode
	style  int
	level  int // of a heading
	row    bool
	depth  int // of a list's item
}

type rtfLook struct{ bold, italic, struck bool }

// An rtfPlace is where the text of a group belongs.
type rtfPlace int

const (
	rtfBody rtfPlace = iota
	rtfNowhere
	rtfAround // nowhere, but groups in it have places of their own
	rtfFonts
	rtfSheet
	rtfTitle
	rtfMark  // what stands before a list's item, its number or a sign
	rtfField // what a field gets its text from
)

// rtfPlaces are the places of groups by their first command.
var rtfPlaces = map[string]rtfPlace{
	"fonttbl": rtfFonts, "stylesheet": rtfSheet, "info": rtfAround, "title": rtfTitle, "listtext": rtfMark, "pntext": rtfMark,
	"fldinst": rtfField, "shpinst": rtfAround, "shptxt": rtfBody,
}

func init() {
	for name := range strings.FieldsSeq(`colortbl filetbl pict objdata shprslt nonshppict nonesttables sp xe tc tcn header headerl
		headerr headerf footer footerl footerr footerf ftnsep ftnsepc ftncn aftnsep aftnsepc aftncn author subject operator
		keywords comment doccomm company manager category creatim revtim printim buptim hlinkbase`) {
		rtfPlaces[name] = rtfNowhere
	}
}

// rtfSigns are the characters that have commands of their own.
var rtfSigns = map[string]string{"tab": "\t", "line": "\n", "emdash": "—", "endash": "–", "lquote": "‘", "rquote": "’",
	"ldblquote": "“", "rdblquote": "”", "bullet": "•", "emspace": " ", "enspace": " ", "qmspace": " ", "~": "\u00a0", "_": "-",
	`\`: `\`, "{": "{", "}": "}"}

// The encodings of the character sets that fonts name, and of the code pages that a
// document does.
var (
	rtfSets = map[int]string{2: "", 77: "macintosh", 128: "shift_jis", 129: "euc-kr", 134: "gbk", 136: "big5", 161: "windows-1253",
		162: "windows-1254", 163: "windows-1258", 177: "windows-1255", 178: "windows-1256", 186: "windows-1257", 204: "windows-1251",
		222: "windows-874", 238: "windows-1250"}
	rtfPages = map[int]string{932: "shift_jis", 936: "gbk", 949: "euc-kr", 950: "big5", 10000: "macintosh", 65001: "utf-8"}
)

// rtfLink is the instruction of a field that is a link.
var rtfLink = regexp.MustCompile(`^\s*HYPERLINK\s+"?([^"\s]+)`)

func rtf(body []byte, p *page) error {
	f := &rtfFile{rest: body[bytes.IndexByte(body, '{')+1:], usual: "windows-1252", fonts: map[int]string{}, sheet: map[int]rtfStyle{}}
	if err := f.text(rtfState{stands: 1}, p); err != nil {
		return err
	}
	p.title = oneLine(f.title)
	return nil
}

// text writes what is left of a group as a text of its own: the document's, or a note's.
func (f *rtfFile) text(s rtfState, p *page) error {
	w := &rtfText{rtfFile: f, items: &items{page: p}, line: p.another()}
	err := w.group(&s)
	s.row = false
	w.paragraph(&s)
	w.closeLists(0)
	return err
}

// An rtfText is a text being written.
type rtfText struct {
	*rtfFile
	*items
	line   *page   // its paragraph
	look   rtfLook // of what was written of that last
	gap    []byte  // the white space after that, which looks like nothing
	raw    []byte  // what comes next, in the encoding of its font
	wide   []uint16
	skip   int    // how many characters stand for one that was read
	said   []byte // what a group said that has no place in the text
	mark   string // of a list's item
	marked bool
	link   string // where what a field shows leads
	shows  bool   // that is being read
	linked bool   // and its link is open

	table bool   // one is open
	cells *page  // of its row
	cell  *items // which is being written
}

// group reads up to the end of a group, whose state it leaves as it was there.
func (w *rtfText) group(s *rtfState) error {
	if w.depth++; w.depth > maxDepth {
		return tooDeep()
	}
	defer func() { w.depth-- }()
	var is string // the command it begins with
	begins, optional := true, false
	for w.Goes() {
		// A text is read at once, up to what may end it.
		if n := bytes.IndexAny(w.rest, "\\{}\r\n"); n != 0 {
			if n < 0 {
				break
			}
			skipped := min(n, w.skip)
			w.skip -= skipped
			w.raw = append(w.raw, w.rest[skipped:n]...)
			w.rest, begins = w.rest[n:], false
			continue
		}
		c := w.rest[0]
		w.rest = w.rest[1:]
		switch c {
		case '\r', '\n':
			continue
		case '{':
			w.flush(s)
			inside := *s
			if err := w.group(&inside); err != nil {
				return err
			}
		case '}':
			w.flush(s)
			w.ends(is, s)
			return nil
		default:
			name, value, given := w.command()
			if begins && name == "*" {
				optional = true
				continue
			}
			if begins {
				is = name
				place, known := rtfPlaces[name]
				switch {
				case s.to == rtfNowhere:
				case known:
					s.to, w.said = place, nil
				case optional:
					s.to = rtfNowhere // a program that does not know it is to pass it over
				case name == "footnote" && s.to == rtfBody && !s.hidden:
					return w.footnote(*s)
				case name == "fldrslt" && s.to == rtfBody:
					w.shows = w.link != ""
				}
			}
			w.do(name, value, given, s)
		}
		begins = false
	}
	return cmp.Or(w.Err(), errors.New("it ends before its last group does"))
}

// ends does what comes with the end of a group.
func (w *rtfText) ends(is string, s *rtfState) {
	switch {
	case s.to == rtfTitle && is == "title":
		w.title = string(w.said)
	case s.to == rtfMark && (is == "listtext" || is == "pntext"):
		w.mark, w.marked = strings.TrimSpace(string(w.said)), true
	case s.to == rtfField && is == "fldinst":
		if m := rtfLink.FindSubmatch(w.said); m != nil && outside(string(m[1])) {
			w.link = string(m[1])
		}
	case s.to == rtfBody && is == "fldrslt":
		w.unlink()
		w.link, w.shows = "", false
	}
}

func (w *rtfText) footnote(s rtfState) (err error) {
	if w.notes == nil {
		s.to = rtfNowhere
		return w.group(&s)
	}
	w.dress(rtfLook{})
	w.line.note(func(p *page) { err = w.text(s, p) })
	return err
}

// command reads a command, without the backslash it begins with.
func (w *rtfText) command() (name string, value int, given bool) {
	letters := 0
	for letters < len(w.rest) && (w.rest[letters]|0x20 >= 'a' && w.rest[letters]|0x20 <= 'z') {
		letters++
	}
	if letters == 0 {
		if len(w.rest) == 0 {
			return "", 0, false
		}
		name, w.rest = string(w.rest[:1]), w.rest[1:]
		switch {
		case name == "\r" || name == "\n":
			name = "par"
		case name == "'" && len(w.rest) >= 2:
			code, err := strconv.ParseUint(string(w.rest[:2]), 16, 8)
			if w.rest = w.rest[2:]; err == nil {
				return name, int(code), true
			}
		}
		return name, 0, false
	}
	end := letters
	if end < len(w.rest) && w.rest[end] == '-' {
		end++
	}
	for end < len(w.rest) && end < letters+12 && w.rest[end] >= '0' && w.rest[end] <= '9' {
		end++
	}
	name = string(w.rest[:letters])
	value, err := strconv.Atoi(string(w.rest[letters:end]))
	if w.rest = w.rest[end:]; len(w.rest) > 0 && w.rest[0] == ' ' {
		w.rest = w.rest[1:]
	}
	return name, value, err == nil
}

// do does what a command says.
func (w *rtfText) do(name string, value int, given bool, s *rtfState) {
	if name == "'" {
		if w.skip > 0 {
			w.skip--
		} else if given {
			w.raw = append(w.raw, byte(value))
		}
		return
	}
	if name == "u" && given {
		w.decode(s)
		if value < 0 {
			value += 1 << 16
		}
		// A character beyond 16 bits is given in two halves.
		if w.skip = s.stands; value < 1<<16 {
			w.wide = append(w.wide, uint16(value))
		} else {
			w.wide = utf16.AppendRune(w.wide, rune(min(value, unicode.MaxRune)))
		}
		return
	}
	w.flush(s)
	on := !given || value != 0
	switch name {
	case "bin":
		w.rest = w.rest[min(max(value, 0), len(w.rest)):]
	case "ansicpg":
		w.usual = cmp.Or(rtfPages[value], "windows-"+strconv.Itoa(value))
	case "mac":
		w.usual = "macintosh"
	case "uc":
		s.stands = max(value, 0)
	case "f":
		s.font = in16(value)
	case "fcharset":
		if set, known := rtfSets[value]; known && s.to == rtfFonts {
			w.fonts[s.font] = set
		}
	case "plain":
		s.look, s.hidden, s.font = rtfLook{}, false, 0
	case "b":
		s.look.bold = on
	case "i":
		s.look.italic = on
	case "strike", "striked":
		s.look.struck = on
	case "v", "deleted":
		s.hidden = on
	case "pard":
		s.style, s.level, s.row, s.depth = 0, 0, false, 0
	case "s":
		s.style = in16(value)
	case "outlinelevel":
		if s.level = 0; value >= 0 && value < 9 {
			s.level = value + 1
		}
	case "intbl":
		s.row = true
	case "ilvl":
		s.depth = min(max(value, 0), wordLevels-1)
	case "par", "sect", "page", "nestcell", "nestrow":
		if s.to == rtfBody {
			w.paragraph(s)
		}
	case "cell":
		if s.to == rtfBody {
			w.endCell(s)
		}
	case "row":
		if s.to == rtfBody {
			w.endRow()
		}
	default:
		w.write(rtfSigns[name], s)
	}
}

// flush writes the text that was read.
func (w *rtfText) flush(s *rtfState) {
	w.decode(s)
	if len(w.wide) > 0 {
		w.write(string(utf16.Decode(w.wide)), s)
		w.wide = w.wide[:0]
	}
	w.skip = 0
}

// decode writes the text whose characters are in the encoding of their font.
func (w *rtfText) decode(s *rtfState) {
	if len(w.raw) == 0 {
		return
	}
	raw := w.raw
	w.raw = w.raw[:0]
	if len(w.wide) > 0 {
		w.write(string(utf16.Decode(w.wide)), s)
		w.wide = w.wide[:0]
	}
	name, other := w.fonts[s.font]
	if other && name == "" {
		return // its characters are signs, which no other font has in their places
	}
	encoding, _ := charset.Lookup(cmp.Or(name, w.usual))
	if encoding == nil {
		encoding, _ = charset.Lookup("windows-1252")
	}
	if !w.Take(0) {
		return
	}
	if text, err := encoding.NewDecoder().Bytes(raw); err == nil {
		w.write(string(text), s)
	}
}

// write puts text where that of its group belongs.
func (w *rtfText) write(text string, s *rtfState) {
	switch {
	case text == "":
	case s.to == rtfSheet:
		name, _, ends := strings.Cut(text, ";")
		if w.said = append(w.said, name...); ends {
			name = strings.ToLower(strings.TrimSpace(string(w.said)))
			style := rtfStyle{contents: strings.HasPrefix(name, "toc ") || name == "table of figures"}
			if style.level, _ = strconv.Atoi(strings.TrimPrefix(name, "heading ")); name == "title" {
				style.level = 1
			}
			w.said, w.sheet[s.style] = nil, style
		}
	case s.to == rtfTitle || s.to == rtfMark || s.to == rtfField:
		if w.Take(len(text)) {
			w.said = append(w.said, text...)
		}
	case s.to == rtfBody && !s.hidden:
		if strings.TrimSpace(text) == "" {
			w.gap = append(w.gap, text...)
			return
		}
		if w.shows && !w.linked {
			w.dress(rtfLook{})
			w.line.link(w.link)
			w.linked = true
		}
		w.dress(s.look)
		w.line.lines(text)
	}
}

// dress has what comes next in the paragraph look so.
func (w *rtfText) dress(look rtfLook) {
	before := w.look
	if w.look = look; before == look {
		before, look = rtfLook{}, rtfLook{}
	}
	tag := func(on bool, parts ...string) {
		if on {
			w.line.tag(parts...)
		}
	}
	tag(before.struck, "</del>")
	tag(before.italic, "</em>")
	tag(before.bold, "</strong>")
	w.line.lines(string(w.gap))
	w.gap = w.gap[:0]
	tag(look.bold, "<strong>")
	tag(look.italic, "<em>")
	tag(look.struck, "<del>")
}

// unlink ends the link that is being written, which a paragraph does too.
func (w *rtfText) unlink() {
	w.dress(rtfLook{})
	if w.linked {
		w.line.tag("</a>")
		w.linked = false
	}
}

// paragraph ends one.
func (w *rtfText) paragraph(s *rtfState) {
	w.unlink()
	text := strings.TrimSpace(w.line.body.String())
	w.line.body.Reset()
	mark, marked := w.mark, w.marked
	w.mark, w.marked = "", false
	out := w.items
	if s.row {
		if w.cell == nil {
			w.cell = &items{page: w.another()}
		}
		out = w.cell
	} else {
		w.closeTable()
	}
	if text == "" {
		return
	}
	style := w.sheet[s.style]
	level := cmp.Or(s.level, style.level)
	if marked && level == 0 && !style.contents {
		out.item(s.depth, out.numbered(mark, s.depth), text)
		return
	}
	label := w.another()
	if mark != "" {
		label.text(mark + " ")
	}
	out.paragraph(level, style.contents, label.body.String()+text)
}

// endCell ends the cell of a table, whose last paragraph has no end of its own.
func (w *rtfText) endCell(s *rtfState) {
	inside := *s
	inside.row = true
	w.paragraph(&inside)
	w.cell.closeLists(0)
	if w.cells == nil {
		w.cells = w.another()
	}
	element := "td"
	if !w.table {
		element = "th"
	}
	w.cells.tag("<", element, ">")
	w.cells.move(w.cell.body.String())
	w.cells.tag("</", element, ">")
	w.cell = nil
}

// endRow ends the row of a table, whose first names its columns.
func (w *rtfText) endRow() {
	if w.cells == nil {
		return
	}
	if !w.table {
		w.closeLists(0)
		w.tag("<table>")
		w.table = true
	}
	w.tag("<tr>")
	w.move(w.cells.body.String())
	w.tag("</tr>\n")
	w.cells = nil
}

// closeTable ends a table, and a row of it that was not.
func (w *rtfText) closeTable() {
	if w.cell != nil {
		w.endCell(&rtfState{})
	}
	if w.endRow(); w.table {
		w.tag("</table>\n")
		w.table = false
	}
}
